package pluginhost

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

func secretHost(t *testing.T, yaml string) *Host {
	t.Helper()

	store, err := config.NewStore(t.Context(), config.WithReaders(config.NamedSource{Name: "settings", Content: []byte(yaml)}))
	require.NoError(t, err)

	return &Host{Logger: slog.New(slog.DiscardHandler), Config: func() config.Reader { return store.View() }}
}

func TestAnswerSecret_RefusesWhatThePluginMayNotHave(t *testing.T) {
	t.Parallel()

	h := secretHost(t, "github:\n  auth:\n    value: forge-token\nplugins:\n  noddy:\n    other:\n      value: x\n    pending:\n      value: y\n")
	grant := secretGrant{
		listed:   []string{"plugins.noddy.token", "plugins.noddy.pending", "github.auth"},
		approved: []string{"plugins.noddy.token", "github.auth"},
	}

	for name, key := range map[string]string{
		"unlisted":            "plugins.noddy.other",
		"outside its subtree": "github.auth",
		"another plugin's":    "plugins.other.token",
		"not approved (D35)":  "plugins.noddy.pending",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			resp := h.answerSecret(t.Context(), "noddy", grant, &pluginv1.SecretRequest{Id: 7, Key: key})

			assert.Equal(t, uint64(7), resp.GetId())
			assert.Nil(t, resp.GetValue(), "spec 0223 D63")
			assert.Contains(t, resp.GetError(), key)
		})
	}
}

func TestAnswerSecret_ResolvesFreshOnEachAsk(t *testing.T) {
	t.Parallel()

	value := "first"

	h := &Host{Logger: slog.New(slog.DiscardHandler)}
	h.Config = func() config.Reader {
		store, err := config.NewStore(t.Context(), config.WithReaders(config.NamedSource{
			Name: "settings", Content: []byte("plugins:\n  noddy:\n    token:\n      value: " + value + "\n"),
		}))
		require.NoError(t, err)

		return store.View()
	}

	ask := func() string {
		return string(h.answerSecret(t.Context(), "noddy", tokenGrant,
			&pluginv1.SecretRequest{Key: "plugins.noddy.token"}).GetValue())
	}

	assert.Equal(t, "first", ask())

	value = "rotated"
	assert.Equal(t, "rotated", ask(), "a rotated credential is picked up (D35, D63)")
}

func TestAnswerSecret_WithoutConfigNamesTheKey(t *testing.T) {
	t.Parallel()

	h := &Host{Logger: slog.New(slog.DiscardHandler)}

	resp := h.answerSecret(t.Context(), "noddy", tokenGrant, &pluginv1.SecretRequest{Key: "plugins.noddy.token"})
	assert.Equal(t, "plugins.noddy.token is not set", resp.GetError())
}

var tokenGrant = secretGrant{listed: []string{"plugins.noddy.token"}, approved: []string{"plugins.noddy.token"}}

func TestResolveSecret_NotApprovedSaysWhereToApproveIt(t *testing.T) {
	t.Parallel()

	_, err := secretHost(t, "").resolveSecret(t.Context(), "noddy",
		secretGrant{listed: []string{"plugins.noddy.token"}}, "plugins.noddy.token")

	require.ErrorIs(t, err, ErrSecretRefused, "a plugin never trusted approves nothing (D42)")
	assert.Contains(t, err.Error(), "plugins.noddy.token is not approved for noddy")
	assert.Contains(t, errors.FlattenHints(err), "approved_secrets")
}
