package repopolicy

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// generatorPrograms lists every program the generator's packages start, by the
// file and function that start it, with the decision that lets it (spec 0234 D11).
var generatorPrograms = map[string]map[string]string{
	"cli/pkg/agent/tools.go": {
		"createSingleDirTool: (given)":  "the repair step's runner; what it is given is listed where it is called",
		"GoBuildTool: go build ./...":   "changes no project file",
		"GoTestTool: go test ./...":     "runs the project's own tests, as verify does",
		"GoGetTool: go get":             "0234 D10: asks ModuleCheck first",
		"LinterTool: golangci-lint run": "0234 D10: without --fix, so it changes nothing",
		"GoModTidyTool: go mod tidy":    "0234 D10: asks ModuleCheck first",
	},
	"cli/pkg/cmd/generate/plugin_key.go": {
		"pluginKeyRunner.orDefault: exec.LookPath (as a value)":       "finds sigillum",
		"pluginKeyRunner.orDefault: exec.CommandContext (as a value)": "runs sigillum, which makes the key the author chose to make",
	},
	"cli/pkg/generator/docs.go": {
		"Generator.handleGoDocTool: go doc": "changes no project file",
	},
	"cli/pkg/generator/dryrun.go": {
		"Generator.runDryRunPostProcessing: (given)": "runs in the temporary copy; the programs are listed under dryRunChecks",
		"Generator.runDryRunCommand: (given)":        "the runner; what it is given is listed where it is called",
	},
	"cli/pkg/generator/external.go": {
		"Generator.pinExternalRequire: go get": "0234 D8: not run when go.mod or go.sum is sealed",
	},
	"cli/pkg/generator/last_commit.go": {
		"inLastCommit: git": "finds git",
		"gitOutput: git":    "0234 D6: only reads the last commit",
	},
	"cli/pkg/generator/project_files.go": {
		"projectFiles.format: go fmt": "0234 D11: only a file the gate has just written",
	},
	"cli/pkg/generator/skeleton.go": {
		"Generator.runLinter: golangci-lint":               "0234 D8: --fix only in a new folder",
		"Generator.runCapturedCommand: (given)":            "the runner; what it is given is listed where it is called",
		"Generator.toolOnPath: exec.LookPath (as a value)": "finds a program",
		"Generator.tidyModule: go mod tidy":                "0234 D8: not run when go.mod or go.sum is sealed",
		"Generator.dryRunChecks: go mod tidy (queued)":     "runs in the dry run's temporary copy",
		"Generator.dryRunChecks: golangci-lint (queued)":   "runs in the dry run's temporary copy",
		"Generator.runSkeletonCommand: (given)":            "the runner; what it is given is listed where it is called",
	},
}

// programStarters are the calls that start a program, with the position of its
// name. createSingleDirTool and the run functions are the generator's own.
var programStarters = map[string]int{
	"exec.Command": 0, "exec.CommandContext": 1, "exec.LookPath": 0,
	"os.StartProcess": 0, "syscall.Exec": 0, "syscall.ForkExec": 0, "syscall.StartProcess": 0,
	"runCommand": 2, "runCapturedCommand": 2, "runSkeletonCommand": 2, "runDryRunCommand": 2,
	"createSingleDirTool": 3,
}

const (
	given   = "(given)"
	asValue = "(as a value)"
)

// TestEveryProgramTheGeneratorStartsIsListed fails for a program started from a
// place generatorPrograms doesn't list, because a program can change a project's
// files without going through projectFiles.
func TestEveryProgramTheGeneratorStartsIsListed(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	found := map[string]map[string]bool{}

	for _, f := range listGoFiles(t, root) {
		if strings.HasSuffix(f, "_test.go") || !strings.HasPrefix(f, "cli/pkg/") {
			continue
		}

		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, f), nil, parser.SkipObjectResolution)
		require.NoError(t, err)

		assert.False(t, renamesExec(file), "%s imports os/exec under another name, which hides what it starts", f)

		found[f] = map[string]bool{}

		for _, p := range programsIn(file) {
			found[f][p] = true

			assert.NotEmpty(t, generatorPrograms[f][p], "%s starts a program that generatorPrograms doesn't list: %q", f, p)
		}
	}

	for f, programs := range generatorPrograms {
		for p := range programs {
			assert.True(t, found[f][p], "%s no longer starts a program that generatorPrograms lists: %q", f, p)
		}
	}
}

