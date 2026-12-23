package generator

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	stopRegistration = regexp.MustCompile(`(?m)^\tcmd\.Register\(stop\.NewCmdStop\((\w+)\)\)\n`)
	stopImport       = regexp.MustCompile(`(?m)^\tstop ("[^"]+/pkg/cmd/start/stop")$`)
)

// registrationForms are the ways start may register stop, given its props
// parameter. A form named "... through a dot import" is the form with stop
// dot-imported.
var registrationForms = map[string]string{
	"a direct registration":                        "\tcmd.Register(stop.NewCmdStop(%[1]s))\n",
	"a short variable":                             "\tk := stop.NewCmdStop(%[1]s)\n\tcmd.Register(k)\n",
	"a var declaration":                            "\tvar k = stop.NewCmdStop(%[1]s)\n\tcmd.Register(k)\n",
	"a variable registered in a block":             "\tk := stop.NewCmdStop(%[1]s)\n\tif %[1]s != nil {\n\t\tcmd.Register(k)\n\t}\n",
	"a var registered in a block":                  "\tvar k = stop.NewCmdStop(%[1]s)\n\tif %[1]s != nil {\n\t\tcmd.Register(k)\n\t}\n",
	"a variable rebound":                           "\tk := stop.NewCmdStop(%[1]s)\n\tk = setup.ExcludeFromMCP(k)\n\tcmd.Register(k)\n",
	"a var rebound":                                "\tvar k = stop.NewCmdStop(%[1]s)\n\tk = setup.ExcludeFromMCP(k)\n\tcmd.Register(k)\n",
	"a pair beside another command":                "\tk, l := stop.NewCmdStop(%[1]s), setup.Wrap(\"x\", &cobra.Command{Use: \"x\"})\n\tcmd.Register(k)\n\tcmd.Register(l)\n",
	"a var group beside another command":           "\tvar (\n\t\tk = stop.NewCmdStop(%[1]s)\n\t\tl = setup.Wrap(\"x\", &cobra.Command{Use: \"x\"})\n\t)\n\tcmd.Register(k)\n\tcmd.Register(l)\n",
	"a deferred registration":                      "\tdefer cmd.Register(stop.NewCmdStop(%[1]s))\n",
	"a function literal":                           "\tfunc() { cmd.Register(stop.NewCmdStop(%[1]s)) }()\n",
	"a variable beside a field of its name":        "\tk := stop.NewCmdStop(%[1]s)\n\tcmd.Register(k)\n\t_ = struct{ k int }{}.k\n",
	"a variable registered beside another command": "\tk := stop.NewCmdStop(%[1]s)\n\tcmd.Register(k, setup.Wrap(\"x\", &cobra.Command{Use: \"x\"}))\n",
	"a direct registration beside another command": "\tcmd.Register(stop.NewCmdStop(%[1]s), setup.Wrap(\"x\", &cobra.Command{Use: \"x\"}))\n",
	"a local named like the package":               "\tcmd.Register(stop.NewCmdStop(%[1]s))\n\tstop := 1\n\t_ = stop\n",
	"an if block":                                  "\tif %[1]s != nil {\n\t\tcmd.Register(stop.NewCmdStop(%[1]s))\n\t}\n",
}

// registeredStop generates start and start/stop, and rewrites start's
// registration of stop into form.
func registeredStop(t *testing.T, form string) (*Generator, string, string) {
	t.Helper()
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	path := "/work"
	p := setupTestProject(t, path)
	generateCmd(t, p, path, "start", "root")
	generateCmd(t, p, path, "stop", "start")

	startPath := filepath.Join(path, "pkg", "cmd", "start", "cmd.go")
	content, err := afero.ReadFile(p.FS, startPath)
	require.NoError(t, err)

	match := stopRegistration.FindStringSubmatch(string(content))
	require.NotNil(t, match, string(content))

	form, dotImport := strings.CutSuffix(form, " through a dot import")

	body, ok := registrationForms[form]
	require.True(t, ok, form)

	edited := stopRegistration.ReplaceAllString(string(content), fmt.Sprintf(body, match[1]))
	if dotImport {
		edited = stopImport.ReplaceAllString(strings.ReplaceAll(edited, "stop.NewCmdStop(", "NewCmdStop("), "\t. $1")
	}

	require.NotEqual(t, string(content), edited)
	require.NoError(t, afero.WriteFile(p.FS, startPath, []byte(edited), 0o644))

	g := New(p, &Config{Path: path, Name: "test-project"})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return []byte("done"), nil }

	return g, startPath, edited
}

