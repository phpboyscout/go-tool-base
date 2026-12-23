package generator

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// allCommitted is a repository whose last commit holds every file as it stands.
func allCommitted(_ context.Context, _ string, files []string) (map[string]bool, error) {
	committed := make(map[string]bool, len(files))
	for _, file := range files {
		committed[file] = true
	}

	return committed, nil
}

const removalParent = `package %pkg%

import (
	"github.com/acme/demo/pkg/cmd/%path%"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func NewCmd%Pkg%(props *props.Props) *setup.Command {
	cmd := setup.Wrap(props, nil)
	cmd.Register(%child%.NewCmd%Child%(props))

	return cmd
}
`

func removalParentOf(pkg, path, child string) string {
	title := func(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

	return strings.NewReplacer("%pkg%", pkg, "%path%", path, "%Pkg%", title(pkg), "%child%", child, "%Child%", title(child)).Replace(removalParent)
}

const ignoreFile = ".gtb/ignore"

type bufferedLogs interface {
	Contains(substr string) bool
	Entries() []logger.Entry
}

type removalProject struct {
	path string
	logs bufferedLogs
	// props is shared by every generator the test makes.
	props *props.Props
}

// newRemovalProject writes stack > deploy > status > check to a folder on disk,
// with the hashes gtb records, a docs page for each and a hand-written helper.
func newRemovalProject(t *testing.T) *removalProject {
	t.Helper()

	files := map[string]string{
		"go.mod":                          "module github.com/acme/demo\n",
		"pkg/cmd/stack/cmd.go":            removalParentOf("stack", "stack/deploy", "deploy"),
		"pkg/cmd/stack/deploy/cmd.go":     removalParentOf("deploy", "stack/deploy/status", "status"),
		"pkg/cmd/stack/deploy/main.go":    "package deploy\n",
		"pkg/cmd/stack/deploy/helper.go":  "package deploy\n\n// mine\n",
		"pkg/cmd/stack/deploy/assets/a.t": "asset\n",

		"pkg/cmd/stack/deploy/status/cmd.go":        removalParentOf("status", "stack/deploy/status/check", "check"),
		"pkg/cmd/stack/deploy/status/main.go":       "package status\n",
		"pkg/cmd/stack/deploy/status/check/cmd.go":  "package check\n",
		"pkg/cmd/stack/deploy/status/check/main.go": "package check\n",

		"docs/reference/cli/stack/index.md":               "# stack\n",
		"docs/reference/cli/stack/deploy/index.md":        "# deploy\n",
		"docs/reference/cli/stack/deploy/status/index.md": "# status\n",
		"docs/reference/cli/stack/deploy/status/check.md": "# check\n",
	}

	hash := func(file string) map[string]string {
		return map[string]string{"cmd.go": CalculateHash([]byte(files[file]))}
	}

	manifest, err := yaml.Marshal(Manifest{
		Properties: ManifestProperties{Name: "demo", DocsLayout: DocsLayoutDiataxis},
		Commands: []ManifestCommand{{
			Name: "stack", Hashes: hash("pkg/cmd/stack/cmd.go"), Commands: []ManifestCommand{{
				Name: "deploy", Hashes: hash("pkg/cmd/stack/deploy/cmd.go"), Commands: []ManifestCommand{{
					Name: "status", Hashes: hash("pkg/cmd/stack/deploy/status/cmd.go"), Commands: []ManifestCommand{{
						Name: "check", Hashes: hash("pkg/cmd/stack/deploy/status/check/cmd.go"),
					}},
				}},
			}},
		}},
	})
	require.NoError(t, err)

	files[".gtb/manifest.yaml"] = string(manifest)

	logs := logger.NewBuffer()
	p := &removalProject{path: t.TempDir(), logs: logs}
	p.props = &props.Props{FS: afero.NewOsFs(), Logger: logs, Tool: props.Tool{Name: "demo"}}

	for file, content := range files {
		p.write(t, file, content)
	}

	return p
}

func (p *removalProject) write(t *testing.T, file, content string) {
	t.Helper()

	path := filepath.Join(p.path, file)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func (p *removalProject) git(t *testing.T, args ...string) {
	t.Helper()

	settings := []string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}

	cmd := exec.CommandContext(t.Context(), "git", append(settings, args...)...) //nolint:gosec // test-only: arguments fixed by the tests
	cmd.Dir = p.path

	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
}

func (p *removalProject) commit(t *testing.T) {
	t.Helper()

	p.git(t, "init", "-q")
	p.git(t, "add", ".")
	p.git(t, "commit", "-qm", "all")
}

func (p *removalProject) remover(name, parent string, force bool) *Generator {
	g := New(p.props, &Config{Path: p.path, Name: name, Parent: parent, Force: force})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }

	return g
}

