//go:build unix

package pluginhost_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

type hostFixture struct {
	host   *pluginhost.Host
	log    *syncBuffer
	auth   authority
	plugin string
}

func privateTempDir(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o700))

	return dir
}

// newHostFixture is a host for "mytool" with the plugin "heavy", signed by the
// plugin key, in its plugin directory.
// notRoot is the fixture's effective user ID unless a test runs it as root.
const notRoot = 4242

// alice is a user a system trust describes the plugin as; the fixture's
// describe is faked, so nothing runs as her.
var alice = pluginhost.RunAs{Name: "alice", UID: 4243, GID: 4243}

func newHostFixture(t *testing.T) *hostFixture {
	t.Helper()
	keys(t)

	userDir := filepath.Join(privateTempDir(t), "mytool")
	require.NoError(t, os.MkdirAll(filepath.Join(userDir, pluginhost.DirName), 0o700))

	f := &hostFixture{
		log:    &syncBuffer{},
		auth:   newAuthority(t),
		plugin: filepath.Join(userDir, pluginhost.DirName, "mytool-heavy"),
	}

	f.host = &pluginhost.Host{
		Tool: props.Tool{
			Name:    "mytool",
			Plugins: props.PluginHostConfig{Keys: [][]byte{pluginKey.pub}, RevocationAuthority: f.auth.public},
		},
		Logger:     slog.New(slog.NewTextHandler(f.log, nil)),
		HTTPClient: &http.Client{Transport: refuseNetwork{}},
		UserDir:    userDir,
		Euid:       func() int { return notRoot },
	}

	f.build(t, "plugin v1", &pluginKey)

	pluginhost.SkipDescribe(f.host)

	return f
}

// recordPath is the revocation record of the fixture's authority.
func (f *hostFixture) recordPath(t *testing.T) string {
	t.Helper()

	name, err := pluginhost.RevocationRecordFile(f.auth.public)
	require.NoError(t, err)

	return filepath.Join(f.host.UserDir, name)
}

// build writes the plugin's bytes, signed by signer when there is one.
func (f *hostFixture) build(t *testing.T, content string, signer *testKey) {
	t.Helper()

	require.NoError(t, os.WriteFile(f.plugin, []byte(content), 0o700))
	require.NoError(t, os.Chmod(f.plugin, 0o700))

	_ = os.Remove(f.plugin + ".sig")
	if signer != nil {
		require.NoError(t, os.WriteFile(f.plugin+".sig", signer.sign(t, []byte(content)), 0o600))
	}
}

type refuseNetwork struct{}

func (refuseNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, assert.AnError
}