// regenerate project looked for a registration only where it writes one, so a
// form regenerate manifest follows gained a second, unconditional registration,
// and a dot import emptied the parent's file.
func TestRegenerateProject_KeepsARegistrationTheScanFollows(t *testing.T) {
	for _, form := range []string{"a var declaration", "an if block", "a direct registration through a dot import"} {
		t.Run(form, func(t *testing.T) {
			g, startPath, edited := registeredStop(t, form)

			require.NoError(t, g.RegenerateManifest(context.Background()))
			require.NoError(t, g.RegenerateProject(context.Background()))

			after, err := afero.ReadFile(g.props.FS, startPath)
			require.NoError(t, err)
			assert.Equal(t, edited, string(after))
		})
	}
}

// A registration the scan does not follow, through a variable bound to the
// constructor, is still a registration: the writer adds no second one.
func TestRegisterSubcommand_KeepsARegistrationThroughAReboundVariable(t *testing.T) {
	for _, form := range []string{"a variable rebound", "a var rebound"} {
		t.Run(form, func(t *testing.T) {
			g, startPath, edited := registeredStop(t, form)

			writer := New(g.props, &Config{Path: g.config.Path, Name: "stop", Parent: "start"})
			_, err := writer.registerSubcommand()
			require.NoError(t, err)

			after, err := afero.ReadFile(g.props.FS, startPath)
			require.NoError(t, err)
			assert.Equal(t, edited, string(after))
		})
	}
}

// remove took out only the registrations it writes, then deleted the command,
// so a registration in another form was left naming a package that was gone.
func TestRemove_RefusesARegistrationItCannotTakeOut(t *testing.T) {
	for _, form := range []string{"an if block", "a direct registration through a dot import", "a variable registered in a block", "a var registered in a block", "a variable rebound", "a var rebound", "a pair beside another command", "a var group beside another command", "a deferred registration", "a function literal", "a deferred registration through a dot import", "a variable registered beside another command", "a direct registration beside another command"} {
		t.Run(form, func(t *testing.T) {
			g, startPath, edited := registeredStop(t, form)

			remover := New(g.props, &Config{Path: g.config.Path, Name: "stop", Parent: "start"})
			remover.lastCommit = allCommitted
			require.ErrorIs(t, remover.Remove(context.Background()), ErrRegistrationNotRemovable)

			after, err := afero.ReadFile(g.props.FS, startPath)
			require.NoError(t, err)
			assert.Equal(t, edited, string(after))

			exists, err := afero.Exists(g.props.FS, filepath.Join(g.config.Path, "pkg", "cmd", "start", "stop", "cmd.go"))
			require.NoError(t, err)
			assert.True(t, exists)
		})
	}
}