// state is every file outside .git.
func (p *removalProject) state(t *testing.T) map[string]string {
	t.Helper()

	files := map[string]string{}

	project := os.DirFS(p.path)

	require.NoError(t, fs.WalkDir(project, ".", func(file string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && d.Name() == ".git":
			return fs.SkipDir
		case d.IsDir():
			return nil
		}

		content, err := fs.ReadFile(project, file)
		files[file] = string(content)

		return err
	}))

	return files
}

// refuses proves a real run and a dry run both fail and change nothing.
func (p *removalProject) refuses(t *testing.T, force bool, want error) {
	t.Helper()

	require.ErrorIs(t, p.refusal(t, force), want)
}

// refusal is the error both runs fail with.
func (p *removalProject) refusal(t *testing.T, force bool) error {
	t.Helper()

	before := p.state(t)

	err := p.remover("deploy", "stack", force).Remove(t.Context())
	require.Error(t, err)
	require.EqualError(t, p.remover("deploy", "stack", force).PreviewRemove(t.Context(), &bytes.Buffer{}), err.Error())
	assert.Equal(t, before, p.state(t), "a refused run changes no file")

	return err
}

func (p *removalProject) removes(t *testing.T, force bool) {
	t.Helper()

	require.NoError(t, p.remover("deploy", "stack", force).Remove(t.Context()))
	assert.NoDirExists(t, filepath.Join(p.path, "pkg/cmd/stack/deploy"))

	state := p.state(t)
	assert.NotContains(t, state["pkg/cmd/stack/cmd.go"], "deploy")
	assert.NotContains(t, state[".gtb/manifest.yaml"], "name: deploy")
}

func TestRemove_CommittedWorkGoesWithoutForce(t *testing.T) {
	t.Parallel()

	p := newRemovalProject(t)
	p.commit(t)
	p.removes(t, false)

	assert.NoDirExists(t, filepath.Join(p.path, "docs/reference/cli/stack/deploy"))
	assert.FileExists(t, filepath.Join(p.path, "docs/reference/cli/stack.md"), "the parent is a leaf again")

	var listed []any

	for _, entry := range p.logs.Entries() {
		if entry.Message == "removing command" {
			listed = append(listed, entry.Keyvals[1])
		}
	}

	assert.Equal(t, []any{"stack/deploy", "stack/deploy/status", "stack/deploy/status/check"}, listed)
}

func TestRemove_RefusesWorkGitCannotGiveBack(t *testing.T) {
	t.Parallel()

	const folder = "pkg/cmd/stack/deploy/"

	tests := []struct {
		name  string
		setup func(t *testing.T, p *removalProject)
		lost  int
	}{
		{"an uncommitted helper", func(t *testing.T, p *removalProject) {
			t.Helper()
			p.commit(t)
			p.write(t, folder+"new.go", "package deploy\n")
		}, 1},
		{"a staged helper", func(t *testing.T, p *removalProject) {
			t.Helper()
			p.commit(t)
			p.write(t, folder+"new.go", "package deploy\n")
			p.git(t, "add", ".")
		}, 1},
		{"an edited main.go in a subcommand", func(t *testing.T, p *removalProject) {
			t.Helper()
			p.commit(t)
			p.write(t, folder+"status/main.go", "package status\n\n// edit\n")
		}, 1},
		{"an edited cmd.go", func(t *testing.T, p *removalProject) {
			t.Helper()
			p.commit(t)
			p.write(t, folder+"status/check/cmd.go", "package check\n\n// edit\n")
		}, 1},
		{"an edit git was told to overlook", func(t *testing.T, p *removalProject) {
			t.Helper()
			p.commit(t)
			p.git(t, "update-index", "--assume-unchanged", folder+"helper.go")
			p.write(t, folder+"helper.go", "package deploy\n\n// edit\n")
		}, 1},
		{"an edited docs page", func(t *testing.T, p *removalProject) {
			t.Helper()
			p.commit(t)
			p.write(t, "docs/reference/cli/stack/deploy/status/check.md", "# check\n\nMine.\n")
		}, 1},
		{"a file git ignores", func(t *testing.T, p *removalProject) {
			t.Helper()
			p.write(t, ".gitignore", "*.env\n")
			p.commit(t)
			p.write(t, folder+"local.env", "A=1\n")
		}, 1},
		// Everything but the three cmd.go files gtb recognises.
		{"no repository", func(*testing.T, *removalProject) {}, 8},
		{"no commit yet", func(t *testing.T, p *removalProject) {
			t.Helper()
			p.git(t, "init", "-q")
			p.git(t, "add", ".")
		}, 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := newRemovalProject(t)
			tt.setup(t, p)

			err := p.refusal(t, false)
			require.ErrorIs(t, err, ErrWorkNotCommitted)
			require.ErrorContains(t, err, fmt.Sprintf(" %d of its files", tt.lost))

			p.removes(t, true)
		})
	}
}

