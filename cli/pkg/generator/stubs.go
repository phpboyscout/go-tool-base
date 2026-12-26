package generator

import (
	"context"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
)

const (
	contextImport = "context"
	propsImport   = "gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// ensureHookStubs appends any missing hook function stubs to an existing main.go.
// It is called when main.go is being preserved (no --force) so that enabling
// PersistentPreRun, PreRun, FlagsHook or WithInitializer on a subsequent generate doesn't
// silently leave the required function absent. Existing code is never modified or
// removed. Any extra imports required by injected stubs are also inserted.
func (g *Generator) ensureHookStubs(ctx context.Context, mainPath string, data templates.CommandData) error {
	return g.ensureStubs(ctx, mainPath, data, !data.PureGroup)
}

func (g *Generator) ensureStubs(ctx context.Context, mainPath string, data templates.CommandData, withRun bool) error {
	if g.files().sealed(mainPath, "injecting hook stubs") {
		return nil
	}

	src, err := afero.ReadFile(g.props.FS, mainPath)
	if err != nil {
		return errors.Newf("failed to read %s: %w", mainPath, err)
	}

	hooks := []hookSpec{
		{
			// A generated cmd.go that calls Run<Name> needs that function to
			// exist, so a preserved main.go which has lost it — most obviously
			// because the developer deleted it — would stop compiling. That is
			// the same failure the hook stubs below exist to prevent, so Run
			// belongs in the same table rather than being a special case.
			//
			// A PURE group is exempt: its cmd.go wires setup.GroupRunE and calls
			// nothing here, so injecting a stub would add a function nobody
			// calls — which is what issue #21 objected to.
			enabled:         withRun,
			funcName:        "Run" + data.PascalName,
			requiredImports: []string{contextImport, propsImport, "gitlab.com/phpboyscout/go/errorhandling"},
			stub: func() string {
				return fmt.Sprintf(
					"\nfunc Run%s(ctx context.Context, props *props.Props, opts *%sOptions, args []string) error {\n"+
						"\treturn errorhandling.ErrNotImplemented\n"+
						"}\n",
					data.PascalName, data.PascalName,
				)
			},
		},
		{
			enabled:         data.PersistentPreRun,
			funcName:        "PersistentPreRun" + data.PascalName,
			requiredImports: []string{contextImport, propsImport},
			stub: func() string {
				return fmt.Sprintf(
					"\nfunc PersistentPreRun%s(ctx context.Context, props *props.Props, opts *%sOptions, args []string) error {\n"+
						"\tprops.Logger.Info(\"Running persistent pre run for %s\")\n"+
						"\treturn nil\n"+
						"}\n",
					data.PascalName, data.PascalName, data.Name,
				)
			},
		},
		{
			enabled:         data.PreRun,
			funcName:        "PreRun" + data.PascalName,
			requiredImports: []string{contextImport, propsImport},
			stub: func() string {
				return fmt.Sprintf(
					"\nfunc PreRun%s(ctx context.Context, props *props.Props, opts *%sOptions, args []string) error {\n"+
						"\tprops.Logger.Info(\"Running pre run for %s\")\n"+
						"\treturn nil\n"+
						"}\n",
					data.PascalName, data.PascalName, data.Name,
				)
			},
		},
		{
			enabled:         data.FlagsHook,
			funcName:        "Flags" + data.PascalName,
			requiredImports: []string{propsImport, "github.com/spf13/pflag"},
			stub:            func() string { return "\n" + templates.FlagsHookStub(data) },
		},
		{
			enabled:  data.WithInitializer,
			funcName: "Init" + data.PascalName,
			requiredImports: []string{
				contextImport, propsImport, "gitlab.com/phpboyscout/go-tool-base/pkg/setup",
			},
			stub: func() string {
				return fmt.Sprintf(
					"\nfunc Init%s(ctx context.Context, p *props.Props, cfg setup.Editor) error {\n"+
						"\t// TODO: Implement custom initialization logic for %s\n"+
						"\treturn nil\n"+
						"}\n",
					data.PascalName, data.Name,
				)
			},
		},
	}

	content, appended := g.appendMissingStubs(string(src), mainPath, hooks)

	if !appended {
		return nil
	}

	if err := g.files().wire(mainPath, "injecting hook stubs", []byte(content)); err != nil {
		return err
	}

	g.files().format(ctx, mainPath)

	return nil
}

// ensureImport adds importPath to a Go source file that does not already import
// it under its own name. An aliased, blank or dot import does not count: the
// stubs name the package by the last element of its path.
func ensureImport(src, importPath string) string {
	fset := token.NewFileSet()

	f, err := parser.ParseFile(fset, "", src, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		return src
	}

	quoted := strconv.Quote(importPath)

	for _, imp := range f.Imports {
		if unquoted, _ := strconv.Unquote(imp.Path.Value); unquoted == importPath && (imp.Name == nil || imp.Name.Name == path.Base(importPath)) {
			return src
		}
	}

	offset := func(pos token.Pos) int { return fset.Position(pos).Offset }

	for _, decl := range f.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok && gen.Rparen.IsValid() {
			closing := offset(gen.Rparen)
			lead := "\n"

			if strings.HasSuffix(src[:closing], "\n") {
				lead = ""
			}

			return src[:closing] + lead + "\t" + quoted + "\n" + src[closing:]
		}
	}

	clauseEnd := packageClauseEnd(src, fset, f)

	return src[:clauseEnd] + "\n\nimport (\n\t" + quoted + "\n)" + src[clauseEnd:]
}

