package generator

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

const flaggedManifest = `properties:
  name: tool
  module_path: test-mod
version:
  gtb: v1.0.0
commands:
  - name: config
    protected: true
  - name: keys
    protected: true
    commands:
      - name: mint
        protected: true
      - name: open
        protected: false
`

func ignoreLines(t *testing.T, fs afero.Fs) []string {
	t.Helper()

	var lines []string

	for _, line := range strings.Split(contentOf(t, fs, "/work/.gtb/ignore"), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}

	return lines
}

// The first write after an upgrade turns each flag into its rule, and until
// then the flag counts as that rule (spec 0234 D7).
func TestProtectedFlag_BecomesARule(t *testing.T) {
	t.Parallel()

	g, fs, _ := newPerimeterTestProject(t, flaggedManifest)
	buf := logger.NewBuffer()
	g.props.Logger = buf

	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte("# mine\npkg/cmd/keys/cmd.go\npkg/cmd/config/** sealed\n"), DefaultFileMode))

	rules := LoadIgnoreRules(fs, "/work")
	assert.Equal(t, StateSealed, rules.State("pkg/cmd/config/main.go"))
	assert.Equal(t, StateIgnored, rules.State("pkg/cmd/keys/main.go"))
	assert.Equal(t, StateIgnored, rules.State("pkg/cmd/keys/mint/main.go"))
	assert.Equal(t, StateManaged, rules.State("pkg/cmd/keys/open/main.go"))

	rule, _, _ := rules.Explain("pkg/cmd/config/main.go")
	assert.Equal(t, "pkg/cmd/config/** sealed", rule, "the rule the author wrote is the one named")

	m, err := g.loadManifest()
	require.NoError(t, err)
	require.NoError(t, g.writeManifest(m))

	assert.Equal(t, []string{"pkg/cmd/keys/cmd.go", "pkg/cmd/config/** sealed", "pkg/cmd/keys/*", "pkg/cmd/keys/mint/*"}, ignoreLines(t, fs))
	assert.True(t, strings.HasPrefix(contentOf(t, fs, "/work/.gtb/ignore"), "# mine\n"))
	assert.NotContains(t, contentOf(t, fs, "/work/.gtb/manifest.yaml"), "protected")
	assert.True(t, buf.Contains("gtb generate command unprotect keys/mint"))
	assert.False(t, buf.Contains("keys/open"))

	after := contentOf(t, fs, "/work/.gtb/ignore")

	require.NoError(t, g.writeManifest(m))
	assert.Equal(t, after, contentOf(t, fs, "/work/.gtb/ignore"), "a second write changes nothing")
}

// The run that used to replace a protected command's files with stubs (#320).
func TestRegenerateProject_ForceKeepsAProtectedCommand(t *testing.T) {
	t.Parallel()

	g, fs, _ := newPerimeterTestProject(t, flaggedManifest)
	g.config.Force = true
	g.config.Overwrite = OverwriteAllow

	files := map[string]string{
		"/work/pkg/cmd/config/cmd.go":       "package config\n\nfunc NewCmdConfig() {}\n",
		"/work/pkg/cmd/config/main_test.go": "package config // mine\n",
		"/work/pkg/cmd/keys/main.go":        "package keys\n\nfunc RunKeys() {}\n",
	}
	for path, content := range files {
		require.NoError(t, afero.WriteFile(fs, path, []byte(content), DefaultFileMode))
	}

	require.NoError(t, g.RegenerateProject(context.Background()))

	for path, content := range files {
		assert.Equal(t, content, contentOf(t, fs, path), path)
	}

	assert.Empty(t, contentOf(t, fs, "/work/pkg/cmd/config/main.go"), "nothing calls it, so none appears (D5)")

	tree := func() map[string]string {
		out := map[string]string{}
		require.NoError(t, afero.Walk(fs, "/work", func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && path != "/work/go.mod" { // left for go mod tidy to settle
				out[path] = contentOf(t, fs, path)
			}

			return err
		}))

		return out
	}

	before := tree()

	regenerateAgain(t, g)
	assert.Equal(t, before, tree(), "a second run changes nothing")
}

