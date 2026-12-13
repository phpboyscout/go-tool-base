package pluginhost_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
)

const (
	digestA = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestB = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	digestC = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
)

func TestParseTrustFile_ReadsVersionOne(t *testing.T) {
	t.Parallel()

	f, err := pluginhost.ParseTrustFile([]byte(`version: 1
plugins:
  heavy:
    digest: ` + digestA + `
    signer: 0123456789ABCDEF0123456789ABCDEF01234567
    approved_keys: [heavy.region]
    approved_secrets: [plugins.heavy.token]
    transport: tcp
    tree: {use: heavy}
    source: {kind: static}
`))
	require.NoError(t, err)

	r, ok := f.Plugins["heavy"]
	require.True(t, ok)
	assert.Equal(t, digestA, r.Digest)
	assert.Equal(t, "0123456789ABCDEF0123456789ABCDEF01234567", r.Signer)
	assert.Equal(t, []string{"heavy.region"}, r.ApprovedKeys)
	assert.Equal(t, []string{"plugins.heavy.token"}, r.ApprovedSecrets)
	assert.Equal(t, pluginhost.TransportTCP, r.Transport)
	assert.Equal(t, map[string]any{"use": "heavy"}, r.Tree)
}

func TestParseTrustFile_EmptyIsEmpty(t *testing.T) {
	t.Parallel()

	for name, data := range map[string]string{
		"no bytes":      "",
		"whitespace":    "\n  \n",
		"only comments": "# nothing trusted yet\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f, err := pluginhost.ParseTrustFile([]byte(data))
			require.NoError(t, err)
			assert.Empty(t, f.Plugins)
		})
	}
}

func TestParseTrustFile_Refuses(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		data string
		is   error
		want string
	}{
		"no version": {
			data: "plugins: {}\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "version",
		},
		"version zero": {
			data: "version: 0\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "version",
		},
		"newer version": {
			data: "version: 2\nplugins: {}\nsomething_new: true\n",
			is:   pluginhost.ErrTrustFileVersion,
			want: "version 2",
		},
		"unknown top-level field": {
			data: "version: 1\ntrusted_keys: [abc]\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "line 2",
		},
		"unknown record field": {
			data: "version: 1\nplugins:\n  heavy:\n    digest: " + digestA + "\n    verify: false\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "line 5",
		},
		"duplicate plugin": {
			data: "version: 1\nplugins:\n  heavy:\n    digest: " + digestA + "\n  heavy:\n    digest: " + digestB + "\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "line 5",
		},
		"malformed digest": {
			data: "version: 1\nplugins:\n  heavy:\n    digest: md5:abc\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "heavy",
		},
		"missing digest": {
			data: "version: 1\nplugins:\n  heavy:\n    signer: ABC\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "heavy",
		},
		"unknown transport": {
			data: "version: 1\nplugins:\n  heavy:\n    digest: " + digestA + "\n    transport: pigeon\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "pigeon",
		},
		"bad name": {
			data: "version: 1\nplugins:\n  ../heavy:\n    digest: " + digestA + "\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "../heavy",
		},
		"not a mapping": {
			data: "- version: 1\n",
			is:   pluginhost.ErrTrustFileInvalid,
		},
		"two documents": {
			data: "version: 1\n---\nversion: 1\n",
			is:   pluginhost.ErrTrustFileInvalid,
			want: "one document",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := pluginhost.ParseTrustFile([]byte(tc.data))
			require.ErrorIs(t, err, tc.is)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestTrustFile_PutKeepsTransportOnRetrust(t *testing.T) {
	t.Parallel()

	f := pluginhost.TrustFile{}
	f.Put("heavy", pluginhost.Record{Digest: digestA, Transport: pluginhost.TransportStdio})
	f.Put("heavy", pluginhost.Record{Digest: digestB})

	assert.Equal(t, digestB, f.Plugins["heavy"].Digest)
	assert.Equal(t, pluginhost.TransportStdio, f.Plugins["heavy"].Transport)
}

func TestTrustFile_MarshalRoundTrips(t *testing.T) {
	t.Parallel()

	f := pluginhost.TrustFile{}
	f.Put("heavy", pluginhost.Record{Digest: digestA, Signer: "ABC", ApprovedKeys: []string{"heavy.region"}})
	f.Put("light", pluginhost.Record{Digest: digestB, Transport: pluginhost.TransportUnix})

	data, err := f.Marshal()
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(data), "version: 1\n"), string(data))

	back, err := pluginhost.ParseTrustFile(data)
	require.NoError(t, err)
	assert.Equal(t, f.Plugins, back.Plugins)
}

