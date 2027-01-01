package setup

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestResolveTargetPath_CountsInstallsNotSpellings(t *testing.T) {
	t.Parallel()

	const warning = "multiple installations detected"

	for name, tt := range map[string]struct {
		onPath func(t *testing.T, root, running string) string
		warns  bool
	}{
		"a linked folder, as Fedora's /usr/sbin": {onPath: func(t *testing.T, root, running string) string {
			link := filepath.Join(root, "sbin")
			requireSymlink(t, filepath.Dir(running), link)

			return filepath.Join(link, "tool")
		}},
		"a link to the binary": {onPath: func(t *testing.T, root, running string) string {
			link := filepath.Join(root, "tool")
			requireSymlink(t, running, link)

			return link
		}},
		"two separate files": {warns: true, onPath: func(t *testing.T, root, _ string) string {
			other := filepath.Join(root, "tool")
			require.NoError(t, os.WriteFile(other, []byte("tool"), 0o600))

			return other
		}},
		// An update replaces one name and leaves the other on the old file.
		"two hard links": {warns: true, onPath: func(t *testing.T, root, running string) string {
			other := filepath.Join(root, "tool")
			require.NoError(t, os.Link(running, other))

			return other
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			running := filepath.Join(root, "bin", "tool")
			require.NoError(t, os.Mkdir(filepath.Dir(running), 0o700))
			require.NoError(t, os.WriteFile(running, []byte("tool"), 0o600))

			onPath := tt.onPath(t, root, running)

			var log bytes.Buffer

			s := &SelfUpdater{
				logger:       slog.New(slog.NewTextHandler(&log, nil)),
				Tool:         props.Tool{Name: "tool"},
				osExecutable: func() (string, error) { return running, nil },
				execLookPath: func(string) (string, error) { return onPath, nil },
				io:           props.StdIO{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard},
			}

			got, err := s.resolveTargetPath(t.Context())
			require.NoError(t, err)
			assert.Equal(t, running, got)
			assert.Equal(t, tt.warns, strings.Contains(log.String(), warning), log.String())
		})
	}
}

func requireSymlink(t *testing.T, target, link string) {
	t.Helper()

	if err := os.Symlink(target, link); err != nil {
		t.Skipf("this system does not allow symbolic links here: %v", err)
	}
}
