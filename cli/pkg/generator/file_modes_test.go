package generator

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Only a script is executable, and a regenerate leaves the modes it finds (#385).
func TestGenerateSkeleton_OnlyScriptsAreExecutable(t *testing.T) {
	t.Parallel()

	path, source := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(source, "setup"), []byte("#!/bin/sh\necho hi\n"), DefaultFileMode))
	require.NoError(t, os.WriteFile(filepath.Join(source, "EXTRA.md"), []byte("extra\n"), DefaultFileMode))

	g := newSkeletonGeneratorForTest(t, afero.NewOsFs())
	cfg := bootstrapSkeletonConfig(path, ManifestBootstrap{})
	cfg.Templates = []TemplateSource{{Type: TemplateSourceLocal, Location: source, Name: "house"}}
	require.NoError(t, g.GenerateSkeleton(context.Background(), cfg))

	var executable []string

	require.NoError(t, filepath.WalkDir(path, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		info, err := entry.Info()
		if err != nil {
			return err
		}

		if info.Mode().Perm()&0o111 != 0 {
			executable = append(executable, strings.TrimPrefix(file, path+"/"))
		}

		return nil
	}))

	assert.Equal(t, []string{"setup"}, executable)

	config := filepath.Join(path, ".goreleaser.yaml")
	require.NoError(t, os.Chmod(config, 0o755))

	again := newSkeletonGeneratorForTest(t, afero.NewOsFs())
	again.config.Path, again.config.Overwrite = path, "allow"
	require.NoError(t, os.WriteFile(config, []byte("# edited\n"), 0o755))
	require.NoError(t, again.RegenerateProject(context.Background()))

	content, err := os.ReadFile(config)
	require.NoError(t, err)
	require.NotContains(t, string(content), "# edited", "the file was written again")

	info, err := os.Stat(config)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
}

func TestTrackedFileMode(t *testing.T) {
	t.Parallel()

	script, err := skeletonAssets.ReadFile("assets/skeleton/scripts/move-pointer.sh")
	require.NoError(t, err)

	assert.Equal(t, os.FileMode(0o755), trackedFileMode(script))
	assert.Equal(t, os.FileMode(0o644), trackedFileMode([]byte("# not a script\n#!/bin/sh\n")))
	assert.Equal(t, os.FileMode(0o644), trackedFileMode(nil))
}