func TestSetProtection(t *testing.T) {
	t.Parallel()

	const rule = "pkg/cmd/keys/open/*"

	for name, tt := range map[string]struct {
		ignore    string
		command   string
		protect   bool
		covering  string
		wantRules []string
	}{
		"protect":                       {command: "keys/open", protect: true, covering: rule, wantRules: []string{rule}},
		"protect twice":                 {ignore: rule, command: "keys/open", protect: true, covering: rule, wantRules: []string{rule}},
		"protect over a later negation": {ignore: rule + "\n!pkg/cmd/**", command: "keys/open", protect: true, covering: rule, wantRules: []string{"!pkg/cmd/**", rule}},
		"protect what is sealed": {
			ignore: "pkg/cmd/keys/** sealed", command: "keys/open", protect: true,
			covering: "pkg/cmd/keys/** sealed", wantRules: []string{"pkg/cmd/keys/** sealed"},
		},
		"protect one sealed file": {
			ignore: "pkg/cmd/keys/open/cmd.go sealed", command: "keys/open", protect: true,
			covering: rule, wantRules: []string{"pkg/cmd/keys/open/cmd.go sealed", rule},
		},
		"unprotect": {ignore: rule, command: "keys/open"},
		"unprotect under another rule": {
			ignore: rule + "\npkg/cmd/keys/open/cmd.go", command: "keys/open",
			covering: "pkg/cmd/keys/open/cmd.go", wantRules: []string{"pkg/cmd/keys/open/cmd.go"},
		},
		"unprotect the retired flag": {command: "config", wantRules: []string{"pkg/cmd/keys/*", "pkg/cmd/keys/mint/*"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs, _ := newPerimeterTestProject(t, flaggedManifest)
			require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(tt.ignore+"\n"), DefaultFileMode))

			covering, err := g.SetProtection(context.Background(), tt.command, tt.protect)
			require.NoError(t, err)
			assert.Equal(t, tt.covering, covering)
			assert.Equal(t, tt.wantRules, ignoreLines(t, fs))
			assert.Equal(t, tt.covering != "", LoadIgnoreRules(fs, "/work").IsIgnored(commandFileOf(tt.command)))
		})
	}

	g, _, _ := newPerimeterTestProject(t, flaggedManifest)
	_, err := g.SetProtection(context.Background(), "keys/missing", true)
	require.ErrorContains(t, err, "keys/missing not found")
}

func TestGenerate_ProtectedFlag(t *testing.T) {
	t.Parallel()

	const rule = "pkg/cmd/guarded/*"

	generate := func(g *Generator, protected bool) error {
		run := New(g.props, &Config{Path: g.config.Path, Name: "guarded", Short: "Guard", Force: true, Protected: &protected})

		return run.Generate(context.Background())
	}

	g, fs := newCommandProject(t, "", &Config{Name: "guarded"})
	require.NoError(t, generate(g, true))
	assert.NotEmpty(t, contentOf(t, fs, "/work/pkg/cmd/guarded/cmd.go"))
	assert.Equal(t, []string{rule}, ignoreLines(t, fs))
	assert.NotContains(t, contentOf(t, fs, "/work/.gtb/manifest.yaml"), "protected")

	require.ErrorIs(t, generate(g, true), ErrCommandProtected)

	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(rule+"\npkg/cmd/guarded/cmd.go\n"), DefaultFileMode))
	require.ErrorIs(t, generate(g, false), ErrCommandProtected, "another rule still covers it")
	assert.Equal(t, []string{rule, "pkg/cmd/guarded/cmd.go"}, ignoreLines(t, fs), "a refusal changes nothing")

	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(rule+"\n"), DefaultFileMode))

	protected := false
	preview := New(g.props, &Config{Path: "/work", Name: "guarded", Short: "Guard", Protected: &protected, DryRun: true})
	_, err := preview.GenerateDryRun(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{rule}, ignoreLines(t, fs), "a dry run removes no rule")

	require.NoError(t, generate(g, false))
	assert.Empty(t, ignoreLines(t, fs))
}

