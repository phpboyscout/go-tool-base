package config_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cfg "gitlab.com/phpboyscout/go/config"
	configafero "gitlab.com/phpboyscout/go/config-afero"
	configtoml "gitlab.com/phpboyscout/go/config-toml"
	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/internal/formtest"
	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/config"
	"gitlab.com/phpboyscout/go-tool-base/pkg/credentialposture"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// TestCmdSet_EmbeddedMergeContainerPersists proves config set works in the
// embedded-merge configuration GTB produces for InitCmd-disabled tools: the
// store carries an embedded-defaults reader layer plus a declared config file
// that does not exist yet. Apply must route the write to that file layer and
// create the file.
func TestCmdSet_EmbeddedMergeContainerPersists(t *testing.T) {
	t.Parallel()

	testutil.EachConfigDir(t, testCmdSet_EmbeddedMergeContainerPersists)
}

func testCmdSet_EmbeddedMergeContainerPersists(t *testing.T, style props.ConfigDir) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	path := "/home/u/.settool/config.yaml"

	store, err := cfg.NewStore(t.Context(),
		cfg.WithReaders(cfg.NamedSource{Name: "embedded", Content: []byte("existing:\n  key: value\n")}),
		cfg.WithFiles(configafero.Wrap(fs), path),
	)
	require.NoError(t, err)

	p := &props.Props{Config: store, FS: fs, Tool: props.Tool{Name: "settool", Config: props.ConfigSpec{Dir: style}}}
	cmd := config.NewCmdSet(p, config.NewMasker())
	cmd.SetArgs([]string{"new.key", "hello"})

	require.NoError(t, cmd.Execute())

	data, err := afero.ReadFile(fs, path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "hello")
	// The embedded default is not dumped into the created file.
	assert.NotContains(t, string(data), "existing")
	// The live store already reflects the write — no reload needed.
	assert.Equal(t, "hello", p.Config.View().GetString("new.key"))
	assert.Equal(t, "value", p.Config.View().GetString("existing.key"))

	exists, err := afero.DirExists(fs, setup.ConfigDir(p.Tool))
	require.NoError(t, err)
	assert.True(t, exists, "the tool's own directory is made ready for the write")
}

func TestCmdSet_WritesValue(t *testing.T) {
	t.Parallel()

	p, fs, path := newFileConfig(t, "# keep me\nlog:\n  level: info\n")

	cmd := config.NewCmdSet(p, config.NewMasker())

	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"log.level", "debug"})

	require.NoError(t, cmd.Execute())

	assert.Contains(t, buf.String(), "log.level")
	assert.Contains(t, buf.String(), "debug")

	// The document is edited in place: the value changed and the comment
	// survived the write.
	data, err := afero.ReadFile(fs, path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "level: debug")
	assert.Contains(t, string(data), "# keep me")

	// Apply publishes the new snapshot — the live store reflects the change.
	assert.Equal(t, "debug", p.Config.View().GetString("log.level"))
}

func TestCmdSet_NilConfig(t *testing.T) {
	t.Parallel()

	p := &props.Props{Config: nil}
	cmd := config.NewCmdSet(p, config.NewMasker())
	cmd.SetArgs([]string{"log.level", "debug"})

	err := cmd.Execute()
	assert.Error(t, err)
}

// TestCmdSet_HardensPreexistingFilePerms pins the R4 hardening invariant on
// the write path: go/config preserves an existing file's mode, so a config
// file that arrived group/world-readable would keep those bits after a
// credential write. config set must re-tighten it to 0600. Runs against a real
// OS temp dir because afero's memmap FS does not model chmod faithfully.
func TestCmdSet_HardensPreexistingFilePerms(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("log:\n  level: info\n"), 0o644))

	fs := afero.NewOsFs()
	store, err := cfg.NewStore(t.Context(), cfg.WithFiles(configafero.Wrap(fs), path))
	require.NoError(t, err)

	p := &props.Props{Config: store, FS: fs, Tool: props.Tool{Name: "tool"}, Logger: logger.NewNoop()}

	cmd := config.NewCmdSet(p, config.NewMasker())
	cmd.SetArgs([]string{"github.auth.value", "ghp_secret"})
	require.NoError(t, cmd.Execute())

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(),
		"config set must re-tighten a pre-existing config file to owner-only")
}