func TestHost_PrepareRunsATrustedSignedPlugin(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)

	record, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeUser})
	require.NoError(t, err)
	assert.Equal(t, pluginKey.fingerprint(), record.Signer)

	prepared, err := f.host.Prepare(t.Context(), "heavy")
	require.NoError(t, err)
	assert.Equal(t, []byte("plugin v1"), prepared.Binary, "the bytes checked are the bytes that run")
	assert.Equal(t, pluginhost.ScopeUser, prepared.Selection.Scope)
	assert.True(t, prepared.Selection.Matched)

	info, err := os.Stat(f.host.TrustFilePath(pluginhost.ScopeUser))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestHost_PrepareRefuses(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		arrange func(t *testing.T, f *hostFixture)
		is      error
		want    string
	}{
		"never trusted": {
			arrange: func(*testing.T, *hostFixture) {},
			is:      pluginhost.ErrPluginNotTrusted,
			want:    "plugin trust heavy",
		},
		"a new build since trust": {
			arrange: func(t *testing.T, f *hostFixture) {
				f.trust(t)
				f.build(t, "plugin v2", &pluginKey)
			},
			is:   pluginhost.ErrPluginChanged,
			want: "plugin trust heavy",
		},
		"tampered": {
			arrange: func(t *testing.T, f *hostFixture) {
				f.trust(t)
				f.build(t, "plugin v1 and a payload", nil)
				require.NoError(t, os.WriteFile(f.plugin+".sig", pluginKey.sign(t, []byte("plugin v1")), 0o600))
			},
			is: pluginhost.ErrPluginSignature,
		},
		"unsigned": {
			arrange: func(t *testing.T, f *hostFixture) { f.build(t, "plugin v1", nil) },
			is:      pluginhost.ErrPluginSignature,
			want:    ".sig is missing",
		},
		"signed by a stranger": {
			arrange: func(t *testing.T, f *hostFixture) { f.build(t, "plugin v1", &strayKey) },
			is:      pluginhost.ErrPluginSignature,
		},
		"no plugin key": {
			arrange: func(_ *testing.T, f *hostFixture) { f.host.Tool.Plugins.Keys = nil },
			is:      pluginhost.ErrNoPluginKey,
		},
		"revoked by the list beside it": {
			arrange: func(t *testing.T, f *hostFixture) {
				f.trust(t)
				f.carry(t, f.auth.list(t, "", 1, pluginKey))
			},
			is:   verify.ErrSignerRevoked,
			want: "revoked on 2026-11-30",
		},
		"revoked by the list it was built with": {
			arrange: func(t *testing.T, f *hostFixture) {
				f.trust(t)
				list := f.auth.list(t, "", 1, pluginKey)
				f.host.Tool.Plugins.RevocationList = list.List
				f.host.Tool.Plugins.RevocationListSignature = list.Signature
			},
			is: verify.ErrSignerRevoked,
		},
		"an unreadable trust file": {
			arrange: func(t *testing.T, f *hostFixture) {
				f.trust(t)
				require.NoError(t, os.WriteFile(f.host.TrustFilePath(pluginhost.ScopeUser), []byte("version: 1\nverify: off\n"), 0o600))
			},
			is:   pluginhost.ErrTrustFileInvalid,
			want: pluginhost.TrustFileName,
		},
		"an unreadable system trust file, with a good record in the user's": {
			arrange: func(t *testing.T, f *hostFixture) {
				f.trust(t)
				f.host.SystemDir = privateTempDir(t)
				require.NoError(t, os.WriteFile(f.host.TrustFilePath(pluginhost.ScopeSystem), []byte("version: 1\nverify: off\n"), 0o600))
			},
			is:   pluginhost.ErrTrustFileInvalid,
			want: pluginhost.TrustFileName,
		},
		"a trust file another user can write": {
			arrange: func(t *testing.T, f *hostFixture) {
				f.trust(t)
				require.NoError(t, os.Chmod(f.host.TrustFilePath(pluginhost.ScopeUser), 0o666))
			},
			is:   pluginhost.ErrTrustFileInvalid,
			want: "written by other users",
		},
		"missing": {
			arrange: func(t *testing.T, f *hostFixture) { require.NoError(t, os.Remove(f.plugin)) },
			is:      pluginhost.ErrPluginMissing,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newHostFixture(t)
			tc.arrange(t, f)

			_, err := f.host.Prepare(t.Context(), "heavy")
			require.ErrorIs(t, err, tc.is)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func (f *hostFixture) trust(t *testing.T) {
	t.Helper()

	_, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeUser})
	require.NoError(t, err)
}

func (f *hostFixture) carry(t *testing.T, list pluginhost.RevocationList) {
	t.Helper()

	path, signature := pluginhost.RevocationFiles(f.plugin)
	require.NoError(t, os.WriteFile(path, list.List, 0o600))
	require.NoError(t, os.WriteFile(signature, list.Signature, 0o600))
}

func TestHost_UnverifiedRunsAnythingAndSaysSo(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.host.Tool.Plugins = props.PluginHostConfig{Unverified: true}
	f.build(t, "unsigned plugin", nil)

	prepared, err := f.host.Prepare(t.Context(), "heavy")
	require.NoError(t, err)
	assert.Equal(t, pluginhost.ScopeNone, prepared.Selection.Scope, "a plugin never trusted gets nothing approved (D42)")
	assert.Contains(t, f.log.String(), "plugin verification off")

	record, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeUser})
	require.NoError(t, err)
	assert.Empty(t, record.Signer)
	assert.Equal(t, pluginhost.Digest([]byte("unsigned plugin")), record.Digest)
}

