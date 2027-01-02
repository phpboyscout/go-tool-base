package gcpsource_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/gcpsource"
)

func settings(t *testing.T, yaml string) config.Reader {
	t.Helper()

	store, err := config.NewStore(t.Context(), config.WithReaders(config.NamedSource{Name: "s", Content: []byte(yaml)}))
	require.NoError(t, err)

	return store.View()
}

// A project is never guessed: credentials name a principal, not a project.
func TestProject(t *testing.T) {
	t.Parallel()

	got, err := gcpsource.Project(settings(t, "project: acme\n"))
	require.NoError(t, err)
	assert.Equal(t, "acme", got)

	_, err = gcpsource.Project(settings(t, "location: global\n"))
	require.ErrorIs(t, err, gcpsource.ErrNoProject)
}