func TestTrustFile_ForgetRemovesRecord(t *testing.T) {
	t.Parallel()

	f := pluginhost.TrustFile{}
	f.Put("heavy", pluginhost.Record{Digest: digestA})

	assert.True(t, f.Forget("heavy"))
	assert.False(t, f.Forget("heavy"))
	assert.Empty(t, f.Plugins)
}

func trustFiles(user, system map[string]string) pluginhost.TrustFiles {
	build := func(digests map[string]string) pluginhost.TrustFile {
		f := pluginhost.TrustFile{}
		for name, digest := range digests {
			f.Put(name, pluginhost.Record{Digest: digest, ApprovedKeys: []string{digest[7:9]}})
		}

		return f
	}

	return pluginhost.TrustFiles{User: build(user), System: build(system)}
}

func TestTrustFiles_SelectVerified(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		user, system map[string]string
		running      string
		scope        pluginhost.Scope
		is           error
	}{
		"user record matches": {
			user: map[string]string{"heavy": digestA}, system: map[string]string{"heavy": digestA},
			running: digestA, scope: pluginhost.ScopeUser,
		},
		"admin upgrade does not lock out the user's older build": {
			user: map[string]string{"heavy": digestA}, system: map[string]string{"heavy": digestB},
			running: digestA, scope: pluginhost.ScopeUser,
		},
		"system record matches when the user's is stale": {
			user: map[string]string{"heavy": digestA}, system: map[string]string{"heavy": digestB},
			running: digestB, scope: pluginhost.ScopeSystem,
		},
		"system only": {
			system:  map[string]string{"heavy": digestB},
			running: digestB, scope: pluginhost.ScopeSystem,
		},
		"neither matches": {
			user: map[string]string{"heavy": digestA}, system: map[string]string{"heavy": digestB},
			running: digestC, is: pluginhost.ErrPluginChanged,
		},
		"never trusted": {
			running: digestC, is: pluginhost.ErrPluginNotTrusted,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			sel, err := trustFiles(tc.user, tc.system).Select("heavy", tc.running, true)
			if tc.is != nil {
				require.ErrorIs(t, err, tc.is)
				assert.Contains(t, err.Error(), "plugin trust heavy")

				return
			}

			require.NoError(t, err)
			assert.True(t, sel.Matched)
			assert.Equal(t, tc.scope, sel.Scope)
			assert.Equal(t, tc.running, sel.Record.Digest, "a record comes whole from one file")
		})
	}
}

func TestTrustFiles_SelectUnverified(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		user, system map[string]string
		scope        pluginhost.Scope
		matched      bool
		digest       string
	}{
		"matching record wins as with verification on": {
			user: map[string]string{"heavy": digestA}, system: map[string]string{"heavy": digestC},
			scope: pluginhost.ScopeSystem, matched: true, digest: digestC,
		},
		"no match falls to the user's approvals": {
			user: map[string]string{"heavy": digestA}, system: map[string]string{"heavy": digestB},
			scope: pluginhost.ScopeUser, digest: digestA,
		},
		"no match and no user record falls to the system's": {
			system: map[string]string{"heavy": digestB},
			scope:  pluginhost.ScopeSystem, digest: digestB,
		},
		"never trusted gets nothing approved": {
			scope: pluginhost.ScopeNone,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			sel, err := trustFiles(tc.user, tc.system).Select("heavy", digestC, false)
			require.NoError(t, err)
			assert.Equal(t, tc.scope, sel.Scope)
			assert.Equal(t, tc.matched, sel.Matched)
			assert.Equal(t, tc.digest, sel.Record.Digest)
		})
	}
}

func TestTrustFiles_Overrides(t *testing.T) {
	t.Parallel()

	files := trustFiles(
		map[string]string{"heavy": digestA, "light": digestA, "mine": digestA},
		map[string]string{"heavy": digestB, "light": digestA, "theirs": digestB},
	)

	assert.Equal(t, []string{"heavy", "light"}, files.Overrides())
}