// Spec 0223 OQ50: a tool that checks no signer has nothing a list could revoke.
func TestHost_UnverifiedReadsNoRevocationList(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.host.Tool.Plugins.Unverified = true
	f.host.Tool.Plugins.RevocationListURL = "https://keys.example.test/mytool/plugin-" + revocation.ListFile

	var requests atomic.Int32
	f.host.HTTPClient = &http.Client{Transport: countRequests{&requests}}

	f.carry(t, f.auth.sign(t, "", 1, revocation.List{
		Tool: "mytool", Builds: []revocation.Build{{Digest: pluginhost.Digest([]byte("plugin v1")), Since: revokedSince}},
	}))

	_, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeUser})
	require.NoError(t, err)

	f.host.RefreshRevocations(t.Context())

	_, err = f.host.Prepare(t.Context(), "heavy")
	require.NoError(t, err, "a revoked build runs")
	assert.Zero(t, requests.Load(), "no list is fetched")
	assert.NoFileExists(t, f.recordPath(t))
}

func TestHost_TrustKeepsThePinnedTransport(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)

	pinned := "version: 1\nplugins:\n  heavy:\n    digest: " + pluginhost.Digest([]byte("plugin v1")) +
		"\n    signer: " + pluginKey.fingerprint() + "\n    transport: stdio\n"
	require.NoError(t, os.WriteFile(f.host.TrustFilePath(pluginhost.ScopeUser), []byte(pinned), 0o600))

	f.build(t, "plugin v2", &pluginKey)
	record, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeUser})
	require.NoError(t, err)
	assert.Equal(t, pluginhost.TransportStdio, record.Transport)
	assert.Equal(t, pluginhost.Digest([]byte("plugin v2")), record.Digest)
}

func TestHost_ConcurrentTrustsKeepEveryRecord(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	path := f.host.TrustFilePath(pluginhost.ScopeUser)

	const writers = 20

	var wg sync.WaitGroup

	errs := make(chan error, 2*writers)

	for i := range writers {
		wg.Go(func() {
			name := fmt.Sprintf("plugin%02d", i)
			errs <- pluginhost.PutRecord(f.host, pluginhost.ScopeUser, name, pluginhost.Record{Digest: pluginhost.Digest([]byte(name))})
		})

		wg.Go(func() {
			data, err := os.ReadFile(path)
			if err == nil {
				_, err = pluginhost.ParseTrustFile(data)
			} else if errors.Is(err, fs.ErrNotExist) {
				err = nil
			}

			errs <- err
		})
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		require.NoError(t, err, "no writer fails and no reader sees a torn file")
	}

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	file, err := pluginhost.ParseTrustFile(data)
	require.NoError(t, err)
	assert.Len(t, file.Plugins, writers, "no writer loses another's record")
}

func TestHost_SystemTrust(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)

	_, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeSystem, As: &alice})
	require.ErrorIs(t, err, pluginhost.ErrSystemTrustUnsupported, "no system directory, no system file")

	f.host.SystemDir = filepath.Join(privateTempDir(t), "etc-mytool")
	_, err = f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeSystem, As: &alice})
	require.NoError(t, err)

	prepared, err := f.host.Prepare(t.Context(), "heavy")
	require.NoError(t, err)
	assert.Equal(t, pluginhost.ScopeSystem, prepared.Selection.Scope)

	assertMode(t, f.host.SystemDir, 0o755)
	assertMode(t, f.host.TrustFilePath(pluginhost.ScopeSystem), 0o644)

	_, err = f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeUser})
	require.NoError(t, err)
	assertMode(t, f.host.TrustFilePath(pluginhost.ScopeUser), 0o600)

	_, err = f.host.Forget("heavy", pluginhost.ScopeSystem)
	require.NoError(t, err)
	assertMode(t, f.host.TrustFilePath(pluginhost.ScopeSystem), 0o644)
}

