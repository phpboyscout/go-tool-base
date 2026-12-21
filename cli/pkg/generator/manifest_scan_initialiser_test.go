package generator

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// A command generated with an initialiser carries a second constructor in
// init.go, which setup.Register wires under init. It is part of the command,
// not another command, so the scan neither records nor refuses it.
func TestScanCommands_ReadsAnInitialisersCommandAsPartOfItsCommand(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	p := &props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Config: emptyTestStore(t)}

	g := New(p, &Config{})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }

	require.NoError(t, g.GenerateSkeleton(t.Context(), SkeletonConfig{
		Name: "probe", Repo: "test/probe", Host: "github.com", Description: "d", Path: path,
		Features: []ManifestFeature{{Name: "changelog", Enabled: false}, {Name: "docs", Enabled: false}},
	}))
	addCmd(t, p, path, "greet", "root", func(c *Config) { c.WithInitializer = true })

	commands, err := New(p, &Config{Path: path}).scanCommands(filepath.Join(path, "pkg", "cmd"))
	require.NoError(t, err)

	require.Len(t, commands, 1)
	assert.Equal(t, "greet", commands[0].Name)
	assert.True(t, commands[0].WithInitializer)
	assert.Empty(t, commands[0].Commands)
}
