package repopolicy

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNothingPanics pins spec 0237 D5: gtb's code, and the code it generates,
// returns an error, or records it with props.RefuseStart where there is no
// caller to return one to.
func TestNothingPanics(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)

	var files, offenders []string

	for _, dir := range []string{"pkg", "internal", "cli"} {
		require.NoError(t, filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				files = append(files, path)
			}

			return err
		}))
	}

	for _, path := range files {
		rel, err := filepath.Rel(root, path)
		require.NoError(t, err)

		if mayPanic(filepath.ToSlash(rel)) {
			continue
		}

		src, err := os.ReadFile(path)
		require.NoError(t, err)

		for _, line := range panicSites(t, rel, src) {
			offenders = append(offenders, rel+":"+strconv.Itoa(line))
		}
	}

	assert.Empty(t, offenders, "return an error, or record it with props.RefuseStart; compile a fixed pattern in a package variable")
}

// mayPanic is the code no tool runs: tests, and the two helpers built for them.
func mayPanic(path string) bool {
	return strings.HasSuffix(path, "_test.go") ||
		strings.HasPrefix(path, "pkg/props/test/") || strings.HasPrefix(path, "cli/cmd/e2e/")
}

func panicSites(t *testing.T, name string, src []byte) []int {
	t.Helper()

	switch filepath.Ext(name) {
	case ".tmpl":
		return templatePanics(string(src))
	case ".go":
		return goPanics(t, name, src)
	default:
		return nil
	}
}

func templatePanics(src string) []int {
	var lines []int

	for i, line := range strings.Split(src, "\n") {
		if strings.Contains(line, "panic(") {
			lines = append(lines, i+1)
		}
	}

	return lines
}

func goPanics(t *testing.T, name string, src []byte) []int {
	t.Helper()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	require.NoError(t, err)

	var lines []int

	for _, decl := range file.Decls {
		fn, isFunc := decl.(*ast.FuncDecl)
		compiles := isFunc && fn.Name.Name != "init"

		ast.Inspect(decl, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}

			switch calleeName(call.Fun) {
			case "panic", "features.MustDeclare", "jen.Panic":
				lines = append(lines, fset.Position(call.Pos()).Line)
			case "regexp.MustCompile":
				if compiles {
					lines = append(lines, fset.Position(call.Pos()).Line)
				}
			}

			return true
		})
	}

	return lines
}

func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		if pkg, ok := f.X.(*ast.Ident); ok {
			return pkg.Name + "." + f.Sel.Name
		}
	}

	return ""
}

func TestPanicSites_FindsEachForm(t *testing.T) {
	t.Parallel()

	src := `package x

var fixed = regexp.MustCompile("a")

func init() { fixed = regexp.MustCompile("b") }

func a() { panic("no") }
func b() { features.MustDeclare(r, d) }
func c() { f.Add(jen.Panic(jen.Err())) }
func d() { _ = func() { regexp.MustCompile("c") } }
func e() { fixed.MatchString("panic(") }
`

	assert.Equal(t, []int{7, 8, 9, 10}, panicSites(t, "x.go", []byte(src)))
	assert.Equal(t, []int{2}, panicSites(t, "x.go.tmpl", []byte("{{ if .X }}\n\tpanic(err)\n")))
	assert.Empty(t, panicSites(t, "x.md", []byte("panic(")))
}
