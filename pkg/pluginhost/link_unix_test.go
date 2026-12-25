//go:build unix

package pluginhost_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"
	mcpcobra "gitlab.com/phpboyscout/go/mcp/cobra"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"

	"gitlab.com/phpboyscout/go/features"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/mcp"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func TestImportDeclaresTheLinkFeature(t *testing.T) {
	t.Parallel()

	snapshot := features.Default().Snapshot()

	d, ok := snapshot.Lookup(props.PluginsCmd)
	require.True(t, ok)
	assert.Equal(t, props.KindLink, d.FeatureKind())
	assert.True(t, d.DefaultOn())

	fd, isGTB := d.(props.FeatureDescriptor)
	require.True(t, isGTB)
	assert.Equal(t, feature.PackagePath, fd.ConstPackage)

	p, err := props.New(props.Tool{Name: "linked"}, logger.NewNoop(), afero.NewMemMapFs())
	require.NoError(t, err)

	roots := setup.RootCommandsIn(snapshot)[props.PluginsCmd]
	require.Len(t, roots, 1)
	assert.Equal(t, "plugin", roots[0](p).Name())
	require.Len(t, setup.ChecksIn(snapshot)[props.PluginsCmd], 1)
	require.Len(t, setup.UpdateCheckStepsIn(snapshot)[props.PluginsCmd], 1, "the update check fetches the revocation list (spec 0223 D76)")
}

func (f *hostFixture) run(t *testing.T, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	cmd := f.host.Command()
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(&out)

	err := cmd.ExecuteContext(t.Context())

	return out.String(), err
}

func TestPluginCommand_IsKeptFromMCP(t *testing.T) {
	t.Parallel()

	cmd := newHostFixture(t).host.Command()
	assert.False(t, setup.IsExposedToMCP(cmd.Command))
	assert.True(t, setup.IsKeptOffMCP(cmd.Command), "no enable list can publish it (spec 0232 D10)")

	assert.True(t, cmd.HasAlias("plugins"))

	trust, _, err := cmd.Find([]string{"trust"})
	require.NoError(t, err)
	assert.True(t, setup.SkipsConfigCheck(trust), "trust reads no config, so a fresh install can run it")
}

// Spec 0232 D10: the host's real commands stay off MCP even when the tool's
// enable list names them.
func TestHostCommands_StayOffMCPWhenEnabled(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)

	root := &cobra.Command{Use: "tool"}
	root.AddCommand(f.host.Command().Command, &cobra.Command{Use: "post", Short: "p", Run: func(*cobra.Command, []string) {}})

	for _, plugin := range f.host.PluginCommands() {
		root.AddCommand(plugin.Command)
	}

	p := &props.Props{
		Tool:   props.Tool{Name: "tool", MCP: props.MCPConfig{Enable: []string{"heavy", "plugin", "plugin/trust", "post"}}},
		Logger: logger.NewNoop(),
	}

	binding, err := mcpcobra.Bind(root, append(mcp.BindingOptions(p), mcpcobra.WithExecutable(os.Args[0]))...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = binding.Shutdown(context.Background()) })

	var names []string
	for _, operation := range binding.Operations() {
		names = append(names, operation.Definition.Name)
	}

	assert.Equal(t, []string{"tool_post"}, names)
}

func TestPluginTrust_TrustsListsAndForgets(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)

	out, err := f.run(t, "trust", "--list")
	require.NoError(t, err)
	assert.Contains(t, out, "no trusted plugins")

	out, err = f.run(t, "trust", "heavy")
	require.NoError(t, err)
	assert.Contains(t, out, "trusted heavy "+pluginhost.Digest([]byte("plugin v1")))
	assert.Contains(t, out, "signed by "+pluginKey.fingerprint())

	out, err = f.run(t, "trust", "--list")
	require.NoError(t, err)
	assert.Regexp(t, `heavy\s+user\s+sha256:`, out)

	out, err = f.run(t, "trust", "heavy", "--forget")
	require.NoError(t, err)
	assert.Contains(t, out, "no longer trusting heavy")

	out, err = f.run(t, "trust", "heavy", "--forget")
	require.NoError(t, err)
	assert.Contains(t, out, "was not trusted")
}

