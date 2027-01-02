package flags_test

import (
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"
	configafero "gitlab.com/phpboyscout/go/config-afero"
	"gitlab.com/phpboyscout/go/features"
	"gitlab.com/phpboyscout/go/features/backendconformance"

	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/flags"
)

// conformingBackend keeps hold of its store, so the suite can change it.
type conformingBackend struct {
	*flags.ConfigBackend

	store *config.Store
}

func TestConfigBackend_Conformance(t *testing.T) {
	t.Parallel()

	backendconformance.Run(t, backendconformance.Suite{
		New: func(t testing.TB) features.Backend {
			fs := afero.NewMemMapFs()
			require.NoError(t, afero.WriteFile(fs, "/cfg/config.yaml", []byte("log:\n  level: info\n"), 0o600))

			store, err := config.NewStore(t.Context(), config.WithFiles(configafero.Wrap(fs), "/cfg/config.yaml"))
			require.NoError(t, err)

			return &conformingBackend{ConfigBackend: flags.NewConfigBackend(store), store: store}
		},
		Change: func(t testing.TB, b features.Backend) {
			store := b.(*conformingBackend).store
			on, _ := store.View().Get(flags.ConfigKey("beta")).(bool)

			_, err := store.Apply(t.Context(), config.Set(flags.ConfigKey("beta"), !on))
			if err != nil {
				t.Errorf("Apply: %v", err)
			}
		},
	})
}
