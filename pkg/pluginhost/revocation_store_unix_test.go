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

	open := func(_ *testing.T, dir string) revocation.Store {
		return pluginhost.NewRunStore(dir, slog.New(slog.DiscardHandler))
	}

	revocationtest.Run(t, revocationtest.Subject{
		Open:       open,
		RecordFile: pluginhost.RevocationRecordFile,
		// A directory where the lock goes stops a save even for root.
		FailSaves: func(t *testing.T, dir string) revocation.Store {
			t.Helper()

			lock := filepath.Join(dir, pluginhost.RevocationRecordFile+".lock")
			require.NoError(t, os.Remove(lock))
			require.NoError(t, os.Mkdir(lock, 0o700))

			return open(t, dir)
		},
	})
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
			_, err := pluginhost.NewRevocationStore(dir, slog.New(slog.DiscardHandler)).Add(t.Context(), record)
			assert.NoError(t, err)
		})
	}

	wg.Wait()

	stored, err := pluginhost.NewRevocationStore(dir, slog.New(slog.DiscardHandler)).Load(t.Context())
	require.NoError(t, err)
	assert.Len(t, stored.Keys(), len(records))
}

func TestHost_AnUnreadableRevocationRecordStopsEveryPlugin(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)

	path := filepath.Join(f.host.UserDir, pluginhost.RevocationRecordFile)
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
	assert.NoFileExists(t, filepath.Join(f.host.UserDir, pluginhost.RevocationRecordFile), "a repository could have supplied it")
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
