package chat

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
)

// withinEndpoint follows a redirect only within the scheme, host and port the
// request was sent to, then applies next. go/chat's own client does the same.
func withinEndpoint(next func(*http.Request, []*http.Request) error) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if to := origin(req.URL); to != origin(via[0].URL) {
			return errors.WithHint(
				errors.Newf("refused a redirect from the AI endpoint to %s", to),
				"Set ai.base_url to the endpoint's final address.",
			)
		}

		return next(req, via)
	}
}

// origin is u's scheme, host and port, with the scheme's default port filled in.
func origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}

	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}