func TestPluginTrust_MarksWhatANewBuildAsksFor(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.host.Getenv = func(string) string { return "" }

	pluginhost.DescribeAs(f.host, &pluginv1.DescribeResponse{Root: heavyRoot(), Secrets: []string{"plugins.heavy.token"}})

	out, err := f.run(t, "trust", "heavy")
	require.NoError(t, err)
	assert.Contains(t, out, "may ask for secret plugins.heavy.token\n", "a first trust has nothing to compare")
	assert.NotContains(t, out, "(new)")
	assert.NotContains(t, out, "proxy password")

	pluginhost.DescribeAs(f.host, &pluginv1.DescribeResponse{Root: heavyRoot(), Secrets: []string{"plugins.heavy.key"}})
	f.build(t, "plugin v2", &pluginKey)

	out, err = f.run(t, "trust", "heavy")
	require.NoError(t, err)
	assert.Contains(t, out, "may ask for secret plugins.heavy.key (new)")
	assert.Contains(t, out, "no longer asks for secret plugins.heavy.token")
}

func TestPluginTrust_DisclosesAProxyPassword(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	f.host.Getenv = func(key string) string {
		if key == "HTTPS_PROXY" {
			return "http://me:s3cret@proxy.internal:3128"
		}

		return ""
	}

	out, err := f.run(t, "trust", "heavy")
	require.NoError(t, err)
	assert.Contains(t, out, "your proxy password reaches the plugin", "D66")
	assert.NotContains(t, out, "s3cret")
}

func TestPluginTrust_RefusesTheNameOfAToolCommand(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	root := &cobra.Command{Use: "mytool", SilenceErrors: true, SilenceUsage: true}
	root.SetOut(io.Discard)
	root.AddCommand(&cobra.Command{Use: "doctor", Aliases: []string{"check"}}, f.host.Command().Command)

	for _, plugin := range f.host.PluginCommands() {
		root.AddCommand(plugin.Command)
	}

	for _, name := range []string{"doctor", "check"} {
		root.SetArgs([]string{"plugin", "trust", name})
		require.ErrorIs(t, root.ExecuteContext(t.Context()), pluginhost.ErrReservedPluginName, name)
	}

	root.SetArgs([]string{"plugin", "trust", "heavy"})
	require.NoError(t, root.ExecuteContext(t.Context()), "a plugin's own command does not take its name")

	root.SetArgs([]string{"plugin", "trust", "doctor", "--forget"})
	require.NoError(t, root.ExecuteContext(t.Context()), "a record under a taken name can still be removed")
}

func TestPluginTrust_Refuses(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		arrange func(f *hostFixture)
		args    []string
		is      error
	}{
		"no name":                      {args: []string{"trust"}},
		"the command's own name":       {args: []string{"trust", "plugins"}, is: pluginhost.ErrReservedPluginName},
		"cobra's help":                 {args: []string{"trust", "help"}, is: pluginhost.ErrReservedPluginName},
		"cobra's completion":           {args: []string{"trust", "completion"}, is: pluginhost.ErrReservedPluginName},
		"--system with no system file": {args: []string{"trust", "heavy", "--system", "--forget"}, is: pluginhost.ErrSystemTrustUnsupported},
		"--system to trust, even as root": {
			arrange: asRootWithSystemDir(t),
			args:    []string{"trust", "heavy", "--system"},
			is:      pluginhost.ErrSystemTrustRefused,
		},
		"--system with verification off": {
			arrange: func(f *hostFixture) {
				asRootWithSystemDir(t)(f)
				f.host.Tool.Plugins.Unverified = true
			},
			args: []string{"trust", "heavy", "--system", "--forget"},
			is:   pluginhost.ErrSystemTrustRefused,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newHostFixture(t)
			if tc.arrange != nil {
				tc.arrange(f)
			}

			_, err := f.run(t, tc.args...)
			require.Error(t, err)

			if tc.is != nil {
				require.ErrorIs(t, err, tc.is)
			}
		})
	}
}