// Not parallel: the umask is the process's.
func TestHost_SystemTrustIgnoresARestrictiveUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })

	f := newHostFixture(t)
	f.host.SystemDir = filepath.Join(privateTempDir(t), "etc-mytool")

	_, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeSystem, As: &alice})
	require.NoError(t, err)

	assertMode(t, f.host.SystemDir, 0o755)
	assertMode(t, f.host.TrustFilePath(pluginhost.ScopeSystem), 0o644)
}

// assertMode checks the permission bits other users depend on: every user
// reads the system trust file, and only its owner the user's.
func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, want, info.Mode().Perm(), path)
}

func TestHost_Forget(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)

	forgot, err := f.host.Forget("heavy", pluginhost.ScopeUser)
	require.NoError(t, err)
	assert.True(t, forgot)

	forgot, err = f.host.Forget("heavy", pluginhost.ScopeUser)
	require.NoError(t, err)
	assert.False(t, forgot)

	_, err = f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, pluginhost.ErrPluginNotTrusted)
}

// serve answers every request with the files named by URL path.
type serve map[string][]byte

func (s serve) RoundTrip(r *http.Request) (*http.Response, error) {
	body, ok := s[r.URL.Path]
	if !ok {
		return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Body: io.NopCloser(bytes.NewReader(nil)), Request: r}, nil
	}

	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func TestHost_TrustFetchesTheKeysSiteList(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	list := f.auth.list(t, "", 1, pluginKey)
	f.host.Tool.Plugins.RevocationListURL = "https://keys.example.test/mytool/plugin-" + revocation.ListFile
	f.host.HTTPClient = &http.Client{Transport: serve{
		"/mytool/plugin-" + revocation.ListFile:      list.List,
		"/mytool/plugin-" + revocation.SignatureFile: list.Signature,
	}}

	_, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeUser})
	require.ErrorIs(t, err, verify.ErrSignerRevoked)

	f.host.HTTPClient = &http.Client{Transport: refuseNetwork{}}
	_, err = f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, verify.ErrSignerRevoked, "the fetched list was stored and applies offline")
}

func TestHost_RefreshRevocationsStoresTheKeysSiteList(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	list := f.auth.list(t, "", 1, pluginKey)
	f.host.Tool.Plugins.RevocationListURL = "https://keys.example.test/mytool/plugin-" + revocation.ListFile
	f.host.HTTPClient = &http.Client{Transport: serve{
		"/mytool/plugin-" + revocation.ListFile:      list.List,
		"/mytool/plugin-" + revocation.SignatureFile: list.Signature,
	}}

	f.host.RefreshRevocations(t.Context())

	f.host.HTTPClient = &http.Client{Transport: refuseNetwork{}}
	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, verify.ErrSignerRevoked, "the refreshed list was stored and applies offline")
}

func TestHost_RefreshRevocationsWithoutAKeysSiteFetchesNothing(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)

	var requests atomic.Int32
	f.host.HTTPClient = &http.Client{Transport: countRequests{&requests}}

	f.host.RefreshRevocations(t.Context())
	assert.Zero(t, requests.Load())
	assert.Empty(t, f.log.String())
}

// neverAnswers fails each request as timed out, and keeps how long it was
// allowed to take.
type neverAnswers struct{ allowed chan time.Duration }

func (n neverAnswers) RoundTrip(r *http.Request) (*http.Response, error) {
	deadline, ok := r.Context().Deadline()
	if !ok {
		n.allowed <- 0

		return nil, assert.AnError
	}

	n.allowed <- time.Until(deadline)

	return nil, context.DeadlineExceeded
}

func TestPluginTrust_WaitsForTheKeysSiteNoLongerThanTheUpdateCheck(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	allowed := make(chan time.Duration, 1)
	f.host.Tool.Plugins.RevocationListURL = "https://keys.example.test/mytool/plugin-" + revocation.ListFile
	f.host.HTTPClient = &http.Client{Transport: neverAnswers{allowed}}

	_, err := f.run(t, "trust", "heavy")
	require.NoError(t, err, "a site that does not answer does not stop the trust")

	wait := <-allowed
	assert.Positive(t, wait)
	assert.LessOrEqual(t, wait, setup.VersionCheckTimeout)
}

