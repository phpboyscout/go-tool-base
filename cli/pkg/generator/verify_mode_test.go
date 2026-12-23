package generator

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const handWritten = "package mine\n\nimport \"fmt\"\nimport \"os\"\n"

// fakeTools records each command, and rewrites the hand-written file when
// golangci-lint is allowed to fix.
type fakeTools struct{ calls []string }

func (f *fakeTools) run(_ context.Context, dir, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, strings.Join(append([]string{name}, args...), " "))

	if name != "golangci-lint" || !slices.Contains(args, "--fix") {
		return nil, nil
	}

	mine := filepath.Join(dir, "internal", "mine", "mine.go")
	if _, err := os.Stat(mine); os.IsNotExist(err) {
		return nil, nil
	}

	return nil, os.WriteFile(mine, []byte(handWritten+"// fixed\n"), 0o600)
}

func verifyModeProject(t *testing.T, path, ignore string) (*fakeTools, func() *Generator) {
	t.Helper()

	tools := &fakeTools{}
	newGenerator := func() *Generator {
		g := newSkeletonGeneratorForTest(t, afero.NewOsFs())
		g.config.Path = path
		g.runCommand = tools.run

		return g
	}

	require.NoError(t, newGenerator().GenerateSkeleton(t.Context(), SkeletonConfig{
		Name: "verify-tool", Repo: "test/verify-tool", Host: "github.com", Description: "d", Path: path,
	}))

	if ignore != "" {
		require.NoError(t, os.WriteFile(filepath.Join(path, ".gtb", "ignore"), []byte(ignore), 0o600))
	}

	return tools, newGenerator
}

func writeHandWritten(t *testing.T, path string) string {
	t.Helper()

	mine := filepath.Join(path, "internal", "mine", "mine.go")
	require.NoError(t, os.MkdirAll(filepath.Dir(mine), 0o750))
	require.NoError(t, os.WriteFile(mine, []byte(handWritten), 0o600))

	return mine
}

func assertHandWritten(t *testing.T, mine, verb string) {
	t.Helper()

	got, err := os.ReadFile(mine)
	require.NoError(t, err)
	assert.Equal(t, handWritten, string(got), "%s rewrote a hand-written file", verb)
}

// Not parallel: SkipLintEnv may be set by the caller's shell.
func TestEditingAProject_NeverRunsTheLinterFixer(t *testing.T) {
	t.Setenv(SkipLintEnv, "")

	path := t.TempDir()
	tools, newGenerator := verifyModeProject(t, path, "")
	assert.Contains(t, tools.calls, "golangci-lint run --fix", "gtb wrote every file of a new project")

	mine := writeHandWritten(t, path)

	overlay := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(overlay, "HOUSE.md"), []byte("house\n"), 0o600))

	const module = "example.com/other/tool"

	for _, verb := range []struct {
		name string
		run  func(*Generator) error
	}{
		{"disable", func(g *Generator) error {
			_, err := g.ApplyFeatures(t.Context(), map[string]bool{"docs": false})

			return err
		}},
		{"set", func(g *Generator) error {
			return g.SetSetting(t.Context(), "description", []string{"another"})
		}},
		{"enable signing", func(g *Generator) error {
			return g.EnableSigning(t.Context(), ManifestSigning{Enabled: true, Backend: "local", KeyID: "k", PublicKey: "p.asc"})
		}},
		{"disable signing", func(g *Generator) error { return g.DisableSigning(t.Context()) }},
		{"attach command", func(g *Generator) error {
			return g.AttachExternalCommand(t.Context(), ExternalCommandSpec{
				Module: module, ImportPath: module + "/cmd", Version: "v1.2.3", Alias: "other",
				Attach: []ManifestExternalAttach{{Constructor: "NewCmd", Args: []string{"props"}}},
			})
		}},
		{"detach command", func(g *Generator) error { return g.DetachExternalCommand(t.Context(), module) }},
		{"attach adapter", func(g *Generator) error { return g.AttachExternalAdapter(t.Context()) }},
		{"template add", func(g *Generator) error {
			return g.AddTemplateSource(t.Context(), TemplateSource{Name: "house", Type: TemplateSourceLocal, Location: overlay})
		}},
		{"template remove", func(g *Generator) error { return g.RemoveTemplateSource(t.Context(), "house") }},
		{"regenerate project", func(g *Generator) error { return g.RegenerateProject(t.Context()) }},
	} {
		tools.calls = nil

		require.NoError(t, verb.run(newGenerator()), verb.name)
		assert.Contains(t, tools.calls, "golangci-lint run", "%s still verifies", verb.name)
		assertHandWritten(t, mine, verb.name)
	}
}

// A folder with a file of the author's in it is not a new one.
func TestGenerateSkeleton_IntoAFolderInUseOnlyVerifies(t *testing.T) {
	t.Setenv(SkipLintEnv, "")

	path := t.TempDir()
	mine := writeHandWritten(t, path)

	tools, _ := verifyModeProject(t, path, "")

	assert.Contains(t, tools.calls, "golangci-lint run")
	assertHandWritten(t, mine, "generate project")
}

func TestGenerateSkeleton_AFreshRepositoryIsANewFolder(t *testing.T) {
	t.Setenv(SkipLintEnv, "")

	path := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(path, ".git"), 0o750))

	tools, _ := verifyModeProject(t, path, "")

	assert.Contains(t, tools.calls, "golangci-lint run --fix")
}

func TestModuleCommands_FollowTheRulesOnTheModuleFiles(t *testing.T) {
	t.Setenv(SkipLintEnv, "")

	const module = "example.com/other/tool"

	for ignore, runs := range map[string]bool{
		"go.mod\n":        true,
		"go.mod sealed\n": false,
		"go.sum sealed\n": false,
	} {
		t.Run(strings.TrimSpace(ignore), func(t *testing.T) {
			tools, newGenerator := verifyModeProject(t, t.TempDir(), ignore)
			tools.calls = nil

			require.NoError(t, newGenerator().AttachExternalCommand(t.Context(), ExternalCommandSpec{
				Module: module, ImportPath: module + "/cmd", Version: "v1.2.3", Alias: "other",
				Attach: []ManifestExternalAttach{{Constructor: "NewCmd", Args: []string{"props"}}},
			}))

			want := []string{"golangci-lint run"}
			if runs {
				want = []string{"go get " + module + "@v1.2.3", "go mod tidy", "golangci-lint run"}
			}

			assert.Equal(t, want, tools.calls)

			var previewed []string
			for _, check := range newGenerator().dryRunChecks(lintVerify).commands {
				previewed = append(previewed, strings.Join(check, " "))
			}

			assert.Equal(t, runs, slices.Contains(previewed, "go mod tidy"), "a preview runs what the run would")
		})
	}
}

// generate command runs neither tool, so its preview must not either: it would
// list hand-written files the linter fixed in the temporary copy.
func TestGenerateDryRun_RunsNoTools(t *testing.T) {
	tools, newGenerator := verifyModeProject(t, t.TempDir(), "")
	tools.calls = nil

	g := newGenerator()
	g.config.Name = "greet"
	g.config.Short = "Greet"

	result, err := g.GenerateDryRun(t.Context())
	require.NoError(t, err)
	assert.NotEmpty(t, result.Created)
	assert.Empty(t, tools.calls)
}

func TestRegenerateProjectDryRun_OnlyVerifies(t *testing.T) {
	tools, newGenerator := verifyModeProject(t, t.TempDir(), "")
	tools.calls = nil

	_, err := newGenerator().RegenerateProjectDryRun(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"go mod tidy", "golangci-lint run"}, tools.calls)
}
