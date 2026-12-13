//go:build unix

package pluginhost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// privateDir is t.TempDir without the group write a umask of 0002 leaves on
// it, which the ownership check refuses.
func privateDir(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o700))

	return dir
}

func pluginDir(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(privateDir(t), "plugins")
	require.NoError(t, os.Mkdir(dir, 0o700))

	return dir
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()

	require.NoError(t, os.WriteFile(path, []byte(content), mode))
	require.NoError(t, os.Chmod(path, mode))
}

func byName(plugins []Plugin) map[string]Plugin {
	out := map[string]Plugin{}
	for _, p := range plugins {
		out[p.Name] = p
	}

	return out
}

func TestDiscover_FindsPluginsAndEntryFiles(t *testing.T) {
	t.Parallel()

	dir := pluginDir(t)
	elsewhere := filepath.Join(privateDir(t), "opt")
	require.NoError(t, os.Mkdir(elsewhere, 0o755))

	target := filepath.Join(elsewhere, "mytool-service")
	writeFile(t, target, "#!/bin/sh\n", 0o755)

	writeFile(t, filepath.Join(dir, "mytool-heavy"), "#!/bin/sh\n", 0o755)
	writeFile(t, filepath.Join(dir, "mytool-heavy.sig"), "sig", 0o644)
	writeFile(t, filepath.Join(dir, "mytool-service.path"), target+"\n", 0o644)
	writeFile(t, filepath.Join(dir, "README"), "not a plugin", 0o644)
	writeFile(t, filepath.Join(dir, "othertool-x"), "#!/bin/sh\n", 0o755)

	found, err := discover(dir, "mytool", os.Getuid())
	require.NoError(t, err)

	plugins := byName(found.Plugins)
	require.Len(t, plugins, 2)

	heavy := plugins["heavy"]
	require.NoError(t, heavy.Problem)
	assert.Equal(t, filepath.Join(dir, "mytool-heavy"), heavy.Target)
	assert.Empty(t, heavy.Entry)

	service := plugins["service"]
	require.NoError(t, service.Problem)
	assert.Equal(t, target, service.Target)
	assert.Equal(t, filepath.Join(dir, "mytool-service.path"), service.Entry)
}

func TestDiscover_MissingDirectoryIsNoPlugins(t *testing.T) {
	t.Parallel()

	found, err := discover(filepath.Join(privateDir(t), "absent"), "mytool", os.Getuid())
	require.NoError(t, err)
	assert.Empty(t, found.Plugins)
}

func TestDiscover_KeepsAProblemPluginListed(t *testing.T) {
	t.Parallel()

	dir := pluginDir(t)
	writeFile(t, filepath.Join(dir, "mytool-gone.path"), "/nonexistent/mytool-gone\n", 0o644)
	writeFile(t, filepath.Join(dir, "mytool-relative.path"), "bin/mytool-relative\n", 0o644)
	writeFile(t, filepath.Join(dir, "mytool-twoline.path"), "/a\n/b\n", 0o644)
	writeFile(t, filepath.Join(dir, "mytool-open"), "#!/bin/sh\n", 0o777)
	writeFile(t, filepath.Join(dir, "mytool-both"), "#!/bin/sh\n", 0o755)
	writeFile(t, filepath.Join(dir, "mytool-both.path"), "/bin/sh\n", 0o644)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "mytool-dir"), 0o700))

	found, err := discover(dir, "mytool", os.Getuid())
	require.NoError(t, err)

	plugins := byName(found.Plugins)
	for name, want := range map[string]error{
		"gone":     ErrPluginMissing,
		"relative": ErrPluginRefused,
		"twoline":  ErrPluginRefused,
		"open":     ErrPluginRefused,
		"both":     ErrPluginRefused,
		"dir":      ErrPluginRefused,
	} {
		require.Containsf(t, plugins, name, "a plugin with a problem stays listed (D30)")
		assert.ErrorIsf(t, plugins[name].Problem, want, "%s", name)
	}
}

func TestDiscover_ReportsNamesItCannotUse(t *testing.T) {
	t.Parallel()

	dir := pluginDir(t)
	writeFile(t, filepath.Join(dir, "mytool-Heavy"), "#!/bin/sh\n", 0o755)
	writeFile(t, filepath.Join(dir, "mytool-"), "#!/bin/sh\n", 0o755)

	found, err := discover(dir, "mytool", os.Getuid())
	require.NoError(t, err)
	assert.Empty(t, found.Plugins)
	assert.ElementsMatch(t, []string{"mytool-Heavy", "mytool-"}, found.Ignored)
}

func TestDiscover_RefusesADirectoryOthersCanWrite(t *testing.T) {
	t.Parallel()

	dir := pluginDir(t)
	writeFile(t, filepath.Join(dir, "mytool-heavy"), "#!/bin/sh\n", 0o755)
	require.NoError(t, os.Chmod(dir, 0o777))

	found, err := discover(dir, "mytool", os.Getuid())
	require.NoError(t, err)

	require.Len(t, found.Plugins, 1)
	require.ErrorIs(t, found.Plugins[0].Problem, ErrPluginRefused)
	assert.Contains(t, found.Plugins[0].Problem.Error(), dir)
}

func TestDiscover_RefusesAPluginAnotherUserOwns(t *testing.T) {
	t.Parallel()

	dir := pluginDir(t)
	plugin := filepath.Join(dir, "mytool-heavy")
	writeFile(t, plugin, "#!/bin/sh\n", 0o755)

	runner := os.Getuid() + 1
	if os.Getuid() == 0 {
		// Root's own files always pass, so as root the plugin is given away instead.
		require.NoError(t, os.Chown(plugin, 4242, 4242))
		runner = 0
	}

	found, err := discover(dir, "mytool", runner)
	require.NoError(t, err)

	require.Len(t, found.Plugins, 1)
	assert.ErrorIs(t, found.Plugins[0].Problem, ErrPluginRefused)
}

func TestDiscover_ChecksAnEntryTargetThroughItsSymlinks(t *testing.T) {
	t.Parallel()

	dir := pluginDir(t)

	open := filepath.Join(privateDir(t), "open")
	require.NoError(t, os.Mkdir(open, 0o700))
	writeFile(t, filepath.Join(open, "real"), "#!/bin/sh\n", 0o755)
	require.NoError(t, os.Chmod(open, 0o777))

	tidy := filepath.Join(privateDir(t), "tidy")
	require.NoError(t, os.Mkdir(tidy, 0o700))
	require.NoError(t, os.Symlink(filepath.Join(open, "real"), filepath.Join(tidy, "link")))

	writeFile(t, filepath.Join(dir, "mytool-linked.path"), filepath.Join(tidy, "link")+"\n", 0o644)

	found, err := discover(dir, "mytool", os.Getuid())
	require.NoError(t, err)

	require.Len(t, found.Plugins, 1)
	require.ErrorIs(t, found.Plugins[0].Problem, ErrPluginRefused)
	assert.Contains(t, found.Plugins[0].Problem.Error(), open)
}

func TestCheckOwnership_RootStickyIsAllowedOnlyAbove(t *testing.T) {
	t.Parallel()

	info, err := os.Lstat("/tmp")
	if err != nil || info.Mode()&os.ModeSticky == 0 {
		t.Skip("no sticky /tmp")
	}

	require.ErrorIs(t, checkOwnership("/tmp", os.Getuid()), ErrPluginRefused,
		"a directory anyone can add to is never the plugin directory")
	require.NoError(t, checkOwnership(privateDir(t), os.Getuid()))
}