// packageClauseEnd is the offset past any comment on the clause's own line,
// where a directive such as nolint has to stay. A comment's End is short of a
// multi-line one in a CRLF file, so its closing marker is looked up instead.
func packageClauseEnd(src string, fset *token.FileSet, f *ast.File) int {
	clause := fset.Position(f.Name.End())
	end := clause.Offset

	for _, group := range f.Comments {
		for _, c := range group.List {
			start := fset.Position(c.Pos())
			if start.Offset < clause.Offset || start.Line != clause.Line {
				continue
			}

			end = start.Offset + len(c.Text)
			if strings.HasPrefix(c.Text, "/*") {
				end = start.Offset + strings.Index(src[start.Offset:], "*/") + len("*/")
			}
		}
	}

	return end
}

// isUntouchedStub reports whether the named function's body is exactly
// `return errorhandling.<sentinel>` for one of the given sentinels — the single
// statement the generator emits and nothing else.
//
// More than one sentinel is accepted because which one a stub carries depends on
// what the command was when it was scaffolded, not on what it is now: a command
// created as a leaf has ErrNotImplemented and keeps it after gaining children.
// Both are equally untouched, and an untouched stub expresses no intent.
func isUntouchedStub(f *dst.File, funcName string, sentinels ...string) bool {
	for _, d := range f.Decls {
		fn, ok := d.(*dst.FuncDecl)
		if ok && fn.Name.Name == funcName {
			for _, sentinel := range sentinels {
				if bodyIsSentinelReturn(fn, sentinel) {
					return true
				}
			}

			return false
		}
	}

	return false
}

// withoutDeclared is data without the functions that another file of
// the command's package declares, which a stub in main.go would redeclare (#235).
// A file that cannot be read declares nothing, so that it stops no generation,
// except that a new main.go leaves the initialiser to it (#240).
func (g *Generator) withoutDeclared(cmdDir string, data templates.CommandData) templates.CommandData {
	files, err := afero.ReadDir(g.props.FS, cmdDir)
	if err != nil {
		return data
	}

	var unread string

	for _, file := range files {
		f, err := g.parseBesideMainFile(cmdDir, file)
		if err != nil {
			unread = filepath.Join(cmdDir, file.Name())
		}

		if f != nil && f.Name.Name == data.Package {
			dropDeclared(f, &data)
		}
	}

	if unread != "" && data.WithInitializer && !g.hasMainFile(cmdDir) {
		g.props.Logger.Warn(fmt.Sprintf("%s: left Init%s out of main.go, because %s cannot be read and may declare it. "+
			"Fix that file, then regenerate.", data.Name, data.PascalName, g.relProjectPath(unread)))

		data.WithInitializer = false
	}

	return data
}