// remove read only the parent's cmd.go, so a file elsewhere that still imported
// the command was left naming a package that was gone.
func TestRemove_RefusesWhileAnotherFileImportsTheCommand(t *testing.T) {
	for name, importer := range map[string]struct{ file, suffix string }{
		"a helper in the parent's package": {"pkg/cmd/start/wiring.go", ""},
		"a package below the command":      {"internal/wiring/wiring.go", "/sub"},
	} {
		t.Run(name, func(t *testing.T) {
			g, startPath, edited := registeredStop(t, "a short variable")

			stopPath := stopImport.FindStringSubmatch(edited)[1]
			helper := "package wiring\n\nimport stop " + strings.TrimSuffix(stopPath, `"`) + importer.suffix + `"` + "\n\nvar _ = stop.NewCmdStop\n"
			require.NoError(t, afero.WriteFile(g.writable(), filepath.Join(g.config.Path, importer.file), []byte(helper), 0o644))

			remover := New(g.props, &Config{Path: g.config.Path, Name: "stop", Parent: "start"})
			remover.lastCommit = allCommitted
			err := remover.Remove(context.Background())
			require.ErrorIs(t, err, ErrRegistrationNotRemovable)
			assert.Contains(t, err.Error(), importer.file)

			after, err := afero.ReadFile(g.props.FS, startPath)
			require.NoError(t, err)
			assert.Equal(t, edited, string(after), "nothing changed")

			exists, err := afero.Exists(g.props.FS, filepath.Join(g.config.Path, "pkg", "cmd", "start", "stop", "cmd.go"))
			require.NoError(t, err)
			assert.True(t, exists)
		})
	}
}

// The parent is checked as any other importer is, apart from the one import
// remove takes out, so a package below the command it imports is refused too.
func TestRemove_RefusesAParentThatImportsAPackageBelowTheCommand(t *testing.T) {
	g, startPath, edited := registeredStop(t, "a short variable")

	stopPath := strings.Trim(stopImport.FindStringSubmatch(edited)[1], `"`)
	sub := "package sub\n\nimport (\n\tstop \"" + stopPath + "\"\n\tsetup \"gitlab.com/phpboyscout/go-tool-base/pkg/setup\"\n\tprops \"gitlab.com/phpboyscout/go-tool-base/pkg/props\"\n)\n\n" +
		"func Attach(cmd *setup.Command, p *props.Props) { cmd.Register(stop.NewCmdStop(p)) }\n"
	require.NoError(t, afero.WriteFile(g.writable(), filepath.Join(g.config.Path, "pkg", "cmd", "start", "stop", "sub", "sub.go"), []byte(sub), 0o644))

	through := stopImport.ReplaceAllString(edited, "\tsub \""+stopPath+"/sub\"")
	through = strings.Replace(through, "\tk := stop.NewCmdStop(props)\n\tcmd.Register(k)\n", "\tsub.Attach(cmd, props)\n", 1)
	require.Contains(t, through, "sub.Attach")
	require.NoError(t, afero.WriteFile(g.writable(), startPath, []byte(through), 0o644))

	remover := New(g.props, &Config{Path: g.config.Path, Name: "stop", Parent: "start"})
	remover.lastCommit = allCommitted
	err := remover.Remove(context.Background())
	require.ErrorIs(t, err, ErrRegistrationNotRemovable)
	assert.Contains(t, err.Error(), "pkg/cmd/start/cmd.go imports "+stopPath+"/sub")

	after, err := afero.ReadFile(g.props.FS, startPath)
	require.NoError(t, err)
	assert.Equal(t, through, string(after), "nothing changed")
}

// The command's own files import its children, and go with it.
func TestRemove_TakesOutACommandWithAChild(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	path := "/work"
	p := setupTestProject(t, path)
	generateCmd(t, p, path, "start", "root")
	generateCmd(t, p, path, "stop", "start")
	generateCmd(t, p, path, "halt", "start/stop")

	remover := New(p, &Config{Path: path, Name: "stop", Parent: "start"})
	remover.lastCommit = allCommitted
	remover.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return []byte("done"), nil }
	require.NoError(t, remover.Remove(context.Background()))

	exists, err := afero.DirExists(p.FS, filepath.Join(path, "pkg", "cmd", "start", "stop"))
	require.NoError(t, err)
	assert.False(t, exists)
}