func TestRemove_RefusesACoveredCommand(t *testing.T) {
	t.Parallel()

	g, fs, _ := newPerimeterTestProject(t, flaggedManifest)
	g.config.Name, g.config.Parent = "mint", "keys"

	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/keys/mint/cmd.go", []byte("package mint\n"), DefaultFileMode))

	g.lastCommit = allCommitted
	err := g.Remove(context.Background())
	require.ErrorIs(t, err, ErrCommandProtected)
	require.ErrorContains(t, err, "pkg/cmd/keys/mint/*")
	assert.NotEmpty(t, contentOf(t, fs, "/work/pkg/cmd/keys/mint/cmd.go"))
}

// Two real projects' manifests and rules, as they stood before the upgrade. The
// first run is the one that used to stub their protected commands.
func TestRegenerateProject_MigratesRealProjects(t *testing.T) {
	t.Parallel()

	for project, tt := range map[string]struct {
		commands []string
		noMain   string
	}{
		"keryx": {commands: []string{"config"}, noMain: "config"},
		"sigillum": {commands: []string{
			"certificate", "sign", "sign/image", "keys", "keys/mint", "keys/generate", "keys/wkd",
			"keys/minisign", "keys/publish", "keys/generate-image", "keys/rotate",
		}},
	} {
		t.Run(project, func(t *testing.T) {
			t.Parallel()

			fixture := func(name string) string {
				content, err := os.ReadFile("testdata/protected/" + project + "." + name)
				require.NoError(t, err)

				return string(content)
			}

			g, fs, _ := newPerimeterTestProject(t, fixture("manifest.yaml"))
			g.props.Version = version.NewInfo("v9.9.9", "", "")
			g.config.Force = true
			g.config.Overwrite = OverwriteAllow
			require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(fixture("ignore")), DefaultFileMode))

			var want []string

			for _, command := range tt.commands {
				want = append(want, protectionRule(command))
				require.NoError(t, afero.WriteFile(fs, "/work/"+commandFileOf(command), []byte("package mine // "+command+"\n"), DefaultFileMode))
			}

			before := ignoreLines(t, fs)

			for range 2 {
				regenerateAgain(t, g)

				assert.Equal(t, append(slices.Clone(before), want...), ignoreLines(t, fs))
				assert.NotContains(t, contentOf(t, fs, "/work/.gtb/manifest.yaml"), "protected:")

				for _, command := range tt.commands {
					assert.Equal(t, "package mine // "+command+"\n", contentOf(t, fs, "/work/"+commandFileOf(command)))
				}
			}

			if tt.noMain != "" {
				assert.Empty(t, contentOf(t, fs, "/work/pkg/cmd/"+tt.noMain+"/main.go"))
			}
		})
	}
}

// Protecting a parent keeps its files and still lets a new subcommand be wired
// into it.
func TestGenerate_WiresASubcommandIntoAProtectedParent(t *testing.T) {
	t.Parallel()

	g, fs := newCommandProject(t, "", &Config{Name: "keys", Short: "Keys"})
	require.NoError(t, g.Generate(context.Background()))

	_, err := g.SetProtection(context.Background(), "keys", true)
	require.NoError(t, err)

	child := New(g.props, &Config{Path: g.config.Path, Name: "probe", Parent: "keys", Short: "Probe"})
	require.NoError(t, child.Generate(context.Background()))

	assert.Contains(t, contentOf(t, fs, "/work/pkg/cmd/keys/cmd.go"), "NewCmdProbe")
	assert.NotEmpty(t, contentOf(t, fs, "/work/pkg/cmd/keys/probe/cmd.go"))
}
