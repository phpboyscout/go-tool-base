package pluginhost

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
)

// The plugin_host settings this file reads. Every plugin_host key is refused
// from a project file (spec 0223 D66), so only the user's own config sets one.
const (
	settingProxy           = "plugin_host.proxy"
	settingCAFile          = "plugin_host.ca_file"
	settingGracePeriod     = "plugin_host.grace_period"
	settingDescribeTimeout = "plugin_host.describe_timeout"
)

// The grace period a cancelled plugin has before it is killed (D39), and how
// long Describe may take (D17).
const (
	defaultGracePeriod     = 10 * time.Second
	defaultDescribeTimeout = 10 * time.Second
)

var durationDefaults = map[string]time.Duration{
	settingGracePeriod:     defaultGracePeriod,
	settingDescribeTimeout: defaultDescribeTimeout,
}

func (h *Host) getenv(key string) string {
	if h.Getenv == nil {
		return os.Getenv(key)
	}

	return h.Getenv(key)
}

// view is one snapshot of the tool's config, or nil for none.
func (h *Host) view() config.Reader {
	if h.Config == nil {
		return nil
	}

	return h.Config()
}

// settingDuration is a positive duration setting, or its default.
func (h *Host) settingDuration(key string) time.Duration {
	if view := h.view(); view != nil {
		if d := view.GetDuration(key); d > 0 {
			return d
		}
	}

	return durationDefaults[key]
}

func settingString(view config.Reader, key string) string {
	if view == nil {
		return ""
	}

	return view.GetString(key)
}

// envEither reads a variable under its upper- or lower-case name, as Go's
// proxy lookup does.
func (h *Host) envEither(key string) string {
	if v := h.getenv(key); v != "" {
		return v
	}

	return h.getenv(strings.ToLower(key))
}

// launchRequest is the host's first call after the handshake (spec 0223 D66):
// its version and signer, and the proxy and certificate settings the plugin's
// environment leaves out (D64). plugin_host.proxy and plugin_host.ca_file
// take precedence over the host's environment.
func (h *Host) launchRequest() *pluginv1.LaunchRequest {
	view := h.view()

	req := &pluginv1.LaunchRequest{
		HostVersion: h.Version,
		HttpsProxy:  h.envEither("HTTPS_PROXY"),
		HttpProxy:   h.envEither("HTTP_PROXY"),
		NoProxy:     h.envEither("NO_PROXY"),
		SslCertFile: h.getenv("SSL_CERT_FILE"),
		SslCertDir:  h.getenv("SSL_CERT_DIR"),
	}

	req.SetSigners(h.releaseSigners())

	if proxy := settingString(view, settingProxy); proxy != "" {
		req.HttpsProxy, req.HttpProxy = proxy, proxy
	}

	if ca := settingString(view, settingCAFile); ca != "" {
		req.SslCertFile = ca
	}

	return req
}

// withRevocationLists adds the signed lists this host holds, so a plugin can
// refuse a revoked version of the tool (spec 0223 D84).
func (h *Host) withRevocationLists(ctx context.Context, req *pluginv1.LaunchRequest) *pluginv1.LaunchRequest {
	if h.Tool.Plugins.Unverified {
		return req
	}

	record, err := h.revocations().Store.Load(ctx)
	if err != nil {
		h.Logger.Warn("the plugin is not sent the revocation lists", slog.String("reason", err.Error()))

		return req
	}

	for _, l := range record.SignedLists() {
		req.RevocationLists = append(req.RevocationLists, &pluginv1.SignedList{List: l.List, Signature: l.Signature})
	}

	return req
}

// proxyHasPassword reports whether a proxy the plugin is sent carries a
// password, which the plugin and its children then hold (spec 0223 D66).
func (h *Host) proxyHasPassword() bool {
	req := h.launchRequest()

	for _, proxy := range []string{req.GetHttpsProxy(), req.GetHttpProxy()} {
		if u, err := url.Parse(proxy); err == nil && u.User != nil {
			if _, set := u.User.Password(); set {
				return true
			}
		}
	}

	return false
}

// releaseSigners is the fingerprints of the release keys the host was built
// with: a binary cannot tell which of them signed it.
func (h *Host) releaseSigners() []string {
	keys := h.Tool.Signing.EmbeddedKeys
	if len(keys) == 0 {
		return nil
	}

	set, err := verify.LoadTrustSet(keys...)
	if err != nil {
		return nil
	}

	return set.Fingerprints()
}
