package installscript_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	assetName  = "gtb_Testos_arm64.tar.gz"
	assetStore = "https://store.test/v1.2.3/"
)

// fakeReleaseCurl answers the API call from FAKE_DIR/release.json, and any
// other URL from the file in FAKE_DIR with the URL's last element. It records
// each call's arguments.
const fakeReleaseCurl = `#!/usr/bin/env bash
printf '%s\n' "$*" >> "$FAKE_DIR/calls"
out="" url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift ;;
    -H|-w) shift ;;
    -*) ;;
    *) url="$1" ;;
  esac
  shift
done
case "$url" in
  https://gitlab.com/api/*) cat "$FAKE_DIR/release.json"; printf '\n200' ;;
  *) cp "$FAKE_DIR/${url##*/}" "$out" ;;
esac
`

const fakeUname = `#!/usr/bin/env bash
[ "$1" = -m ] && echo aarch64 || echo Testos
`

func archiveOf(t *testing.T, name, content string) []byte {
	t.Helper()

	var buf bytes.Buffer

	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}))
	_, err := tw.Write([]byte(content))
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())

	return buf.Bytes()
}

func link(name string) string {
	return fmt.Sprintf(`{"name":%q,"url":%q,"direct_asset_url":"https://gitlab.com/downloads/interstitial"}`, name, assetStore+name)
}

// #345: GitLab answers an asset's direct_asset_url with an HTML page and a 200.
func TestInstallScript_InstallsOnlyTheReleasedArchive(t *testing.T) {
	t.Parallel()

	for _, tool := range []string{"bash", "jq", "tar"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}

	script, err := filepath.Abs("../../docs/install.sh")
	require.NoError(t, err)

	archive := archiveOf(t, "gtb", "the released gtb")
	sum := sha256.Sum256(archive)
	checksums := hex.EncodeToString(sum[:]) + "  " + assetName + "\n"
	both := link(assetName) + "," + link("checksums.txt")

	for name, tc := range map[string]struct {
		links, checksums string
		served           []byte
		refusal          string
	}{
		"the released archive":        {both, checksums, archive, ""},
		"a page in its place":         {both, checksums, []byte("<html>You are being redirected</html>"), "is not the released"},
		"an archive not in the list":  {both, "00  other.tar.gz\n", archive, "do not list"},
		"a release with no checksums": {link(assetName), checksums, archive, "has no checksums.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fake, bin, home, work := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			for path, content := range map[string]string{
				filepath.Join(fake, "release.json"):  `{"assets":{"links":[` + tc.links + `]}}`,
				filepath.Join(fake, "checksums.txt"): tc.checksums,
				filepath.Join(fake, assetName):       string(tc.served),
				filepath.Join(fake, "interstitial"):  "<html>You are being redirected</html>",
				filepath.Join(bin, "curl"):           fakeReleaseCurl,
				filepath.Join(bin, "uname"):          fakeUname,
			} {
				require.NoError(t, os.WriteFile(path, []byte(content), 0o755))
			}

			cmd := exec.Command("bash", script)
			cmd.Dir = work
			cmd.Env = []string{
				"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
				"HOME=" + home,
				"TMPDIR=" + work,
				"GTB_NON_INTERACTIVE=true",
				"GITLAB_TOKEN=a-secret-token",
				"FAKE_DIR=" + fake,
			}

			out, err := cmd.CombinedOutput()
			installed := filepath.Join(home, ".local", "bin", "gtb")

			if tc.refusal == "" {
				require.NoError(t, err, string(out))

				got, readErr := os.ReadFile(installed)
				require.NoError(t, readErr)
				assert.Equal(t, "the released gtb", string(got))
			} else {
				require.Error(t, err, "the install stops")
				assert.Contains(t, string(out), tc.refusal)
				assert.NoFileExists(t, installed)
			}

			left, err := os.ReadDir(work)
			require.NoError(t, err)
			assert.Empty(t, left, "nothing is left behind")

			calls, err := os.ReadFile(filepath.Join(fake, "calls"))
			require.NoError(t, err)

			for call := range bytes.Lines(calls) {
				if bytes.Contains(call, []byte("a-secret-token")) {
					assert.Contains(t, string(call), "https://gitlab.com/api/", "the token goes to the API only")
				}
			}
		})
	}
}