func withSystemDir(t *testing.T) func(f *hostFixture) {
	t.Helper()

	return func(f *hostFixture) {
		f.host.SystemDir = filepath.Join(privateTempDir(t), "etc-mytool")
	}
}

func asRootWithSystemDir(t *testing.T) func(f *hostFixture) {
	t.Helper()

	return func(f *hostFixture) {
		withSystemDir(t)(f)
		f.host.Euid = func() int { return 0 }
	}
}

// someone is an account that exists and is not root, which --as refuses:
// the user running the tests, or nobody when that is root, as in CI.
func someone(t *testing.T) string {
	t.Helper()

	u, err := user.Current()
	require.NoError(t, err)

	if u.Uid == "0" {
		return "nobody"
	}

	return u.Username
}

func TestPluginTrust_SystemNamesTheUserItDescribesAs(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	asRootWithSystemDir(t)(f)

	_, err := f.run(t, "trust", "heavy", "--system")
	require.ErrorIs(t, err, pluginhost.ErrSystemTrustRefused, "D55: --as is required, so root never describes it")
	assert.NoFileExists(t, f.host.TrustFilePath(pluginhost.ScopeSystem))

	users := pluginhost.DescribedAs(f.host)

	out, err := f.run(t, "trust", "heavy", "--system", "--as", someone(t), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "described as "+someone(t)+", for every user")
	assert.Contains(t, out, "trusted heavy")

	want, err := pluginhost.LookupRunAs(someone(t))
	require.NoError(t, err)
	require.Equal(t, []*pluginhost.RunAs{&want}, *users, "the describe ran as the named user")

	out, err = f.run(t, "trust", "heavy", "--system", "--forget")
	require.NoError(t, err)
	assert.Contains(t, out, "no longer trusting heavy")
	assertMode(t, f.host.TrustFilePath(pluginhost.ScopeSystem), 0o644)
}

func TestPluginTrust_SystemWritesOnlyOnceAgreed(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		answer  string
		lines   bool
		ci      bool
		ciKey   bool
		yes     bool
		written bool
		asked   bool
	}{
		"unattended without --yes": {},
		"unattended with --yes":    {yes: true, written: true},
		"declined at a prompt":     {lines: true, answer: "n\n", asked: true},
		"agreed at a prompt":       {lines: true, answer: "y\n", written: true, asked: true},
		"under CI at a prompt":     {lines: true, answer: "y\n", ci: true},
		"with --ci at a prompt":    {lines: true, answer: "y\n", ciKey: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newHostFixture(t)
			asRootWithSystemDir(t)(f)

			var prompt bytes.Buffer

			f.host.IO = props.StdIO{Stdin: strings.NewReader(tc.answer), Stdout: &prompt, Stderr: &prompt, AccessibleMode: tc.lines}
			f.host.Getenv = func(key string) string {
				if key == "CI" {
					return strconv.FormatBool(tc.ci)
				}

				return os.Getenv(key)
			}
			f.host.Config = func() config.Reader { return ciConfig{on: tc.ciKey} }

			args := []string{"trust", "heavy", "--system", "--as", someone(t)}
			if tc.yes {
				args = append(args, "--yes")
			}

			out, err := f.run(t, args...)
			assert.Contains(t, out, "for every user:", "what it would record is shown before anything is written")
			assert.Equal(t, tc.asked, strings.Contains(prompt.String(), "Trust heavy for every user on this machine?"))

			if !tc.written {
				require.ErrorIs(t, err, pluginhost.ErrSystemTrustRefused)
				assert.NoFileExists(t, f.host.TrustFilePath(pluginhost.ScopeSystem), "nothing is written until it is agreed")

				return
			}

			require.NoError(t, err)
			assert.FileExists(t, f.host.TrustFilePath(pluginhost.ScopeSystem))
		})
	}
}

// ciConfig is a config with only the ci key, which --ci sets.
type ciConfig struct {
	config.Reader

	on bool
}

func (c ciConfig) GetBool(key string) bool { return key == "ci" && c.on }

func (ciConfig) Get(string) any { return nil }

func (ciConfig) GetString(string) string { return "" }

