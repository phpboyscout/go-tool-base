package feature

import (
	"net/url"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
)

// ErrRevocationURL is a keys-site URL the host will not fetch a plugin
// revocation list from.
var ErrRevocationURL = errors.NewSentinel("gtb.pluginhost.revocation_url",
	"the plugin revocation list URL is not one the host will fetch")

// MaxRevocationURLLength is the longest keys-site URL, in bytes.
const MaxRevocationURLLength = 2048

// placeholderHosts match chat's endpoint check, so a scaffolded URL never
// reaches the wire.
var placeholderHosts = []string{"example.com", "example.net", "example.org", "localhost.localdomain"}

// CheckRevocationURL refuses a keys-site URL that is not https, carries user
// information, a query or a fragment, names a placeholder host, holds a control
// character or is longer than [MaxRevocationURLLength]. gtb enable plugins and the host both
// call it, so a hand-edited URL is held to the same rules (spec 0223 D75).
func CheckRevocationURL(raw string) error {
	if err := checkRevocationURLBytes(raw); err != nil {
		return err
	}

	// The parse error would echo the URL, so it is not passed on.
	parsed, err := url.Parse(raw)
	if err != nil {
		return errors.Wrap(ErrRevocationURL, "the URL does not parse")
	}

	return checkRevocationURLParts(parsed)
}

func checkRevocationURLBytes(raw string) error {
	switch {
	case raw == "":
		return errors.Wrap(ErrRevocationURL, "the URL is empty")
	case len(raw) > MaxRevocationURLLength:
		return errors.Wrapf(ErrRevocationURL, "the URL is %d bytes, over the limit of %d", len(raw), MaxRevocationURLLength)
	case strings.ContainsFunc(raw, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return errors.Wrap(ErrRevocationURL, "the URL contains a control character")
	case strings.ContainsAny(raw, "?#"):
		// The signature is fetched from this address with .minisig on the end.
		return errors.Wrap(ErrRevocationURL, "the URL carries a query or a fragment")
	default:
		return nil
	}
}

func checkRevocationURLParts(parsed *url.URL) error {
	if !strings.EqualFold(parsed.Scheme, "https") {
		return errors.Wrap(ErrRevocationURL, "the URL must use https")
	}

	if parsed.User != nil {
		return errors.Wrap(ErrRevocationURL, "the URL carries user information")
	}

	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return errors.Wrap(ErrRevocationURL, "the URL names no host")
	}

	for _, placeholder := range placeholderHosts {
		if host == placeholder || strings.HasSuffix(host, "."+placeholder) {
			return errors.Wrapf(ErrRevocationURL, "the URL's host %s is a placeholder", host)
		}
	}

	return nil
}
