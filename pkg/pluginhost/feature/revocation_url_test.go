package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
)

func TestCheckRevocationURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		ok   bool
	}{
		{name: "https", url: "https://keys.phpboyscout.uk/tool/plugin-revocation.json", ok: true},
		{name: "http", url: "http://keys.phpboyscout.uk/list.json"},
		{name: "no scheme", url: "keys.phpboyscout.uk/list.json"},
		{name: "file", url: "file:///etc/list.json"},
		{name: "user information", url: "https://user@keys.phpboyscout.uk/list.json"},
		{name: "password", url: (&url.URL{Scheme: "https", User: url.UserPassword("user", "secret"), Host: "keys.phpboyscout.uk", Path: "/list.json"}).String()},
		{name: "placeholder host", url: "https://example.com/list.json"},
		{name: "placeholder subdomain", url: "https://keys.example.org/list.json"},
		{name: "placeholder net", url: "https://example.net/list.json"},
		{name: "localhost.localdomain", url: "https://localhost.localdomain/list.json"},
		{name: "placeholder upper case", url: "https://KEYS.EXAMPLE.COM/list.json"},
		{name: "a host ending in a placeholder name", url: "https://notexample.com/list.json", ok: true},
		{name: "control character", url: "https://keys.phpboyscout.uk/li\x7fst.json"},
		{name: "newline", url: "https://keys.phpboyscout.uk/list.json\n"},
		{name: "too long", url: "https://keys.phpboyscout.uk/" + strings.Repeat("a", 2048)},
		{name: "query", url: "https://keys.phpboyscout.uk/list.json?x=1"},
		{name: "empty query", url: "https://keys.phpboyscout.uk/list.json?"},
		{name: "empty fragment", url: "https://keys.phpboyscout.uk/list.json#"},
		{name: "fragment", url: "https://keys.phpboyscout.uk/list.json#top"},
		{name: "no host", url: "https:///list.json"},
		{name: "empty", url: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := feature.CheckRevocationURL(tt.url)
			if tt.ok {
				require.NoError(t, err)

				return
			}

			require.Error(t, err)
			require.True(t, errors.Is(err, feature.ErrRevocationURL), "%v", err)
		})
	}
}

func TestCheckRevocationURL_AtTheLimit(t *testing.T) {
	t.Parallel()

	base := "https://keys.phpboyscout.uk/"
	longest := base + strings.Repeat("a", feature.MaxRevocationURLLength-len(base))

	require.NoError(t, feature.CheckRevocationURL(longest))
	require.Error(t, feature.CheckRevocationURL(longest+"a"))
}