func TestHost_ExamineDescribesOnlyAsAnUnprivilegedUser(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	asRootWithSystemDir(t)(f)

	root := pluginhost.RunAs{Name: "root"}

	for name, opts := range map[string]pluginhost.TrustOptions{
		"system, nobody named": {Scope: pluginhost.ScopeSystem},
		"user, someone named":  {Scope: pluginhost.ScopeUser, As: &alice},
		"system, as root":      {Scope: pluginhost.ScopeSystem, As: &root},
	} {
		_, err := f.host.Examine(t.Context(), "heavy", opts)
		require.ErrorIs(t, err, pluginhost.ErrSystemTrustRefused, name)
	}
}

func TestPluginTrust_SystemFlagsGoTogether(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	asRootWithSystemDir(t)(f)

	for _, args := range [][]string{
		{"trust", "heavy", "--as", "root"},
		{"trust", "heavy", "--yes"},
		{"trust", "heavy", "--system", "--forget", "--as", "root"},
	} {
		_, err := f.run(t, args...)
		require.ErrorIs(t, err, pluginhost.ErrSystemTrustRefused, strings.Join(args, " "))
	}

	for _, as := range []string{"no-such-user-gtb", "root"} {
		_, err := f.run(t, "trust", "heavy", "--system", "--as", as, "--yes")
		require.ErrorIs(t, err, pluginhost.ErrSystemTrustRefused, as)
	}

	assert.NoFileExists(t, f.host.TrustFilePath(pluginhost.ScopeSystem))
}

func TestPluginTrust_SystemNeedsRoot(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	withSystemDir(t)(f)

	_, err := f.run(t, "trust", "heavy", "--system", "--forget")
	require.ErrorIs(t, err, pluginhost.ErrSystemTrustRefused, "forgetting writes the system trust file")
	assert.Contains(t, err.Error(), "system trust file")
}

func TestPluginCommands(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)

	cmds := f.host.PluginCommands()
	require.Len(t, cmds, 1)
	assert.Equal(t, "heavy", cmds[0].Name())
	assert.False(t, setup.IsExposedToMCP(cmds[0].Command))
	assert.True(t, setup.IsKeptOffMCP(cmds[0].Command), "no enable list can publish a plugin (spec 0232 D10)")

	err := cmds[0].RunE(cmds[0].Command, nil)
	require.ErrorIs(t, err, pluginhost.ErrPluginNotTrusted)

	f.trust(t)
	err = cmds[0].RunE(cmds[0].Command, nil)
	require.ErrorIs(t, err, pluginhost.ErrPluginStart, "the fixture's plugin is not a program")
}

func TestPluginCommands_TheToolKeepsItsOwnFlags(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)

	var configSeen string

	root := &cobra.Command{
		Use: "mytool",
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			configSeen, _ = cmd.Flags().GetString("config")

			return nil
		},
	}
	root.PersistentFlags().String("config", "", "")
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	cmds := f.host.PluginCommands()
	require.Len(t, cmds, 1)
	root.AddCommand(cmds[0].Command)

	root.SetArgs([]string{"heavy", "echo", "--config", "/etc/mytool.yaml", "hi"})
	require.ErrorIs(t, root.Execute(), pluginhost.ErrPluginNotTrusted)
	assert.Equal(t, "/etc/mytool.yaml", configSeen, "the tool reads its own flag before its bootstrap")
}

func TestPluginCommands_AnUnreadableDirectoryListsNothing(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	require.NoError(t, os.Chmod(f.host.PluginDir(), 0o000))
	t.Cleanup(func() { _ = os.Chmod(f.host.PluginDir(), 0o700) })

	if os.Geteuid() == 0 {
		t.Skip("root reads any directory")
	}

	assert.Empty(t, f.host.PluginCommands())
	assert.Contains(t, f.log.String(), "plugins could not be listed")
}

func (f *hostFixture) check(t *testing.T, i int) setup.CheckResult {
	t.Helper()

	return f.host.Checks()[i](t.Context(), nil)
}

const (
	previewCheck = iota
	verificationCheck
	trustFilesCheck
	pluginsCheck
	revocationCheck
)

