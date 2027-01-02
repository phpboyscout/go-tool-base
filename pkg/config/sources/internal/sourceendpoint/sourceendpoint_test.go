package sourceendpoint_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/sourceendpoint"
)

func TestUnder(t *testing.T) {
	t.Parallel()

	for address, want := range map[string]bool{
		"https://cloud.test":                   true,
		"https://acme.cloud.test":              true,
		"https://acme.cloud.test:443/path?q=1": true,
		"HTTPS://Acme.Cloud.Test":              true,
		"https://acme.cloud.example":           true,
		"http://acme.cloud.test":               false,
		"acme.cloud.test":                      false,
		"https://notcloud.test":                false,
		"https://cloud.test.acme.test":         false,
		"https://acme.test/x.cloud.test":       false,
		"https://acme.test#.cloud.test":        false,
		"https://acme.test?.cloud.test":        false,
		"https://x.cloud.test@acme.test":       false,
		"https://acme@x.cloud.test":            false,
		"https://[::1":                         false,
		"":                                     false,
	} {
		assert.Equal(t, want, sourceendpoint.Under(address, "cloud.test", "cloud.example"), address)
	}

	assert.False(t, sourceendpoint.Under("https://cloud.test"), "no domains, no match")
}

func TestIsPlainHTTP(t *testing.T) {
	t.Parallel()

	assert.True(t, sourceendpoint.IsPlainHTTP("http://localhost"))
	assert.True(t, sourceendpoint.IsPlainHTTP("HTTP://localhost"))
	assert.False(t, sourceendpoint.IsPlainHTTP("https://localhost"))
	assert.False(t, sourceendpoint.IsPlainHTTP("http.test"))
}