func dropDeclared(f *dst.File, data *templates.CommandData) {
	for prefix, enabled := range map[string]*bool{
		"PersistentPreRun": &data.PersistentPreRun,
		"PreRun":           &data.PreRun,
		"Flags":            &data.FlagsHook,
		"Init":             &data.WithInitializer,
	} {
		*enabled = *enabled && !declares(f, prefix+data.PascalName)
	}

	// A whole file from a script or a prompt is written as asked.
	if data.FullFileContent == "" && declares(f, "Run"+data.PascalName) {
		data.PureGroup = true
	}
}

func (g *Generator) hasMainFile(cmdDir string) bool {
	exists, _ := afero.Exists(g.props.FS, filepath.Join(cmdDir, "main.go"))

	return exists
}

// parseBesideMainFile parses a Go file that this system's build compiles along
// with main.go, and is nil for any other.
func (g *Generator) parseBesideMainFile(cmdDir string, file os.FileInfo) (*dst.File, error) {
	name := file.Name()
	if file.IsDir() || name == "main.go" || filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
		return nil, nil
	}

	gobuild := build.Default
	gobuild.OpenFile = func(path string) (io.ReadCloser, error) { return g.props.FS.Open(path) }

	if built, err := gobuild.MatchFile(cmdDir, name); err != nil || !built {
		return nil, err
	}

	src, err := afero.ReadFile(g.props.FS, filepath.Join(cmdDir, name))
	if err != nil {
		return nil, err
	}

	f, err := decorator.Parse(src)
	if err != nil {
		// The file as far as it parsed comes with the error.
		return nil, err
	}

	return f, nil
}

// declares reports whether f declares name at package level, as a function or
// as anything else a function of that name would clash with.
func declares(f *dst.File, name string) bool {
	for _, d := range f.Decls {
		group, ok := d.(*dst.GenDecl)
		if ok && slices.ContainsFunc(group.Specs, func(spec dst.Spec) bool { return specDeclares(spec, name) }) {
			return true
		}
	}

	return declaresFunc(f, name)
}

func specDeclares(spec dst.Spec, name string) bool {
	switch spec := spec.(type) {
	case *dst.ValueSpec:
		return slices.ContainsFunc(spec.Names, func(id *dst.Ident) bool { return id.Name == name })
	case *dst.TypeSpec:
		return spec.Name.Name == name
	default:
		return false
	}
}