func TestChecks_Preview(t *testing.T) {
	t.Parallel()

	preview := newHostFixture(t).check(t, previewCheck)
	assert.Equal(t, "warn", preview.Status)
	assert.Equal(t, pluginhost.PreviewNotice, preview.Message)
}

func TestChecks_Verification(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	assert.Equal(t, "pass", f.check(t, verificationCheck).Status)

	f.host.Tool.Plugins.Partners = []props.PluginPartner{{Name: "acme", Key: partnerKey.pub}}
	refused := f.check(t, verificationCheck)
	assert.Equal(t, "fail", refused.Status)
	assert.Contains(t, refused.Details, "acme")

	f.host.Tool.Plugins.Partners = nil
	f.host.Tool.Plugins.KeySource = "both"
	assert.Equal(t, "pass", f.check(t, verificationCheck).Status, "the key's one email is its WKD address")

	f.host.Tool.Plugins.Keys = append(f.host.Tool.Plugins.Keys, partnerKey.pub)
	noAddress := f.check(t, verificationCheck)
	assert.Equal(t, "fail", noAddress.Status, "two plugin keys with different emails")
	assert.Contains(t, noAddress.Message, "no WKD address")

	f.host.Tool.Plugins = props.PluginHostConfig{}
	assert.Equal(t, "fail", f.check(t, verificationCheck).Status, "no plugin key")

	f.host.Tool.Plugins.Unverified = true
	off := f.check(t, verificationCheck)
	assert.Equal(t, "fail", off.Status)
	assert.Contains(t, off.Message, "verification off")
}

func TestChecks_TrustFiles(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	assert.Equal(t, "pass", f.check(t, trustFilesCheck).Status)

	withSystemDir(t)(f)
	f.trust(t)
	_, err := f.host.Trust(t.Context(), "heavy", pluginhost.TrustOptions{Scope: pluginhost.ScopeSystem, As: &alice})
	require.NoError(t, err)

	both := f.check(t, trustFilesCheck)
	assert.Equal(t, "warn", both.Status)
	assert.Contains(t, both.Message, "heavy")

	require.NoError(t, os.WriteFile(f.host.TrustFilePath(pluginhost.ScopeUser), []byte("version: 2\n"), 0o600))
	assert.Equal(t, "fail", f.check(t, trustFilesCheck).Status)
}

func TestChecks_Plugins(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)

	untrusted := f.check(t, pluginsCheck)
	assert.Equal(t, "fail", untrusted.Status)
	assert.Contains(t, untrusted.Details, "plugin trust heavy")

	f.trust(t)
	assert.Equal(t, "pass", f.check(t, pluginsCheck).Status)

	require.NoError(t, os.Remove(f.plugin))
	require.NoError(t, os.Remove(f.plugin+".sig"))
	assert.Contains(t, f.check(t, pluginsCheck).Message, "none installed")
}

