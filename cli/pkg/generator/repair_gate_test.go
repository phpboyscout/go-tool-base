package generator

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	gochat "gitlab.com/phpboyscout/go/chat"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	chatmocks "gitlab.com/phpboyscout/go-tool-base/mocks/pkg/chat"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

const (
	repairProject = "/work"
	repairRules   = "plain.go\nsealed.go sealed\n"
)

// repairFixture is a project with a file gtb has a hash for (recorded.go), one
// it has none for (mine.go), and a recorded file under a rule of each kind.
func repairFixture(t *testing.T, cfg *Config) *Generator {
	t.Helper()

	cfg.Path = repairProject
	g, fs := newPureGenerator(t, cfg)

	for name, content := range map[string]string{
		"recorded.go": "before\n",
		"mine.go":     "before\n",
		"plain.go":    "before\n",
		"sealed.go":   "before\n",
		".gtb/ignore": repairRules,
		".git/config": "before\n",
	} {
		require.NoError(t, afero.WriteFile(fs, filepath.Join(repairProject, name), []byte(content), DefaultFileMode))
	}

	require.NoError(t, g.marshalManifestFile(ManifestPathFor(repairProject), &Manifest{
		Properties: ManifestProperties{Name: "tool"},
		Hashes: map[string]string{
			"recorded.go": calculateHash([]byte("before\n")),
			"plain.go":    calculateHash([]byte("before\n")),
			"sealed.go":   calculateHash([]byte("before\n")),
		},
	}))

	return g
}

func (g *Generator) answering(answers string) *Generator {
	g.props.IO = props.StdIO{Stdin: strings.NewReader(answers), Stdout: io.Discard, Stderr: io.Discard, AccessibleMode: true}

	return g
}

func repairedContent(t *testing.T, g *Generator, name string) string {
	t.Helper()

	return contentOf(t, g.writable(), filepath.Join(repairProject, name))
}

func TestRepairGate_WithNobodyToAsk(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		cfg   Config
		file  string
		wrote bool
	}{
		"a new file":                       {file: "pkg/new.go", wrote: true},
		"a recorded file":                  {file: "recorded.go"},
		"a recorded file, force":           {cfg: Config{Force: true}, file: "recorded.go", wrote: true},
		"a recorded file, allow":           {cfg: Config{Overwrite: OverwriteAllow}, file: "recorded.go", wrote: true},
		"a recorded file, deny":            {cfg: Config{Overwrite: OverwriteDeny}, file: "recorded.go"},
		"the author's file":                {file: "mine.go"},
		"the author's file, force":         {cfg: Config{Force: true}, file: "mine.go"},
		"the author's file, allow":         {cfg: Config{Overwrite: OverwriteAllow}, file: "mine.go"},
		"a plain rule, force":              {cfg: Config{Force: true}, file: "plain.go"},
		"a sealed rule, force":             {cfg: Config{Force: true}, file: "sealed.go"},
		"the rules themselves, force":      {cfg: Config{Force: true}, file: ".gtb/ignore"},
		"a new file in the gtb folder":     {file: ".gtb/new.yaml"},
		"the same folder in capitals":      {file: ".GTB/new.yaml"},
		"git's own settings, force":        {cfg: Config{Force: true}, file: ".git/config"},
		"git's settings in a nested clone": {file: "vendor/x/.git/config"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cfg := tt.cfg
			cfg.NonInteractive = true
			g := repairFixture(t, &cfg)

			err := g.newRepairGate().Repair(tt.file, []byte("after\n"))
			if tt.wrote {
				require.NoError(t, err)
				assert.Equal(t, "after\n", repairedContent(t, g, tt.file))

				return
			}

			require.ErrorIs(t, err, ErrRepairRefused)

			assert.NotEqual(t, "after\n", repairedContent(t, g, tt.file))
		})
	}
}

func TestRepairGate_RewritesWhatThisRunWrote(t *testing.T) {
	t.Parallel()

	g := repairFixture(t, &Config{NonInteractive: true})
	require.NoError(t, g.files().write(filepath.Join(repairProject, "cmd.go"), []byte("one\n"), DefaultFileMode))

	gate := g.newRepairGate()
	require.NoError(t, gate.Repair("cmd.go", []byte("two\n")))
	require.NoError(t, gate.Repair("cmd.go", []byte("three\n")))
	assert.Equal(t, "three\n", repairedContent(t, g, "cmd.go"))
}

