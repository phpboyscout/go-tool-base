package chat

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gochat "gitlab.com/phpboyscout/go/chat"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// redirectTo answers every request at / with status and a Location.
func redirectTo(t *testing.T, status int, location func(self string) string, rest http.HandlerFunc) *httptest.Server {
	t.Helper()

	var server *httptest.Server

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			rest(w, r)

			return
		}

		http.Redirect(w, r, location(server.URL), status)
	}))
	t.Cleanup(server.Close)

	return server
}

// post sends a prompt through the client SettingsFromProps gives a provider, and
// returns the final status.
func post(t *testing.T, url string) (int, error) {
	t.Helper()

	settings, err := SettingsFromProps(&props.Props{}, gochat.Config{Provider: gochat.ProviderClaude})
	require.NoError(t, err)

	// A redirect loop with no limit would otherwise run for minutes.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader("the prompt"))
	require.NoError(t, err)

	for _, header := range []string{"X-Api-Key", "X-Goog-Api-Key", "Api-Key", "Authorization"} {
		req.Header.Set(header, "fake-key")
	}

	resp, err := settings.Config.HTTPClient.Do(req)
	if err != nil {
		return 0, err
	}

	return resp.StatusCode, resp.Body.Close()
}

func TestChatClient_RefusesARedirectAwayFromTheEndpoint(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		reached := false
		other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
		t.Cleanup(other.Close)

		gateway := redirectTo(t, status, func(string) string { return other.URL + "/v1" }, nil)

		_, err := post(t, gateway.URL)
		require.Error(t, err, status)
		assert.Contains(t, err.Error(), "from the AI endpoint to "+other.URL, status)
		assert.Contains(t, errors.FlattenHints(err), "ai.base_url", status)

		other.Close()
		assert.False(t, reached, "status %d: the other address got the request", status)
	}
}

func TestChatClient_FollowsARedirectWithinTheEndpoint(t *testing.T) {
	t.Parallel()

	var key, body string

	gateway := redirectTo(t, http.StatusTemporaryRedirect, func(self string) string { return self + "/v1" },
		func(_ http.ResponseWriter, r *http.Request) {
			read, _ := io.ReadAll(r.Body)
			key, body = r.Header.Get("X-Api-Key"), string(read)
		})

	status, err := post(t, gateway.URL)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "fake-key", key)
	assert.Equal(t, "the prompt", body)
}

func TestChatClient_StopsARedirectLoop(t *testing.T) {
	t.Parallel()

	gateway := redirectTo(t, http.StatusTemporaryRedirect, func(self string) string { return self + "/" }, nil)

	_, err := post(t, gateway.URL)
	assert.ErrorContains(t, err, "redirects")
}

func TestOrigin(t *testing.T) {
	t.Parallel()

	parse := func(raw string) string {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		require.NoError(t, err)

		return origin(req.URL)
	}

	assert.Equal(t, parse("https://api.internal.test/v1"), parse("https://API.internal.test:443/other"))
	assert.NotEqual(t, parse("https://api.internal.test"), parse("http://api.internal.test"))
	assert.NotEqual(t, parse("https://api.internal.test"), parse("https://api.internal.test:8443"))
	assert.NotEqual(t, parse("https://api.internal.test"), parse("https://eu.api.internal.test"))
}