// declaresFunc reports whether f declares a function with the given name.
func declaresFunc(f *dst.File, funcName string) bool {
	for _, d := range f.Decls {
		if fn, ok := d.(*dst.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == funcName {
			return true
		}
	}

	return false
}

// onlyCalled narrows data to the functions the other files of cmdDir call and
// none of them declares.
func (g *Generator) onlyCalled(cmdDir string, data templates.CommandData) templates.CommandData {
	siblings := g.siblingFiles(cmdDir, data.Package)

	missing := func(prefix string) bool {
		name := prefix + data.PascalName

		return slices.ContainsFunc(siblings, func(f *dst.File) bool { return refersTo(f, named(name)) }) &&
			!slices.ContainsFunc(siblings, func(f *dst.File) bool { return declares(f, name) })
	}

	data.PureGroup = !missing("Run")
	data.PersistentPreRun = missing("PersistentPreRun")
	data.PreRun = missing("PreRun")
	data.FlagsHook = missing("Flags")
	data.WithInitializer = missing("Init")

	return data
}

// withCalled is data with every function a file kept beside main.go still
// calls, such as the Init<Name> of an init.go whose initialiser is now off.
// Leaving one out of a rewritten main.go would not compile.
func (g *Generator) withCalled(cmdDir string, data templates.CommandData) templates.CommandData {
	called := g.onlyCalled(cmdDir, data)

	data.PureGroup = data.PureGroup && called.PureGroup
	data.PersistentPreRun = data.PersistentPreRun || called.PersistentPreRun
	data.PreRun = data.PreRun || called.PreRun
	data.FlagsHook = data.FlagsHook || called.FlagsHook
	data.WithInitializer = data.WithInitializer || called.WithInitializer

	return data
}

func (g *Generator) siblingFiles(cmdDir, pkg string) []*dst.File {
	entries, err := afero.ReadDir(g.props.FS, cmdDir)
	if err != nil {
		return nil
	}

	var files []*dst.File

	for _, entry := range entries {
		if f, _ := g.parseBesideMainFile(cmdDir, entry); f != nil && f.Name.Name == pkg {
			files = append(files, f)
		}
	}

	return files
}

func named(name string) func(*dst.Ident) bool {
	return func(id *dst.Ident) bool { return id.Name == name }
}

// registersInitialiser reports whether the file declares the initialiser type
// gtb generates for the command and registers it. The name of the file proves
// nothing: init.go is an ordinary Go file name (#319).
func (g *Generator) registersInitialiser(path, pascalName string) bool {
	src, err := afero.ReadFile(g.props.FS, path)
	if err != nil {
		return false
	}

	f, err := decorator.Parse(src)
	if err != nil {
		g.props.Logger.Warn("cannot tell whether this file registers an initialiser, because it does not parse",
			"path", g.relProjectPath(path), "error", err)

		return false
	}

	typeName := pascalName + "Initialiser"
	if !declares(f, typeName) {
		return false
	}

	return slices.ContainsFunc(f.Decls, func(d dst.Decl) bool {
		fn, ok := d.(*dst.FuncDecl)

		return ok && fn.Recv == nil && fn.Name.Name == "init" && callsRegisterWith(fn.Body, typeName)
	})
}

// callsRegisterWith reports whether body passes typeName to a call of Register.
func callsRegisterWith(body *dst.BlockStmt, typeName string) bool {
	found := false

	dst.Inspect(body, func(n dst.Node) bool {
		call, ok := n.(*dst.CallExpr)
		if !ok {
			return !found
		}

		if sel, ok := call.Fun.(*dst.SelectorExpr); ok && sel.Sel.Name == "Register" {
			found = found || slices.ContainsFunc(call.Args, func(arg dst.Expr) bool { return refersTo(arg, named(typeName)) })
		}

		return !found
	})

	return found
}

// bodyIsSentinelReturn reports whether fn's body is the single statement
// `return errorhandling.<sentinel>`.
func bodyIsSentinelReturn(fn *dst.FuncDecl, sentinel string) bool {
	if fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}

	ret, ok := fn.Body.List[0].(*dst.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}

	sel, ok := ret.Results[0].(*dst.SelectorExpr)
	if !ok || sel.Sel.Name != sentinel {
		return false
	}

	pkg, ok := sel.X.(*dst.Ident)

	return ok && pkg.Name == "errorhandling"
}

// hookSpec describes one function stub ensureHookStubs guarantees is present
// in a preserved main.go.
type hookSpec struct {
	enabled         bool
	funcName        string
	stub            func() string
	requiredImports []string
}

// appendMissingStubs appends the stub for every enabled hook the file does not
// already define, returning the updated content and whether anything changed.
func (g *Generator) appendMissingStubs(content, mainPath string, hooks []hookSpec) (string, bool) {
	appended := false

	for _, h := range hooks {
		if !h.enabled || strings.Contains(content, "func "+h.funcName+"(") {
			continue
		}

		g.props.Logger.Info("appending missing stub", "func", h.funcName, "path", mainPath)

		for _, imp := range h.requiredImports {
			content = ensureImport(content, imp)
		}

		content += h.stub()
		appended = true
	}

	return content, appended
}
