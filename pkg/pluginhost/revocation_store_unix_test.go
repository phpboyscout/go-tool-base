//go:build unix

package pluginhost_test

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"
	"gitlab.com/phpboyscout/go/signing-trust/revocation/revocationtest"

	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
)

func recordOf(t *testing.T, auth authority, list pluginhost.RevocationList) revocation.Record {
	t.Helper()

	a, err := revocation.NewAuthority(auth.public)
	require.NoError(t, err)

	verified, err := a.Verify("mytool", list.List, list.Signature)
	require.NoError(t, err)

	record, _, err := revocation.Record{}.Merge(verified)
	require.NoError(t, err)

	return record
}

func TestRevocationStore_MeetsTheSharedContract(t *testing.T) {
	t.Parallel()

	file, err := pluginhost.RevocationRecordFile(authorityPub)
	require.NoError(t, err)

	open := func(_ *testing.T, dir string) revocation.Store {
		return pluginhost.NewRunStore(dir, authorityPub, slog.New(slog.DiscardHandler))
	}

	revocationtest.Run(t, revocationtest.Subject{
		Open:       open,
		RecordFile: file,
		// A directory where the lock goes stops a save even for root.
		FailSaves: func(t *testing.T, dir string) revocation.Store {
			t.Helper()

			lock := filepath.Join(dir, file+".lock")
			require.NoError(t, os.Remove(lock))
			require.NoError(t, os.Mkdir(lock, 0o700))

			return open(t, dir)
		},
	})
}

// authorityPub is fixed because the shared contract runs this binary again, and
// both processes must open the same record.
const authorityPub = `untrusted comment: minisign public key 56475AA75463474C
RWRWR1qnVGNHTAOhB7/zzhC+HXDdGOdLwJln5NYwm6UNXx3chmQSVTG4
`

// The comment sigillum writes in a .pub file names the key by the same ID.
func TestRevocationRecordFile_IsNamedByTheKeyID(t *testing.T) {
	t.Parallel()

	name, err := pluginhost.RevocationRecordFile(authorityPub)
	require.NoError(t, err)
	assert.Equal(t, "plugin-revocations-56475AA75463474C.json", name)

	_, err = pluginhost.RevocationRecordFile("not a key")
	require.Error(t, err)
}

// Spec 0223 D82: a tool that replaces its authority key starts a new record,
// and going back to the old key finds the old one.
func TestHost_ANewAuthorityKeyStartsANewRecord(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)

	heavy := []revocation.Build{{Digest: pluginhost.Digest([]byte("plugin v1")), Since: revokedSince}}
	f.carry(t, f.auth.sign(t, "", 1, revocation.List{Tool: "mytool", Builds: heavy}))

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, pluginhost.ErrPluginRevoked)
	require.FileExists(t, f.recordPath(t))

	old := f.auth
	f.auth = newAuthority(t)
	f.host.Tool.Plugins.RevocationAuthority = f.auth.public

	_, err = f.host.Prepare(t.Context(), "heavy")
	require.NoError(t, err, "only the old key had revoked it")

	f.carry(t, f.auth.sign(t, "", 2, revocation.List{Tool: "mytool", Builds: heavy}))
	_, err = f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, pluginhost.ErrPluginRevoked, "the new key's list applies")

	f.carry(t, f.auth.sign(t, "", 3, revocation.List{Tool: "mytool"}))

	f.host.Tool.Plugins.RevocationAuthority = old.public
	_, err = f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, pluginhost.ErrPluginRevoked, "the old key's record is still there")
}

// A key that signs plugin lists and a key that rotates release keys are
// separate settings, and neither does the other's work.
func TestHost_ARotationAuthorityDoesNotSignPluginLists(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)
	f.host.Tool.Plugins.RevocationAuthority = ""
	f.host.Tool.Signing.RotationAuthorityKeys = []string{f.auth.public}
	f.carry(t, f.auth.list(t, "", 1, pluginKey))

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.NoError(t, err)
	assert.NoFileExists(t, f.recordPath(t))
}