// remove warned and deleted the command when it could not take the
// registration out for any reason but a refusal, leaving the parent naming a
// package that was gone.
func TestRemove_StopsWhenItCannotDeregister(t *testing.T) {
	for name, break_ := range map[string]func(t *testing.T, fs afero.Fs, startPath string){
		"a renamed constructor": func(t *testing.T, fs afero.Fs, startPath string) {
			t.Helper()

			src, err := afero.ReadFile(fs, startPath)
			require.NoError(t, err)
			require.NoError(t, afero.WriteFile(fs, startPath, []byte(strings.Replace(string(src), "func NewCmdStart(", "func NewStart(", 1)), 0o644))
		},
		"a parent file of another name": func(t *testing.T, fs afero.Fs, startPath string) {
			t.Helper()

			require.NoError(t, fs.Rename(startPath, filepath.Join(filepath.Dir(startPath), "commands.go")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			g, startPath, _ := registeredStop(t, "a short variable")
			break_(t, g.writable(), startPath)

			remover := New(g.props, &Config{Path: g.config.Path, Name: "stop", Parent: "start"})
			remover.lastCommit = allCommitted
			require.Error(t, remover.Remove(context.Background()))

			exists, err := afero.Exists(g.props.FS, filepath.Join(g.config.Path, "pkg", "cmd", "start", "stop", "cmd.go"))
			require.NoError(t, err)
			assert.True(t, exists)
		})
	}
}

// A file or directory remove cannot read may import the command, so it stops.
func TestRemove_StopsWhenAFileCannotBeRead(t *testing.T) {
	for name, unreadable := range map[string]string{
		"a file":      "internal/wiring/wiring.go",
		"a directory": "internal/wiring",
	} {
		t.Run(name, func(t *testing.T) {
			g, startPath, edited := registeredStop(t, "a short variable")
			require.NoError(t, afero.WriteFile(g.writable(), filepath.Join(g.config.Path, "internal", "wiring", "wiring.go"), []byte("package wiring\n"), 0o644))

			p := *g.props
			p.FS = unreadableFile{Fs: g.writable(), path: filepath.Join(g.config.Path, unreadable)}

			remover := New(&p, &Config{Path: g.config.Path, Name: "stop", Parent: "start"})
			remover.lastCommit = allCommitted
			err := remover.Remove(context.Background())
			require.ErrorIs(t, err, ErrRegistrationNotRemovable)
			assert.Contains(t, err.Error(), "cannot be read")

			after, err := afero.ReadFile(g.props.FS, startPath)
			require.NoError(t, err)
			assert.Equal(t, edited, string(after), "nothing changed")
		})
	}
}

// A variable named like the command's but bound to another command is that
// other command: remove leaves its registration, and generate still registers
// the new command beside it.
const haltNamedLikeStop = "\tstopCmd := setup.Wrap(\"halt\", &cobra.Command{Use: \"halt\"})\n\tcmd.Register(stopCmd)\n"

func TestRemove_LeavesAnotherCommandInAVariableNamedLikeIt(t *testing.T) {
	g, startPath, edited := registeredStop(t, "a short variable")
	require.NoError(t, afero.WriteFile(g.writable(), startPath, []byte(strings.Replace(edited, "\n\treturn cmd\n", "\n"+haltNamedLikeStop+"\n\treturn cmd\n", 1)), 0o644))

	remover := New(g.props, &Config{Path: g.config.Path, Name: "stop", Parent: "start"})
	remover.lastCommit = allCommitted
	require.NoError(t, remover.Remove(context.Background()))

	after, err := afero.ReadFile(g.props.FS, startPath)
	require.NoError(t, err)
	assert.Contains(t, string(after), "cmd.Register(stopCmd)")
	assert.NotContains(t, string(after), "NewCmdStop")
}

func TestGenerate_RegistersBesideAnotherCommandInAVariableNamedLikeIt(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	path := "/work"
	p := setupTestProject(t, path)
	generateCmd(t, p, path, "start", "root")

	startPath := filepath.Join(path, "pkg", "cmd", "start", "cmd.go")
	content, err := afero.ReadFile(p.FS, startPath)
	require.NoError(t, err)
	require.NoError(t, afero.WriteFile(p.FS, startPath, []byte(strings.Replace(string(content), "\n\treturn cmd\n", "\n"+haltNamedLikeStop+"\n\treturn cmd\n", 1)), 0o644))

	generateCmd(t, p, path, "stop", "start")

	after, err := afero.ReadFile(p.FS, startPath)
	require.NoError(t, err)
	assert.Contains(t, string(after), "stop.NewCmdStop(")
	assert.Contains(t, string(after), "cmd.Register(stopCmd)")
}

// remove resolved and took out only the first import of the command, so a
// second name for the same package kept its registration.
func TestRemove_RefusesACommandImportedTwice(t *testing.T) {
	g, startPath, edited := registeredStop(t, "a short variable")

	twice := stopImport.ReplaceAllString(edited, "\tstop $1\n\ts2 $1")
	twice = strings.Replace(twice, "\tcmd.Register(k)\n", "\tcmd.Register(k)\n\tcmd.Register(s2.NewCmdStop(props))\n", 1)
	require.Contains(t, twice, "s2.NewCmdStop")
	require.NoError(t, afero.WriteFile(g.writable(), startPath, []byte(twice), 0o644))

	remover := New(g.props, &Config{Path: g.config.Path, Name: "stop", Parent: "start"})
	remover.lastCommit = allCommitted
	require.ErrorIs(t, remover.Remove(context.Background()), ErrRegistrationNotRemovable)

	after, err := afero.ReadFile(g.props.FS, startPath)
	require.NoError(t, err)
	assert.Equal(t, twice, string(after), "nothing changed")
}

// remove took out a variable bound to the command but kept its registration
// unless the variable was named after the package, which left a parent that
// did not build.
func TestRemove_TakesOutARegistrationThroughAVariable(t *testing.T) {
	for _, form := range []string{"a short variable", "a var declaration", "a variable beside a field of its name", "a local named like the package"} {
		t.Run(form, func(t *testing.T) {
			g, startPath, _ := registeredStop(t, form)

			remover := New(g.props, &Config{Path: g.config.Path, Name: "stop", Parent: "start"})
			remover.lastCommit = allCommitted
			require.NoError(t, remover.Remove(context.Background()))

			after, err := afero.ReadFile(g.props.FS, startPath)
			require.NoError(t, err)
			assert.NotContains(t, string(after), "NewCmdStop")
			assert.NotContains(t, string(after), "Register(k)")
		})
	}
}

// A parent's own function named like the new command's constructor is not the
// command, so generate still registers the command beside it.
func TestGenerate_RegistersBesideAParentFunctionOfTheSameName(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	path := "/work"
	p := setupTestProject(t, path)
	generateCmd(t, p, path, "start", "root")

	startPath := filepath.Join(path, "pkg", "cmd", "start", "cmd.go")
	content, err := afero.ReadFile(p.FS, startPath)
	require.NoError(t, err)

	param := regexp.MustCompile(`func NewCmdStart\((\w+) `).FindStringSubmatch(string(content))
	require.NotNil(t, param, string(content))
	require.Contains(t, string(content), "\treturn cmd\n")

	local := strings.Replace(string(content), "\treturn cmd\n", "\tcmd.Register(NewCmdStop("+param[1]+"))\n\treturn cmd\n", 1)
	require.NoError(t, afero.WriteFile(p.FS, startPath, []byte(local), 0o644))
	require.NoError(t, afero.WriteFile(p.FS, filepath.Join(path, "pkg", "cmd", "start", "halt.go"), []byte(`package start

import (
	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func NewCmdStop(_ *props.Props) *setup.Command {
	return setup.Wrap("halt", &cobra.Command{Use: "halt"})
}
`), 0o644))

	generateCmd(t, p, path, "stop", "start")

	after, err := afero.ReadFile(p.FS, startPath)
	require.NoError(t, err)
	assert.Contains(t, string(after), "stop.NewCmdStop(")

	remover := New(p, &Config{Path: path, Name: "stop", Parent: "start"})
	remover.lastCommit = allCommitted
	require.NoError(t, remover.Remove(context.Background()), "the parent's own function is not the registration being removed")
}
