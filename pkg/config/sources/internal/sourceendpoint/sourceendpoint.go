// Package sourceendpoint decides whether a config source's address belongs to
// the cloud whose credential the source holds.
package sourceendpoint

import (
	"net/url"
	"strings"
)

// The URL schemes, as url.Parse returns them.
const (
	SchemeHTTP  = "http"
	SchemeHTTPS = "https"
)

// Under reports whether address is an https URL at or under one of domains.
// Anything it cannot read is not.
func Under(address string, domains ...string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != SchemeHTTPS || u.User != nil {
		return false
	}

	host := strings.ToLower(u.Hostname())

	for _, domain := range domains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}

	return false
}

// IsPlainHTTP reports whether address is an http URL.
func IsPlainHTTP(address string) bool {
	return strings.HasPrefix(strings.ToLower(address), SchemeHTTP+"://")
}