// projectLocalConfig builds Props whose store's writable file is a
// project-local ".<tool>.yaml", so set routes credential writes there.
func projectLocalConfig(t *testing.T, contents string) (*props.Props, afero.Fs, string) {
	t.Helper()

	fs := afero.NewMemMapFs()
	path := "/repo/.tool.yaml"
	require.NoError(t, afero.WriteFile(fs, path, []byte(contents), 0o600))

	store, err := cfg.NewStore(t.Context(), cfg.WithFiles(configafero.Wrap(fs), path))
	require.NoError(t, err)

	return &props.Props{
		Config: store,
		FS:     fs,
		Tool:   props.Tool{Name: "tool"},
		Logger: logger.NewNoop(),
	}, fs, path
}

// TestCmdSet_SensitiveProjectLocalWrite_WarnsAndProceeds covers the credential
// guard on a committable file. Its stdin is not a terminal, so the
// non-interactive branch runs: a warning is emitted to stderr and the write
// proceeds (a project-local secret can be legitimate — it is never blocked).
func TestCmdSet_SensitiveProjectLocalWrite_WarnsAndProceeds(t *testing.T) {
	t.Parallel()

	p, fs, path := projectLocalConfig(t, "log:\n  level: info\n")
	p.IO = props.StdIO{Stdin: &bytes.Buffer{}}

	cmd := config.NewCmdSet(p, config.NewMasker())
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"github.auth.value", "ghp_committed_secret"})

	require.NoError(t, cmd.Execute())

	assert.Contains(t, errBuf.String(), "Warning")
	assert.Contains(t, errBuf.String(), "project-local")
	assert.NotContains(t, out.String(), "aborted")

	// The write still lands — the guard warns, it does not block.
	data, err := afero.ReadFile(fs, path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "ghp_committed_secret")
}

// The credential warning used to recognise a project file only by a .yaml
// name, so under spec 0204 D16 a .tool.toml project file would silently miss
// it (D23). The warning fires for the project file in any format.
func TestCmdSet_SensitiveProjectLocalWrite_WarnsInEveryFormat(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	path := "/repo/.tool.toml"
	require.NoError(t, afero.WriteFile(fs, path, []byte("[log]\nlevel = \"info\"\n"), 0o600))

	store, err := cfg.NewStore(t.Context(), cfg.WithBackend(cfg.NewCodecBackend(configafero.Wrap(fs), path, configtoml.Codec{})))
	require.NoError(t, err)

	p := &props.Props{Config: store, FS: fs, Tool: props.Tool{Name: "tool"}, Logger: logger.NewNoop(), IO: props.StdIO{Stdin: &bytes.Buffer{}}}

	cmd := config.NewCmdSet(p, config.NewMasker())
	var errBuf bytes.Buffer
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"github.auth.value", "ghp_committed_secret"})

	require.NoError(t, cmd.Execute())
	assert.Contains(t, errBuf.String(), "project-local")
}

// TestCmdSet_NonSensitiveProjectLocalWrite_NoWarning confirms the guard is
// scoped to credentials: an ordinary key written to the same project-local
// file produces no warning.
func TestCmdSet_NonSensitiveProjectLocalWrite_NoWarning(t *testing.T) {
	t.Parallel()

	p, _, _ := projectLocalConfig(t, "log:\n  level: info\n")

	cmd := config.NewCmdSet(p, config.NewMasker())
	var errBuf bytes.Buffer
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"log.level", "debug"})

	require.NoError(t, cmd.Execute())
	assert.NotContains(t, errBuf.String(), "Warning")
}

