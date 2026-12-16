package pluginhost

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"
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

	h := secretHost(t, "github:\n  auth:\n    value: forge-token\nplugins:\n  noddy:\n    other:\n      value: x\n")
	listed := []string{"plugins.noddy.token", "github.auth"}

	for name, key := range map[string]string{
		"unlisted":            "plugins.noddy.other",
		"outside its subtree": "github.auth",
		"another plugin's":    "plugins.other.token",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			resp := h.answerSecret(t.Context(), "noddy", listed, &pluginv1.SecretRequest{Id: 7, Key: key})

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
		return string(h.answerSecret(t.Context(), "noddy", []string{"plugins.noddy.token"},
			&pluginv1.SecretRequest{Key: "plugins.noddy.token"}).GetValue())
	}

	assert.Equal(t, "first", ask())

	value = "rotated"
	assert.Equal(t, "rotated", ask(), "a rotated credential is picked up (D35, D63)")
}

func TestAnswerSecret_WithoutConfigNamesTheKey(t *testing.T) {
	t.Parallel()

	h := &Host{Logger: slog.New(slog.DiscardHandler)}

	resp := h.answerSecret(t.Context(), "noddy", []string{"plugins.noddy.token"}, &pluginv1.SecretRequest{Key: "plugins.noddy.token"})
	assert.Equal(t, "plugins.noddy.token is not set", resp.GetError())
}
