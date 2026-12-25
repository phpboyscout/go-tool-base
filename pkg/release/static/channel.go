package static

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"

	"gitlab.com/phpboyscout/go/errors"
)

// Bounds on the channel's documents. The pointer is five fields; a manifest
// grows with its download list and notes. A body past the bound is refused
// rather than read, so a mis-served object cannot be made into a memory bill.
const (
	MaxPointerBytes  = 64 << 10
	MaxManifestBytes = 1 << 20
	// DefaultListLimit is the page List returns for limit <= 0, a match for
	// the forge providers' first page so callers see the same shape.
	DefaultListLimit = 30
	// MaxRedirects is the most redirects one request follows.
	MaxRedirects = 10
)

// Sentinels the reader answers with, namespaced gtb.release.static.
var (
	// ErrInvalidBaseURL: the configured base is not one New accepts.
	ErrInvalidBaseURL = errors.NewSentinel("gtb.release.static.invalid_base_url",
		"release channel base URL must be an absolute https URL, or http to a loopback address, with no user name, password, query or fragment")
	// ErrNoReleasesPublished: the pointer does not exist yet.
	ErrNoReleasesPublished = errors.NewSentinel("gtb.release.static.no_releases_published", "no release has been published on this channel yet")
	// ErrOtherRelease: the manifest for the tag asked for names another tag.
	ErrOtherRelease = errors.NewSentinel("gtb.release.static.other_release", "not the release asked for")
	// ErrReleaseNotFound: no manifest for the tag asked for.
	ErrReleaseNotFound = errors.NewSentinel("gtb.release.static.release_not_found", "no release with that tag on this channel")
	// ErrNotFound: an object a manifest names is not there.
	ErrNotFound = errors.NewSentinel("gtb.release.static.not_found", "the channel has no such object")
	// ErrBrokenChain: a manifest the pointer or a previous link names does not
	// resolve, or the chain loops.
	ErrBrokenChain = errors.NewSentinel("gtb.release.static.broken_chain", "the release chain does not resolve")
	// ErrTooLarge: a document exceeded its bound.
	ErrTooLarge = errors.NewSentinel("gtb.release.static.too_large", "a channel document exceeded its size bound")
	// ErrTooManyRedirects: one request was redirected more than MaxRedirects times.
	ErrTooManyRedirects = errors.NewSentinel("gtb.release.static.too_many_redirects", "the channel redirected too many times")
	// ErrUnreachable: no answer came back from the channel's host at all.
	ErrUnreachable = errors.NewSentinel("gtb.release.static.unreachable", "the release channel could not be reached")
	// ErrUnexpectedStatus: a status that is neither success nor 404.
	ErrUnexpectedStatus = errors.NewSentinel("gtb.release.static.unexpected_status", "the channel answered with an unexpected HTTP status")
)

// Channel reads a static release channel (spec 0203 D4): the pointer, the
// manifests it chains to, and the files they name. It knows one base URL and
// trusts nothing that would take it off it, redirects included.
type Channel struct {
	base      string
	client    *http.Client
	downloads *http.Client
}

// New builds a reader over base. client is copied so its redirect policy can
// be replaced; nil means http.DefaultClient's transport. Its Timeout bounds the
// channel's documents and not [Channel.Open].
func New(base string, client *http.Client) (*Channel, error) {
	b, err := url.Parse(trimBase(base))
	if err != nil || !untampered(b) || b.User != nil || b.Host == "" || b.RawQuery != "" || b.Fragment != "" {
		return nil, invalidBase(base, b, err)
	}

	if client == nil {
		client = http.DefaultClient
	}

	c := &Channel{base: b.String()}

	// A redirect is a URL the document did not name. It is held to the same
	// rule as every URL that was. Replacing the policy drops the client's own limit.
	cp := *client
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > MaxRedirects {
			return errors.Wrapf(ErrTooManyRedirects, "stopped after %d redirects", MaxRedirects)
		}

		return underBase(c.base, req.URL.String(), "redirect to")
	}
	c.client = &cp

	// Client.Timeout covers reading the body, so it would cut off a large file.
	downloads := cp
	downloads.Timeout = 0
	c.downloads = &downloads

	return c, nil
}

// invalidBase names the host at most: the rest of a refused URL may hold a
// password, whether or not it parsed. With an "@" in it even the host may be
// part of one, because an unescaped "/", "?" or "#" ends the host early.
func invalidBase(base string, b *url.URL, parseErr error) error {
	if parseErr != nil || b.Host == "" || strings.Contains(base, "@") {
		return errors.WithStack(ErrInvalidBaseURL)
	}

	return errors.Wrapf(ErrInvalidBaseURL, "host %q", b.Host)
}

// untampered reports whether what the channel serves cannot be changed on the
// way: https, or http to an address on this machine. "localhost" is a name, and
// a resolver can point it elsewhere, so only a literal address counts.
func untampered(b *url.URL) bool {
	if b.Scheme == "https" {
		return true
	}

	addr, err := netip.ParseAddr(b.Hostname())

	return b.Scheme == "http" && err == nil && addr.IsLoopback()
}

// BaseURL is the base the channel was built over, without a trailing slash.
func (c *Channel) BaseURL() string { return c.base }

// Pointer reads <base>/latest.json. A missing pointer is ErrNoReleasesPublished.
func (c *Channel) Pointer(ctx context.Context) (Pointer, error) {
	raw, err := c.fetch(ctx, PointerURL(c.base), MaxPointerBytes)
	if errors.Is(err, ErrNotFound) {
		return Pointer{}, errors.Wrapf(ErrNoReleasesPublished, "%s", PointerURL(c.base))
	}

	if err != nil {
		return Pointer{}, err
	}

	return DecodePointer(raw, c.base)
}