// TestCmdSet_SensitiveGlobalWrite_NoWarning confirms the guard does not fire
// for a credential written to the user's private (non-project-local) config —
// that is the normal, safe destination.
func TestCmdSet_SensitiveGlobalWrite_NoWarning(t *testing.T) {
	t.Parallel()

	p, _, _ := newFileConfig(t, "log:\n  level: info\n") // path base is config.yaml

	cmd := config.NewCmdSet(p, config.NewMasker())
	var errBuf bytes.Buffer
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"github.auth.value", "ghp_private_ok"})

	require.NoError(t, cmd.Execute())
	assert.NotContains(t, errBuf.String(), "Warning")
}

// At a terminal the confirmation decides, and input that ends before an answer
// writes nothing (#254).
func TestCmdSet_SensitiveProjectLocalWrite_AsksAtATerminal(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		answers []string
		written bool
		failed  bool
	}{
		"yes":            {answers: []string{"y"}, written: true},
		"no":             {answers: []string{"n"}},
		"no answer":      {failed: true},
		"one not listed": {answers: []string{"maybe"}, failed: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p, fs, path := projectLocalConfig(t, "log:\n  level: info\n")
			p.IO = formtest.AccessibleTTY(formtest.Answers(tc.answers...))

			cmd := config.NewCmdSet(p, config.NewMasker())
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs([]string{"github.auth.value", "ghp_committed_secret"})

			err := cmd.Execute()
			if tc.failed {
				require.ErrorIs(t, err, setup.ErrInputEnded)
			} else {
				require.NoError(t, err)
			}

			data, err := afero.ReadFile(fs, path)
			require.NoError(t, err)
			assert.Equal(t, tc.written, strings.Contains(string(data), "ghp_committed_secret"))
		})
	}
}

func TestCmdSet_CoerceBool(t *testing.T) {
	t.Parallel()

	p, fs, path := newFileConfig(t, "feature:\n  enabled: false\n")

	cmd := config.NewCmdSet(p, config.NewMasker())
	cmd.SetArgs([]string{"feature.enabled", "true"})

	require.NoError(t, cmd.Execute())

	// Stored as a native bool, not the string "true".
	assert.Equal(t, true, p.Config.View().Get("feature.enabled"))

	data, err := afero.ReadFile(fs, path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "enabled: true")
}

func TestCmdSet_CoerceInt(t *testing.T) {
	t.Parallel()

	p, fs, path := newFileConfig(t, "server:\n  port: 8080\n")

	cmd := config.NewCmdSet(p, config.NewMasker())
	cmd.SetArgs([]string{"server.port", "9090"})

	require.NoError(t, cmd.Execute())

	assert.Equal(t, 9090, p.Config.View().GetInt("server.port"))

	data, err := afero.ReadFile(fs, path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "port: 9090")
}

// userAndProjectConfig builds Props whose store layers a user config.yaml
// under a project-local .tool.yaml, for a tool that keeps accounts.** out of
// project files (spec 0231).
func userAndProjectConfig(t *testing.T, patterns ...string) (*props.Props, afero.Fs, string, string) {
	t.Helper()

	if len(patterns) == 0 {
		patterns = []string{"accounts.**"}
	}

	fs := afero.NewMemMapFs()
	user, project := "/home/u/.tool/config.yaml", "/repo/.tool.yaml"
	require.NoError(t, afero.WriteFile(fs, user, []byte("log:\n  level: info\n"), 0o600))
	require.NoError(t, afero.WriteFile(fs, project, []byte("log:\n  level: info\n"), 0o600))

	store, err := cfg.NewStore(t.Context(), cfg.WithFiles(configafero.Wrap(fs), user, project))
	require.NoError(t, err)

	return &props.Props{
		Config: store,
		FS:     fs,
		Tool:   props.Tool{Name: "tool", Config: props.ConfigSpec{NotFromProject: patterns}},
		Logger: logger.NewNoop(),
		IO:     props.StdIO{Stdin: &bytes.Buffer{}},
	}, fs, user, project
}