func TestPluginTrust_CountsTheRevokesItLearned(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	list := f.auth.list(t, "", 3, partnerKey)
	f.host.Tool.Plugins.RevocationListURL = "https://keys.example.test/mytool/plugin-" + revocation.ListFile
	f.host.HTTPClient = &http.Client{Transport: serve{
		"/mytool/plugin-" + revocation.ListFile:      list.List,
		"/mytool/plugin-" + revocation.SignatureFile: list.Signature,
	}}

	out, err := f.run(t, "trust", "heavy")
	require.NoError(t, err)
	assert.Contains(t, out, "revokes learned from plugin revocation lists: 1")

	out, err = f.run(t, "trust", "heavy")
	require.NoError(t, err)
	assert.NotContains(t, out, "revokes learned", "nothing new was learned the second time")
}

func TestHost_TrustGoesAheadWhenTheKeysSiteIsDown(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.host.Tool.Plugins.RevocationListURL = "https://keys.example.test/mytool/plugin-" + revocation.ListFile

	f.trust(t)
	assert.Contains(t, f.log.String(), "could not be fetched")
}

// countRequests counts the requests it is sent and answers none.
type countRequests struct{ n *atomic.Int32 }

func (c countRequests) RoundTrip(*http.Request) (*http.Response, error) {
	c.n.Add(1)

	return nil, assert.AnError
}

func TestHost_TrustFetchesNothingFromAURLItRefuses(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.host.Tool.Plugins.RevocationListURL = "http://keys.example.test/mytool/plugin-" + revocation.ListFile

	var requests atomic.Int32
	f.host.HTTPClient = &http.Client{Transport: countRequests{&requests}}

	f.trust(t)
	assert.Zero(t, requests.Load())
	assert.Contains(t, f.log.String(), "must use https")
}

func TestHost_TrustFetchesNothingWithoutARevocationAuthority(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.host.Tool.Plugins.RevocationListURL = "https://keys.example.test/mytool/plugin-" + revocation.ListFile
	f.host.Tool.Plugins.RevocationAuthority = ""

	var requests atomic.Int32
	f.host.HTTPClient = &http.Client{Transport: countRequests{&requests}}

	f.trust(t)
	assert.Zero(t, requests.Load())
	assert.Contains(t, f.log.String(), "no revocation authority")
}

func wkdKey(t *testing.T, k testKey) []byte {
	t.Helper()

	var b bytes.Buffer
	require.NoError(t, k.entity.Serialize(&b))

	return b.Bytes()
}

func TestHost_TrustChecksTheExternalPluginKey(t *testing.T) {
	t.Parallel()

	impostor := newTestKey(t, "plugin")

	for name, tc := range map[string]struct {
		source    string
		published *testKey
		refused   bool
	}{
		"both, published key matches":                    {source: "both", published: &pluginKey},
		"both, another key published at the address":     {source: "both", published: &impostor, refused: true},
		"both, nothing published":                        {source: "both", refused: true},
		"external, published key matches":                {source: "external", published: &pluginKey},
		"external, another key published at the address": {source: "external", published: &impostor, refused: true},
		"external, nothing published":                    {source: "external", refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newHostFixture(t)
			f.host.Tool.Plugins.KeySource = tc.source
			f.host.Tool.Plugins.KeyEmail = "plugin@test.example"

			if tc.published != nil {
				f.host.HTTPClient = &http.Client{Transport: wkdAnyPath{key: wkdKey(t, *tc.published)}}
			}

			_, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeUser})
			if !tc.refused {
				require.NoError(t, err)

				return
			}

			require.Error(t, err)
			assert.NoFileExists(t, f.host.TrustFilePath(pluginhost.ScopeUser), "a refused plugin is not trusted")
		})
	}
}

type wkdAnyPath struct{ key []byte }

func (w wkdAnyPath) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(w.key)), Request: r}, nil
}