// Latest is the release the pointer names.
func (c *Channel) Latest(ctx context.Context) (Manifest, error) {
	p, err := c.Pointer(ctx)
	if err != nil {
		return Manifest{}, err
	}

	m, err := c.manifestAt(ctx, p.Manifest)
	if errors.Is(err, ErrNotFound) {
		return Manifest{}, errors.Wrapf(ErrBrokenChain, "pointer %s names manifest %s, which does not resolve", PointerURL(c.base), p.Manifest)
	}

	return m, err
}

// ByTag is one release's manifest, fetched directly. It never reads the
// pointer, so a pinned version costs one request.
func (c *Channel) ByTag(ctx context.Context, tag string) (Manifest, error) {
	if !tagPattern.MatchString(tag) {
		return Manifest{}, errors.Wrapf(ErrInvalidManifest, "%q is not a release tag", tag)
	}

	m, err := c.manifestAt(ctx, ManifestURL(c.base, tag))
	if errors.Is(err, ErrNotFound) {
		return Manifest{}, errors.Wrapf(ErrReleaseNotFound, "%s", ManifestURL(c.base, tag))
	}

	if err == nil && m.Tag != tag {
		return Manifest{}, errors.Wrapf(ErrOtherRelease, "%s is tagged %s", ManifestURL(c.base, tag), m.Tag)
	}

	return m, err
}

// List walks the chain from the latest release, newest first, up to limit
// manifests (DefaultListLimit for limit <= 0). A link that does not resolve
// or a chain that loops ends the walk with ErrBrokenChain and whatever was
// read before it.
func (c *Channel) List(ctx context.Context, limit int) ([]Manifest, error) {
	if limit <= 0 {
		limit = DefaultListLimit
	}

	latest, err := c.Latest(ctx)
	if err != nil {
		return nil, err
	}

	out := []Manifest{latest}
	seen := map[string]bool{latest.Tag: true}

	for len(out) < limit && out[len(out)-1].Previous != "" {
		previous := out[len(out)-1].Previous
		if seen[previous] {
			return out, errors.Wrapf(ErrBrokenChain, "the chain loops: %s names %s, already seen", out[len(out)-1].Tag, previous)
		}

		m, err := c.manifestAt(ctx, ManifestURL(c.base, previous))
		if errors.Is(err, ErrNotFound) {
			return out, errors.Wrapf(ErrBrokenChain, "%s names previous %s, whose manifest does not resolve", out[len(out)-1].Tag, previous)
		}

		if err != nil {
			return out, err
		}

		seen[previous] = true

		out = append(out, m)
	}

	return out, nil
}

// Fetch reads one object a manifest names, bounded by maxBytes. The URL
// must be under the base, as every URL in a valid manifest is.
func (c *Channel) Fetch(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	if err := underBase(c.base, rawURL, "object"); err != nil {
		return nil, err
	}

	return c.fetch(ctx, rawURL, maxBytes)
}

// Open streams one object a manifest names; the caller bounds and closes
// it. The URL must be under the base. Only ctx limits how long it may take.
func (c *Channel) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	if err := underBase(c.base, rawURL, "object"); err != nil {
		return nil, err
	}

	resp, err := c.get(ctx, c.downloads, rawURL)
	if err != nil {
		return nil, err
	}

	return resp.Body, nil
}

func (c *Channel) manifestAt(ctx context.Context, rawURL string) (Manifest, error) {
	raw, err := c.fetch(ctx, rawURL, MaxManifestBytes)
	if err != nil {
		return Manifest{}, err
	}

	return DecodeManifest(raw, c.base)
}

// fetch reads a whole object of at most maxBytes; one byte more is ErrTooLarge.
func (c *Channel) fetch(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	resp, err := c.get(ctx, c.client, rawURL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, errors.Wrapf(err, "reading %s", rawURL)
	}

	if int64(len(raw)) > maxBytes {
		return nil, errors.Wrapf(ErrTooLarge, "%s exceeds %d bytes", rawURL, maxBytes)
	}

	return raw, nil
}

// get is one GET with the channel's status contract: 200 is the body, 404 is
// ErrNotFound, anything else is ErrUnexpectedStatus; a refused redirect
// surfaces as the ErrEscapesBase or ErrTooManyRedirects the redirect policy returned.
func (c *Channel) get(ctx context.Context, client *http.Client, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errors.Wrapf(err, "%s", rawURL)
	}

	resp, err := client.Do(req)
	if err != nil {
		var escaped *url.Error
		if errors.As(err, &escaped) && errors.Is(escaped.Err, ErrEscapesBase) {
			return nil, escaped.Err
		}

		if ctx.Err() == nil && gotNoAnswer(err) {
			return nil, errors.Newf("fetching %s: %w: %w", rawURL, ErrUnreachable, err)
		}

		return nil, errors.Wrapf(err, "fetching %s", rawURL)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		return resp, nil
	case http.StatusNotFound:
		_ = resp.Body.Close()

		return nil, errors.Wrapf(ErrNotFound, "%s", rawURL)
	default:
		_ = resp.Body.Close()

		return nil, errors.Wrapf(ErrUnexpectedStatus, "%s: HTTP %d", rawURL, resp.StatusCode)
	}
}

// gotNoAnswer is true only for failures where the host never answered. A TLS
// or certificate failure means a host did answer, so it is left out: telling
// that user to check their connection would send them the wrong way.
func gotNoAnswer(err error) bool {
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return true
	}

	if opErr, ok := errors.AsType[*net.OpError](err); ok && opErr.Op == "dial" {
		return true
	}

	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) {
		return true
	}

	netErr, ok := errors.AsType[net.Error](err)

	return ok && netErr.Timeout()
}
