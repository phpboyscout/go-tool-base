package generator

import (
	"bufio"
	"bytes"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// builtTreeIgnores are the top-level commands a generated root carries that
// no manifest lists: the framework's and its features', and cobra's own.
var builtTreeIgnores = func() map[string]bool {
	ignored := map[string]bool{"completion": true, "mcp": true}
	maps.Copy(ignored, featureCommandNames)
	maps.Copy(ignored, frameworkCommandNames)

	return ignored
}()

// assertManifestMatchesTheBuiltTree compares three trees of the scaffold at
// path: the manifest the commands were added to, the one a source scan
// rebuilds, and the one the built tool registers (#302). The scan reads source
// and cannot see what the tool really registers, so only the binary can show a
// command recorded under the wrong parent, or recorded and never registered.
// Hidden commands are left out of all three, as completion omits them.
func assertManifestMatchesTheBuiltTree(t *testing.T, g *Generator, path, bin string) {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(path, ".gtb", "manifest.yaml"))
	require.NoError(t, err)

	m, err := decodeManifest(data)
	require.NoError(t, err)

	scanned, err := g.scanCommands(filepath.Join(path, "pkg", "cmd"))
	require.NoError(t, err)

	built := builtCommandPaths(t, bin)

	assert.Equal(t, built, manifestCommandPaths(m.Commands, ""), "the manifest's tree is the built tool's")
	assert.Equal(t, built, manifestCommandPaths(scanned, ""), "the scanned tree is the built tool's")
}

func manifestCommandPaths(commands []ManifestCommand, parent string) []string {
	var paths []string

	for _, c := range commands {
		if c.Hidden {
			continue
		}

		p := strings.TrimPrefix(parent+"/"+c.Name, "/")
		paths = append(paths, p)
		paths = append(paths, manifestCommandPaths(c.Commands, p)...)
	}

	slices.Sort(paths)

	return paths
}

// builtCommandPaths walks the tool's tree through cobra's __complete, which
// names a command's available subcommands. A generated command declares no
// argument completion, so everything it answers below one is a subcommand.
func builtCommandPaths(t *testing.T, bin string) []string {
	t.Helper()

	var paths []string

	queue := [][]string{nil}

	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]

		for _, name := range subcommandsOf(t, bin, at) {
			if len(at) == 0 && builtTreeIgnores[name] {
				continue
			}

			next := append(slices.Clone(at), name)
			paths = append(paths, strings.Join(next, "/"))
			queue = append(queue, next)
		}
	}

	slices.Sort(paths)

	return paths
}

func subcommandsOf(t *testing.T, bin string, at []string) []string {
	t.Helper()

	cmd := exec.Command(bin, append(append([]string{"__complete"}, at...), "")...) //nolint:gosec // test-only: the scaffold's own binary
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}

	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	require.NoErrorf(t, cmd.Run(), "__complete %s", strings.Join(at, " "))

	var names []string

	lines := bufio.NewScanner(&stdout)
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, ":") {
			break
		}

		if name, _, _ := strings.Cut(line, "\t"); name != "" && name != "help" {
			names = append(names, name)
		}
	}

	return names
}