func TestRemove_AsksGitAboutAProjectBelowTheRepositoryRoot(t *testing.T) {
	t.Parallel()

	p := newRemovalProject(t)
	repo := t.TempDir()
	require.NoError(t, os.CopyFS(filepath.Join(repo, "tools/demo"), os.DirFS(p.path)))

	p.path = repo
	p.commit(t)
	p.path = filepath.Join(repo, "tools/demo")

	p.removes(t, false)
}

func TestRemove_StopsAtARuleAnywhereInTheTree(t *testing.T) {
	t.Parallel()

	for _, folder := range []string{"stack/deploy", "stack/deploy/status", "stack/deploy/status/check"} {
		t.Run(folder, func(t *testing.T) {
			t.Parallel()

			rule := "pkg/cmd/" + folder + "/main.go"

			t.Run("plain", func(t *testing.T) {
				t.Parallel()

				p := newRemovalProject(t)
				p.write(t, ignoreFile, rule+"\n")
				p.commit(t)

				p.refuses(t, false, ErrCommandProtected)
				p.removes(t, true)
			})

			t.Run("sealed", func(t *testing.T) {
				t.Parallel()

				p := newRemovalProject(t)
				p.write(t, ignoreFile, rule+" sealed\n")
				p.commit(t)

				p.refuses(t, false, ErrCommandProtected)
				p.refuses(t, true, ErrCommandProtected)
			})
		})
	}
}

func TestRemove_CountsBothKindsOfFileForceWouldTake(t *testing.T) {
	t.Parallel()

	p := newRemovalProject(t)
	p.write(t, ignoreFile, "pkg/cmd/stack/deploy/helper.go\n")
	p.commit(t)
	p.write(t, "pkg/cmd/stack/deploy/new.go", "package deploy\n")

	err := p.refusal(t, false)
	require.ErrorIs(t, err, ErrCommandProtected)
	require.ErrorContains(t, err, "pkg/cmd/stack/deploy/helper.go")
	assert.Contains(t, strings.Join(errors.GetAllHints(err), " "), "includes 1 not in the last commit")
	assert.True(t, p.logs.Contains("covered by .gtb/ignore"))
	assert.True(t, p.logs.Contains("not in the last commit as it stands"))
}

func TestRemove_SealedParent(t *testing.T) {
	t.Parallel()

	p := newRemovalProject(t)
	p.write(t, ignoreFile, "pkg/cmd/stack/cmd.go sealed\n")
	p.commit(t)

	p.refuses(t, false, ErrRegistrationNotRemovable)
	p.refuses(t, true, ErrRegistrationNotRemovable)

	const byHand = "package stack\n\nfunc NewCmdStack() {}\n"

	p.write(t, "pkg/cmd/stack/cmd.go", byHand)
	p.removes(t, false)
	assert.Equal(t, byHand, p.state(t)["pkg/cmd/stack/cmd.go"])
}

func TestRemove_KeepsDocsThatAreNotTheCommands(t *testing.T) {
	t.Parallel()

	const docs = "docs/reference/cli/stack/deploy/"

	p := newRemovalProject(t)
	p.write(t, ignoreFile, docs+"status/index.md\n")
	p.write(t, docs+"diagram.png", "png")
	p.write(t, docs+"extra.md", "# extra\n")
	p.commit(t)

	var out bytes.Buffer

	require.NoError(t, p.remover("deploy", "stack", false).PreviewRemove(t.Context(), &out))
	assert.Contains(t, out.String(), docs+"status/index.md (covered by .gtb/ignore)")
	assert.Contains(t, out.String(), docs+"diagram.png (not a command's page)")

	p.removes(t, false)

	state := p.state(t)
	assert.Contains(t, state, docs+"diagram.png")
	assert.Contains(t, state, docs+"extra.md")
	assert.Contains(t, state, docs+"status/index.md")
	assert.NotContains(t, state, docs+"index.md")
	assert.NotContains(t, state, docs+"status/check.md")
}

func TestRemove_TakesTheCommandsOwnRulesWithIt(t *testing.T) {
	t.Parallel()

	p := newRemovalProject(t)
	p.write(t, ignoreFile, "# mine\npkg/cmd/stack/deploy/status/*\npkg/cmd/stack/*\n")
	p.commit(t)
	p.removes(t, true)

	assert.Equal(t, "# mine\npkg/cmd/stack/*\n", p.state(t)[ignoreFile])
}

func TestRemove_PreviewListsTheWholeTree(t *testing.T) {
	t.Parallel()

	p := newRemovalProject(t)
	p.commit(t)
	before := p.state(t)

	var out bytes.Buffer

	require.NoError(t, p.remover("deploy", "stack", false).PreviewRemove(t.Context(), &out))
	assert.Equal(t, before, p.state(t))

	for file := range before {
		if strings.HasPrefix(file, "pkg/cmd/stack/deploy/") || strings.HasPrefix(file, "docs/reference/cli/stack/deploy/") {
			assert.Contains(t, out.String(), "  "+file+"\n")
		}
	}

	assert.Contains(t, out.String(), "  stack/deploy/status/check\n")
}