func TestNewHost_SharesTheRootsForceQuit(t *testing.T) {
	t.Parallel()

	p := &props.Props{Tool: props.Tool{Name: "mytool"}, Logger: logger.NewNoop(), ForceQuit: &props.ForceQuit{}}

	assert.Same(t, p.ForceQuit, pluginhost.NewHost(p).ForceQuit)
}

func TestNewHost_KnowsWhetherTheToolHasConfigTrust(t *testing.T) {
	t.Parallel()

	tool := props.Tool{Name: "mytool"}
	assert.False(t, pluginhost.NewHost(&props.Props{Tool: tool, Logger: logger.NewNoop()}).HasConfigTrust)

	tool.Features = props.SetFeatures(props.Enable(props.ConfigCmd))
	assert.True(t, pluginhost.NewHost(&props.Props{Tool: tool, Logger: logger.NewNoop()}).HasConfigTrust)
}

func TestNewHost(t *testing.T) {
	t.Parallel()

	h := pluginhost.NewHost(&props.Props{Tool: props.Tool{Name: "mytool"}, FS: afero.NewMemMapFs(), Logger: logger.NewNoop()})
	assert.Equal(t, filepath.Join("/etc", "mytool", pluginhost.TrustFileName), h.TrustFilePath(pluginhost.ScopeSystem))
	assert.Equal(t, filepath.Join(h.UserDir, pluginhost.DirName), h.PluginDir())
	assert.Empty(t, h.TrustFilePath(pluginhost.ScopeNone))
}

func TestHost_ForgetWithoutASystemFile(t *testing.T) {
	t.Parallel()

	_, err := newHostFixture(t).host.Forget("heavy", pluginhost.ScopeSystem)
	require.ErrorIs(t, err, pluginhost.ErrSystemTrustUnsupported)
}

// The applied list is kept in the host's user directory, on the filesystem the
// trust file is on, and still revokes once the carried list is gone.
func TestHost_KeepsTheAppliedListInItsUserDirectory(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)
	f.carry(t, f.auth.list(t, "", 1, pluginKey))

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, verify.ErrSignerRevoked)
	require.FileExists(t, f.recordPath(t))

	list, signature := pluginhost.RevocationFiles(f.plugin)
	require.NoError(t, os.Remove(list))
	require.NoError(t, os.Remove(signature))

	again := *f.host
	_, err = again.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, verify.ErrSignerRevoked)
}

func TestHost_AListBesideThePluginWithoutItsSignatureIsIgnored(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.trust(t)
	f.carry(t, f.auth.list(t, "", 1, pluginKey))

	_, signature := pluginhost.RevocationFiles(f.plugin)
	require.NoError(t, os.Remove(signature))

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.NoError(t, err)
	assert.Contains(t, f.log.String(), "ignoring the plugin revocation list beside the plugin")
}

func TestHost_AKeysSiteThatAnswersBadlyIsLoggedAndTrustGoesAhead(t *testing.T) {
	t.Parallel()

	const url = "https://keys.example.test/mytool/plugin-" + revocation.ListFile

	for name, site := range map[string]serve{
		"no list":          {},
		"no signature":     {"/mytool/plugin-" + revocation.ListFile: []byte("{}")},
		"an oversized one": {"/mytool/plugin-" + revocation.ListFile: bytes.Repeat([]byte("x"), int(revocation.MaxListSize)+1)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newHostFixture(t)
			f.host.Tool.Plugins.RevocationListURL = url
			f.host.HTTPClient = &http.Client{Transport: site}

			f.trust(t)
			assert.Contains(t, f.log.String(), "could not be fetched")
		})
	}
}

func TestHost_AnOversizedSignatureIsRefused(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	require.NoError(t, os.WriteFile(f.plugin+".sig", bytes.Repeat([]byte("x"), int(verify.MaxSignatureSize)+1), 0o600))

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, pluginhost.ErrPluginSignature)
	assert.Contains(t, err.Error(), "larger than")
}

func TestHost_APluginWithAProblemIsRefused(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	require.NoError(t, os.Chmod(f.plugin, 0o722))

	_, err := f.host.Prepare(t.Context(), "heavy")
	require.ErrorIs(t, err, pluginhost.ErrPluginRefused)
}