// Accessible prompts read the test's stdin, so these can't run where CI=true
// turns every prompt off.
func TestRepairGate_AsksAboutAnyOtherFile(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv(NonInteractiveEnv, "")

	t.Run("yes", func(t *testing.T) {
		g := repairFixture(t, &Config{}).answering("1\n")
		require.NoError(t, g.newRepairGate().Repair("mine.go", []byte("after\n")))
		assert.Equal(t, "after\n", repairedContent(t, g, "mine.go"))
	})

	t.Run("no, and it does not ask twice", func(t *testing.T) {
		g := repairFixture(t, &Config{}).answering("2\n1\n")
		gate := g.newRepairGate()

		require.ErrorIs(t, gate.Repair("mine.go", []byte("after\n")), ErrRepairRefused)
		require.ErrorIs(t, gate.Repair("mine.go", []byte("again\n")), ErrRepairRefused)
		assert.Equal(t, "before\n", repairedContent(t, g, "mine.go"))
	})

	t.Run("non-interactive keeps it unasked", func(t *testing.T) {
		g := repairFixture(t, &Config{NonInteractive: true}).answering("1\n")
		require.ErrorIs(t, g.newRepairGate().Repair("mine.go", []byte("after\n")), ErrRepairRefused)
	})

	t.Run("deny keeps it unasked", func(t *testing.T) {
		g := repairFixture(t, &Config{Overwrite: OverwriteDeny}).answering("1\n")
		require.ErrorIs(t, g.newRepairGate().Repair("mine.go", []byte("after\n")), ErrRepairRefused)
	})
}

func TestRepairGate_KeepsAFilesMode(t *testing.T) {
	t.Parallel()

	g := repairFixture(t, &Config{NonInteractive: true, Force: true})
	require.NoError(t, g.writable().Chmod(filepath.Join(repairProject, "recorded.go"), 0o755))
	require.NoError(t, g.newRepairGate().Repair("recorded.go", []byte("after\n")))

	info, err := g.writable().Stat(filepath.Join(repairProject, "recorded.go"))
	require.NoError(t, err)
	assert.Equal(t, "-rwxr-xr-x", info.Mode().String())
}

func TestRepairGate_ModuleCommand(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		rules, dir string
		refused    bool
	}{
		"no rule":                          {dir: "."},
		"a plain rule":                     {rules: "go.mod\n", dir: "."},
		"go.mod sealed":                    {rules: "go.mod sealed\n", dir: ".", refused: true},
		"go.sum sealed":                    {rules: "go.sum sealed\n", dir: ".", refused: true},
		"from a folder below it":           {rules: "go.mod sealed\n", dir: "pkg/cmd", refused: true},
		"only another module is sealed":    {rules: "tools/go.mod sealed\n", dir: "pkg/cmd"},
		"that module's own file is sealed": {rules: "tools/go.mod sealed\n", dir: "tools/gen", refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs := newPureGenerator(t, &Config{Path: repairProject})
			for file, content := range map[string]string{".gtb/ignore": tt.rules, "go.mod": "module a\n", "tools/go.mod": "module b\n"} {
				require.NoError(t, afero.WriteFile(fs, filepath.Join(repairProject, file), []byte(content), DefaultFileMode))
			}

			err := g.newRepairGate().ModuleCommand(tt.dir)
			if tt.refused {
				require.ErrorIs(t, err, ErrRepairRefused)

				return
			}

			require.NoError(t, err)
		})
	}
}

// The model's tools reach the project only through the gate, and a file the run
// wrote is recorded as the repair left it.
func TestVerifyAndFixProject_GoesThroughTheGate(t *testing.T) {
	t.Parallel()

	g := repairFixture(t, &Config{NonInteractive: true})
	require.NoError(t, g.files().write(filepath.Join(repairProject, "cmd.go"), []byte("one\n"), DefaultFileMode))

	var tools []gochat.Tool

	client := chatmocks.NewMockChatClient(t)
	client.EXPECT().SetTools(mock.Anything).RunAndReturn(func(set []gochat.Tool) error {
		tools = set

		return nil
	})
	client.EXPECT().Chat(mock.Anything, mock.Anything).RunAndReturn(func(ctx context.Context, _ string, _ ...gochat.Media) (string, error) {
		i := slices.IndexFunc(tools, func(tool gochat.Tool) bool { return tool.Name == "write_file" })
		require.NotEqual(t, -1, i)

		_, err := tools[i].Handler(ctx, []byte(`{"path":"/work/mine.go","content":"after\n"}`))
		require.ErrorIs(t, err, ErrRepairRefused)

		_, err = tools[i].Handler(ctx, []byte(`{"path":"/work/cmd.go","content":"two\n"}`))
		require.NoError(t, err)

		return "SUCCESS", nil
	})

	data := &templates.CommandData{Hashes: map[string]string{"cmd.go": "rendered", "mine.go": "kept"}}
	require.NoError(t, g.verifyAndFixProject(t.Context(), repairProject, data, client))

	assert.Equal(t, "before\n", repairedContent(t, g, "mine.go"))
	assert.Equal(t, map[string]string{"cmd.go": calculateHash([]byte("two\n")), "mine.go": "kept"}, data.Hashes)
}