// Spec 0231 D4: a covered key routed at a project file goes to the user's
// config instead, and the command says where.
func TestCmdSet_NotFromProjectKeyGoesToTheUserConfig(t *testing.T) {
	t.Parallel()

	for _, pattern := range []string{"accounts.**", "accounts.*"} {
		t.Run(pattern, func(t *testing.T) {
			t.Parallel()
			setsTheKeyInTheUserConfig(t, pattern)
		})
	}
}

func setsTheKeyInTheUserConfig(t *testing.T, pattern string) {
	t.Helper()

	p, fs, user, project := userAndProjectConfig(t, pattern)

	cmd := config.NewCmdSet(p, config.NewMasker())
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"accounts.github.token", "ghp_mine"})

	require.NoError(t, cmd.Execute())

	data, err := afero.ReadFile(fs, user)
	require.NoError(t, err)
	assert.Contains(t, string(data), "ghp_mine")

	data, err = afero.ReadFile(fs, project)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "ghp_mine")

	assert.Contains(t, errBuf.String(), user)
	assert.NotContains(t, errBuf.String(), "Warning", "nothing is bound for the project file, so there is nothing to confirm")
}

func TestCmdSet_UncoveredKeyStillGoesToTheProjectFile(t *testing.T) {
	t.Parallel()

	p, fs, _, project := userAndProjectConfig(t)

	cmd := config.NewCmdSet(p, config.NewMasker())
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"log.level", "debug"})

	require.NoError(t, cmd.Execute())

	data, err := afero.ReadFile(fs, project)
	require.NoError(t, err)
	assert.Contains(t, string(data), "debug")
}

func TestCmdSet_ConfirmsWithoutTheSecret(t *testing.T) {
	t.Parallel()

	token := "ghp_" + strings.Repeat("a", 36)

	for _, tt := range []struct{ name, key, value, want string }{
		{"a credential key", "github.auth.value", "hunter22", "set github.auth.value = ****er22\n"},
		{"a token under an ordinary key", "note", token, "set note = " + strings.Repeat("*", 36) + "aaaa\n"},
		{"a setting", "log.level", "debug", "set log.level = debug\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p, _, _ := newFileConfig(t, "log:\n  level: info\n")
			cmd := config.NewCmdSet(p, config.NewMasker(config.WithLiteralKeys("github.auth.value")))

			var out bytes.Buffer

			cmd.SetOut(&out)
			cmd.SetArgs([]string{tt.key, tt.value})
			require.NoError(t, cmd.Execute())

			assert.Equal(t, tt.want, out.String())
			assert.Equal(t, tt.value, p.Config.View().GetString(tt.key), "the file still holds the value given")
		})
	}
}

func TestSubcommands_ANilMaskerStillMasks(t *testing.T) {
	t.Parallel()

	const token = "plain-looking-value"

	for name, tc := range map[string]struct {
		cmd  func(*props.Props, *config.Masker) *cobra.Command
		args []string
	}{
		"set":  {config.NewCmdSet, []string{"github.auth.value", token}},
		"get":  {config.NewCmdGet, []string{"github.auth.value"}},
		"list": {config.NewCmdList, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			reg := features.NewRegistry()
			credentialposture.RegisterOn(reg, credentialposture.Descriptor{Owner: "forge", LiteralKey: "github.auth.value"})

			p, _, _ := newFileConfig(t, "github:\n  auth:\n    value: "+token+"\n")

			set, err := features.Resolve(reg.Snapshot(), nil)
			require.NoError(t, err)

			p.Features = set

			var out bytes.Buffer

			cmd := tc.cmd(p, nil)
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			cmd.SetArgs(tc.args)
			require.NoError(t, cmd.Execute())
			assert.Contains(t, out.String(), "alue")
			assert.NotContains(t, out.String(), token)
		})
	}
}