func TestRevocationStore_KeepsWhatEveryWriterAdded(t *testing.T) {
	t.Parallel()
	keys(t)

	dir, auth := privateTempDir(t), newAuthority(t)
	records := []revocation.Record{
		recordOf(t, auth, auth.list(t, "", 1, partnerKey)),
		recordOf(t, auth, auth.list(t, "", 1, strayKey)),
		recordOf(t, auth, auth.list(t, "", 1, pluginKey)),
	}

	var wg sync.WaitGroup
	for _, record := range records {
		wg.Go(func() {
			_, err := pluginhost.NewRevocationStore(dir, auth.public, slog.New(slog.DiscardHandler)).Add(t.Context(), record)
			assert.NoError(t, err)
		})
	}

	wg.Wait()

	stored, err := pluginhost.NewRevocationStore(dir, auth.public, slog.New(slog.DiscardHandler)).Load(t.Context())
	require.NoError(t, err)
	assert.Len(t, stored.Keys(), len(records))
}

func TestHost_AnUnreadableRevocationRecordStopsEveryPlugin(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)

	path := f.recordPath(t)
	require.NoError(t, os.WriteFile(path, []byte("{"), 0o600))
	f.carry(t, f.auth.list(t, "", 1, strayKey))

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, pluginhost.ErrRevocationRecord)
	assert.Contains(t, err.Error(), path)
	assert.Contains(t, errors.FlattenHints(err), "forgets every revoke")

	left, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "{", string(left), "a damaged record is left for a person to look at")
}

// A directory at the record's path fails the read itself, for root too.
func TestHost_ARecordThatCannotBeReadIsNotAnEmptyOne(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)

	path := f.recordPath(t)
	require.NoError(t, os.RemoveAll(path))
	require.NoError(t, os.Mkdir(path, 0o700))

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, pluginhost.ErrRevocationRecord)
	assert.Contains(t, err.Error(), path)

	store := pluginhost.NewRunStore(filepath.Dir(path), f.host.Tool.Plugins.RevocationAuthority, slog.New(slog.DiscardHandler))

	_, err = store.Load(t.Context())
	require.ErrorIs(t, err, pluginhost.ErrRevocationRecord)

	_, err = store.Add(t.Context(), revocation.Record{})
	require.ErrorIs(t, err, pluginhost.ErrRevocationRecord)
}

func TestHost_AReadOnlyDirectoryStillRevokesForTheRun(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root writes to a read-only directory")
	}

	f := newHostFixture(t)
	f.trust(t)

	list := f.auth.list(t, "", 1, pluginKey)
	f.host.Tool.Plugins.RevocationList, f.host.Tool.Plugins.RevocationListSignature = list.List, list.Signature

	require.NoError(t, os.Chmod(f.host.UserDir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(f.host.UserDir, 0o700) })

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, verify.ErrSignerRevoked)

	f.host.Tool.Plugins.RevocationList = nil
	_, err = f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, verify.ErrSignerRevoked, "the run remembers what it could not save")
	assert.Contains(t, f.log.String(), "not stored")
}

func TestHost_InAGitCheckoutAnotherHostOfTheRunKnowsTheRevoke(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	require.NoError(t, os.Mkdir(filepath.Join(f.host.UserDir, ".git"), 0o700))
	f.trust(t)

	list := f.auth.list(t, "", 1, pluginKey)
	f.host.Tool.Plugins.RevocationListURL = "https://keys.example.test/" + revocation.ListFile
	other := *f.host
	other.HTTPClient = &http.Client{Transport: serve{"/" + revocation.ListFile: list.List, "/" + revocation.SignatureFile: list.Signature}}
	other.RefreshRevocations(t.Context())

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, verify.ErrSignerRevoked)
	assert.NoFileExists(t, f.recordPath(t), "a repository could have supplied it")
}

func TestHost_ARevokedBuildIsRefusedAndAnotherBuildRuns(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)

	digest := pluginhost.Digest([]byte("plugin v1"))
	f.carry(t, f.auth.sign(t, "", 1, revocation.List{
		Tool: "mytool", Builds: []revocation.Build{{Digest: digest, Since: revokedSince}},
	}))

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, pluginhost.ErrPluginRevoked)
	assert.Contains(t, err.Error(), "heavy: build "+digest+" (since 2026-11-30)")
	assert.Contains(t, errors.FlattenHints(err), "mytool plugin trust heavy")

	_, err = f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeUser})
	require.ErrorIs(t, err, pluginhost.ErrPluginRevoked, "trusting it again is refused too")

	f.build(t, "plugin v2", &pluginKey)
	f.trust(t)

	_, err = f.host.Prepare(t.Context(), "heavy")
	require.NoError(t, err, "the same key's other builds still run")
}