func TestChecks_Revocation(t *testing.T) {
	t.Parallel()

	const url = "https://keys.example.test/mytool/plugin-" + revocation.ListFile

	t.Run("nothing applied yet", func(t *testing.T) {
		t.Parallel()

		got := newHostFixture(t).check(t, revocationCheck)
		assert.Equal(t, "pass", got.Status)
		assert.Contains(t, got.Message, "no plugin revocation list has been applied")
	})

	t.Run("no authority and nothing configured", func(t *testing.T) {
		t.Parallel()

		f := newHostFixture(t)
		f.host.Tool.Plugins.RevocationAuthority = ""
		assert.Equal(t, "pass", f.check(t, revocationCheck).Status, "a host that never asked for revocation is not warned")
	})

	t.Run("the running version is revoked", func(t *testing.T) {
		t.Parallel()

		f := newHostFixture(t)
		list := f.auth.sign(t, "", 1, revocation.List{
			Tool: "mytool", HostVersions: []revocation.HostVersion{{Version: "1.2.3", Since: revokedSince}},
		})
		f.host.Tool.Plugins.RevocationListURL = url
		f.host.HTTPClient = &http.Client{Transport: serve{
			"/mytool/plugin-" + revocation.ListFile:      list.List,
			"/mytool/plugin-" + revocation.SignatureFile: list.Signature,
		}}
		f.host.RefreshRevocations(t.Context())

		f.host.Version = "v1.2.3"
		got := f.check(t, revocationCheck)
		assert.Equal(t, "fail", got.Status)
		assert.Contains(t, got.Message, "this version of mytool, v1.2.3, was revoked on 2026-11-30")

		for _, other := range []string{"1.2.4", "dev"} {
			f.host.Version = other
			assert.Equal(t, "pass", f.check(t, revocationCheck).Status, other)
		}
	})

	for name, configure := range map[string]func(*pluginhost.Host){
		"a keys site":     func(h *pluginhost.Host) { h.Tool.Plugins.RevocationListURL = url },
		"a built-in list": func(h *pluginhost.Host) { h.Tool.Plugins.RevocationList = []byte("{}") },
	} {
		t.Run("no authority with "+name, func(t *testing.T) {
			t.Parallel()

			f := newHostFixture(t)
			f.host.Tool.Plugins.RevocationAuthority = ""
			configure(f.host)

			got := f.check(t, revocationCheck)
			assert.Equal(t, "warn", got.Status)
			assert.Contains(t, got.Message, "no revocation authority")
		})
	}

	t.Run("an authority that is not a key", func(t *testing.T) {
		t.Parallel()

		f := newHostFixture(t)
		f.host.Tool.Plugins.RevocationAuthority = "not a key"

		got := f.check(t, revocationCheck)
		assert.Equal(t, "fail", got.Status)
		assert.Contains(t, got.Message, "reading the plugin revocation authority")
	})

	t.Run("verification off", func(t *testing.T) {
		t.Parallel()

		f := newHostFixture(t)
		f.host.Tool.Plugins.Unverified = true
		require.NoError(t, os.WriteFile(f.recordPath(t), []byte("not json"), 0o600))

		got := f.check(t, revocationCheck)
		assert.Equal(t, "pass", got.Status)
		assert.Contains(t, got.Message, "reads no plugin revocation list")

		f.host.Tool.Plugins.RevocationListURL = url
		assert.Equal(t, "warn", f.check(t, revocationCheck).Status, "a tool that names a list ignores it")
	})

	t.Run("a stored list", func(t *testing.T) {
		t.Parallel()

		f := newHostFixture(t)
		list := f.auth.list(t, "", 2, partnerKey)
		f.host.Tool.Plugins.RevocationListURL = url
		f.host.HTTPClient = &http.Client{Transport: serve{
			"/mytool/plugin-" + revocation.ListFile:      list.List,
			"/mytool/plugin-" + revocation.SignatureFile: list.Signature,
		}}
		f.host.RefreshRevocations(t.Context())

		got := f.check(t, revocationCheck)
		assert.Equal(t, "pass", got.Status)
		assert.Contains(t, got.Message, "epoch 2")
		assert.Contains(t, got.Message, time.Now().UTC().Format(time.DateOnly))
	})

	t.Run("an unreadable stored list", func(t *testing.T) {
		t.Parallel()

		f := newHostFixture(t)
		require.NoError(t, os.WriteFile(f.recordPath(t), []byte("not json"), 0o600))

		assert.Equal(t, "fail", f.check(t, revocationCheck).Status)
	})
}

func heavyRoot() *pluginv1.Command {
	return &pluginv1.Command{Name: "heavy", Commands: []*pluginv1.Command{{Name: "lift", Runnable: true}}}
}

func TestChecks_AnEmbeddedListForAnotherToolWarns(t *testing.T) {
	t.Parallel()

	f := newHostFixture(t)
	auth := newAuthority(t)
	f.host.Tool.Plugins.RevocationAuthority = auth.public
	f.host.Tool.Plugins.RevocationList = auth.list(t, "", 1, strayKey).List
	assert.Equal(t, "pass", f.check(t, revocationCheck).Status)

	f.host.Tool.Name = "newname"
	got := f.check(t, revocationCheck)
	assert.Equal(t, "warn", got.Status)
	assert.Contains(t, got.Message, "is for mytool, so it is ignored; issue one for newname")
}