func renamesExec(file *ast.File) bool {
	for _, imp := range file.Imports {
		if imp.Path.Value == `"os/exec"` && imp.Name != nil {
			return true
		}
	}

	return false
}

// programsIn names each program the file starts, as "function: program".
func programsIn(file *ast.File) []string {
	var out []string

	for _, decl := range file.Decls {
		name := "(package)"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			name = funcName(fn)
		}

		for _, p := range programsStarted(decl) {
			out = append(out, name+": "+p)
		}
	}

	return out
}

func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}

	typ := fn.Recv.List[0].Type
	if ptr, ok := typ.(*ast.StarExpr); ok {
		typ = ptr.X
	}

	if id, ok := typ.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}

	return fn.Name.Name
}

func programsStarted(within ast.Node) []string {
	var out []string

	called := map[ast.Expr]bool{}

	ast.Inspect(within, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if at, ok := programStarters[starterName(n.Fun)]; ok {
				called[n.Fun] = true

				out = append(out, programAt(n.Args, at))
			}
		case *ast.SelectorExpr:
			// A starter handed on as a value runs whatever it is given later.
			if _, ok := programStarters[starterName(n)]; ok && !called[n] && isPackage(n) {
				out = append(out, starterName(n)+" "+asValue)
			}
		case *ast.AssignStmt:
			out = append(out, queuedPrograms(n)...)
		}

		return true
	})

	return out
}

// starterName is "exec.Command" for a package's function, and the bare name for
// the generator's own.
func starterName(fun ast.Expr) string {
	switch fun := fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		if isPackage(fun) {
			return fun.X.(*ast.Ident).Name + "." + fun.Sel.Name
		}

		return fun.Sel.Name
	}

	return ""
}

func isPackage(sel *ast.SelectorExpr) bool {
	id, ok := sel.X.(*ast.Ident)

	return ok && (id.Name == "exec" || id.Name == "os" || id.Name == "syscall")
}

func programAt(args []ast.Expr, at int) string {
	if at >= len(args) {
		return given
	}

	if words := literals(args[at:]); len(words) > 0 {
		return strings.Join(words, " ")
	}

	return given
}

// literals are the leading string literals, a []string's among them.
func literals(args []ast.Expr) []string {
	var words []string

	for _, arg := range args {
		switch arg := arg.(type) {
		case *ast.BasicLit:
			word, err := strconv.Unquote(arg.Value)
			if err != nil {
				return words
			}

			words = append(words, word)
		case *ast.CompositeLit:
			return append(words, literals(arg.Elts)...)
		default:
			return words
		}
	}

	return words
}

// queuedPrograms reads the []string literals assigned to a commands field,
// which the dry run starts later.
func queuedPrograms(assign *ast.AssignStmt) []string {
	sel, ok := assign.Lhs[0].(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "commands" {
		return nil
	}

	var out []string

	for _, rhs := range assign.Rhs {
		ast.Inspect(rhs, func(n ast.Node) bool {
			if lit, ok := n.(*ast.CompositeLit); ok {
				if words := literals(lit.Elts); len(words) > 0 {
					out = append(out, strings.Join(words, " ")+" (queued)")

					return false
				}
			}

			return true
		})
	}

	return out
}

func TestProgramsIn(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"nothing":          {`ctx.Done()`, nil},
		"a program":        {`exec.CommandContext(ctx, "go", "mod", "tidy", dir)`, []string{"f: go mod tidy"}},
		"a passed name":    {`exec.CommandContext(ctx, name, args...)`, []string{"f: (given)"}},
		"a value":          {`run := exec.CommandContext`, []string{"f: exec.CommandContext (as a value)"}},
		"our own runner":   {`g.runSkeletonCommand(ctx, dir, "git", "init")`, []string{"f: git init"}},
		"an agent's tool":  {`createSingleDirTool("n", "d", "ok", []string{"go", "vet"}, nil)`, []string{"f: go vet"}},
		"a queued program": {`c.commands = append(c.commands, append([]string{"npm"}, more...))`, []string{"f: npm (queued)"}},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\nfunc f() {\n"+tt.body+"\n}\n", 0)
		require.NoError(t, err, name)
		assert.Equal(t, tt.want, programsIn(file), name)
	}
}
