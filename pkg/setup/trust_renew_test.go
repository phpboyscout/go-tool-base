package setup_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

const (
	renewBefore = "log:\n  level: info\n"
	renewAfter  = "log:\n  level: debug\n"
	renewOther  = "log:\n  level: warn\n"
)

var renewTool = props.Tool{Name: "mytool"}

func sum(contents string) [sha256.Size]byte { return sha256.Sum256([]byte(contents)) }

func assertTrusted(t *testing.T, fs afero.Fs, path string, want bool) {
	t.Helper()

	got, err := setup.IsProjectConfigTrusted(fs, renewTool, path)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func trustStoreFile(t *testing.T) string {
	t.Helper()

	home, err := os.UserHomeDir()
	require.NoError(t, err)

	return filepath.Join(home, ".mytool", "trusted-projects.yaml")
}

func TestRenewProjectConfigTrust_KeepsTheToolsOwnWriteTrusted(t *testing.T) {
	fs, path := writeProjectFile(t, renewBefore)
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, path))
	require.NoError(t, afero.WriteFile(fs, path, []byte(renewAfter), 0o600))
	assertTrusted(t, fs, path, false)

	renewed, err := setup.RenewProjectConfigTrust(fs, renewTool, path, sum(renewBefore), sum(renewAfter))
	require.NoError(t, err)
	assert.True(t, renewed)
	assertTrusted(t, fs, path, true)
}

func TestRenewProjectConfigTrust_AnEditAfterTheWriteStaysUntrusted(t *testing.T) {
	fs, path := writeProjectFile(t, renewBefore)
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, path))
	require.NoError(t, afero.WriteFile(fs, path, []byte(renewOther), 0o600))

	renewed, err := setup.RenewProjectConfigTrust(fs, renewTool, path, sum(renewBefore), sum(renewAfter))
	require.NoError(t, err)
	assert.True(t, renewed)
	assertTrusted(t, fs, path, false)
}

func TestRenewProjectConfigTrust_AnEditBeforeTheWriteIsNotTrusted(t *testing.T) {
	fs, path := writeProjectFile(t, renewBefore)
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, path))
	require.NoError(t, afero.WriteFile(fs, path, []byte(renewAfter), 0o600))

	renewed, err := setup.RenewProjectConfigTrust(fs, renewTool, path, sum(renewOther), sum(renewAfter))
	require.NoError(t, err)
	assert.False(t, renewed)
	assertTrusted(t, fs, path, false)
}

func TestRenewProjectConfigTrust_NeverGrantsTrust(t *testing.T) {
	fs, path := writeProjectFile(t, renewAfter)

	renewed, err := setup.RenewProjectConfigTrust(fs, renewTool, path, sum(renewBefore), sum(renewAfter))
	require.NoError(t, err)
	assert.False(t, renewed)
	assertTrusted(t, fs, path, false)

	_, err = fs.Stat(trustStoreFile(t))
	require.ErrorIs(t, err, os.ErrNotExist, "no trust store is created")
}

func TestRenewProjectConfigTrust_RefusesAPathThatIsNotAbsolute(t *testing.T) {
	fs, path := writeProjectFile(t, renewBefore)
	t.Chdir(filepath.Dir(path))

	// The working directory as the process sees it, which a symlinked temp
	// directory would spell differently.
	resolved, err := filepath.Abs(filepath.Base(path))
	require.NoError(t, err)
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, resolved))

	for _, given := range []string{"", ".mytool.yaml", "./.mytool.yaml"} {
		renewed, err := setup.RenewProjectConfigTrust(fs, renewTool, given, sum(renewBefore), sum(renewAfter))
		require.NoError(t, err)
		assert.False(t, renewed, "%q", given)
	}

	assertTrusted(t, fs, resolved, true)
}

func TestRenewProjectConfigTrust_IgnoresAStoreInACheckout(t *testing.T) {
	fs, path := writeProjectFile(t, renewBefore)
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, path))

	recorded, err := afero.ReadFile(fs, trustStoreFile(t))
	require.NoError(t, err)

	home, err := os.UserHomeDir()
	require.NoError(t, err)
	require.NoError(t, fs.MkdirAll(filepath.Join(home, ".git"), 0o700))

	renewed, err := setup.RenewProjectConfigTrust(fs, renewTool, path, sum(renewBefore), sum(renewAfter))
	require.NoError(t, err)
	assert.False(t, renewed)

	now, err := afero.ReadFile(fs, trustStoreFile(t))
	require.NoError(t, err)
	assert.Equal(t, string(recorded), string(now))
}

func TestRenewProjectConfigTrust_ADamagedStoreIsAnError(t *testing.T) {
	fs, path := writeProjectFile(t, renewBefore)
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, path))
	require.NoError(t, afero.WriteFile(fs, trustStoreFile(t), []byte("trusted: [not-a-map\n"), 0o600))

	renewed, err := setup.RenewProjectConfigTrust(fs, renewTool, path, sum(renewBefore), sum(renewAfter))
	require.Error(t, err)
	assert.False(t, renewed)
}

var errNoWrite = errors.New("read-only")

// writeRefusingFs reads as usual and refuses every new or replaced file.
type writeRefusingFs struct{ afero.Fs }

func (writeRefusingFs) OpenFile(string, int, os.FileMode) (afero.File, error) {
	return nil, errNoWrite
}

func (writeRefusingFs) Create(string) (afero.File, error) { return nil, errNoWrite }

func (writeRefusingFs) Rename(string, string) error { return errNoWrite }

func TestRenewProjectConfigTrust_AFailedWriteRenewsNothing(t *testing.T) {
	fs, path := writeProjectFile(t, renewBefore)
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, path))

	renewed, err := setup.RenewProjectConfigTrust(writeRefusingFs{fs}, renewTool, path, sum(renewBefore), sum(renewAfter))
	require.ErrorIs(t, err, errNoWrite)
	assert.False(t, renewed)
	assertTrusted(t, fs, path, true)
}

func TestRenewProjectConfigTrust_LeavesOtherRecordsAlone(t *testing.T) {
	fs, path := writeProjectFile(t, renewBefore)
	other := filepath.Join(t.TempDir(), ".mytool.yaml")
	require.NoError(t, afero.WriteFile(fs, other, []byte(renewOther), 0o600))
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, path))
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, other))

	_, err := setup.RenewProjectConfigTrust(fs, renewTool, path, sum(renewBefore), sum(renewAfter))
	require.NoError(t, err)
	assertTrusted(t, fs, other, true)
}

func TestRenewProjectConfigTrust_IgnoresARelativeRecord(t *testing.T) {
	fs, path := writeProjectFile(t, renewBefore)
	require.NoError(t, setup.TrustProjectConfig(fs, renewTool, path))

	before := sum(renewBefore)
	record := "trusted:\n  .mytool.yaml: " + hex.EncodeToString(before[:]) + "\n"
	require.NoError(t, afero.WriteFile(fs, trustStoreFile(t), []byte(record), 0o600))

	renewed, err := setup.RenewProjectConfigTrust(fs, renewTool, ".mytool.yaml", before, sum(renewAfter))
	require.NoError(t, err)
	assert.False(t, renewed)
}
