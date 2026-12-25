package setup

import (
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestTelemetryDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	tool := props.Tool{Name: "mytool"}
	fs := afero.NewMemMapFs()

	assert.Equal(t, filepath.Join(home, ".mytool"), TelemetryDir(fs, tool), "the directory need not exist")

	require.NoError(t, fs.MkdirAll(filepath.Join(home, ".git"), 0o755))
	assert.Empty(t, TelemetryDir(fs, tool), "a repository could hold the files")
}
