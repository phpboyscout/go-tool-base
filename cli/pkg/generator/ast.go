package generator

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/spf13/afero"
	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go/errors"
)

type subcommandContext struct {
	parentFile           string
	parentName           string
	isRoot               bool
	capacity             int
	pkgName              string
	importPath           string
	assetsVarName        string
	propsVarName         string
	optsVarName          string
	cmdVarName           string
	rootCmdInitIdx       int
	allAssetsInitialized bool
	stmtIdxToRemove      []int
	firstAllAssetsIdx    int
	funcNameToBeCalled   string
	registered           bool
	// initVars are the variables the parent binds to the subcommand's constructor.
	initVars []string
}

// parentRegistration is what registering or deregistering a command did to its
// parent's cmd.go.
type parentRegistration int

const (
	parentUntouched parentRegistration = iota
	// parentWritten: the parent matched its recorded hash beforehand.
	parentWritten
	// parentWrittenOverEdit: the parent had been edited since it was generated.
	parentWrittenOverEdit
	// parentWrittenUnrecorded: the manifest records no hash for the parent, so
	// gtb cannot say the file is its own.
	parentWrittenUnrecorded
)

func (g *Generator) registerSubcommand() (parentRegistration, error) {
	g.props.Logger.Debug("Preparing subcommand context for registration...")

	ctx, err := g.prepareSubcommandContext()
	if err != nil {
		return parentUntouched, err
	}

	if g.files().sealed(ctx.parentFile, "registering subcommand "+g.config.Name) {
		return parentUntouched, nil
	}

	g.props.Logger.Debug("reading parent command file", "path", ctx.parentFile)

	fsrc, err := afero.ReadFile(g.props.FS, ctx.parentFile)
	if err != nil {
		return parentUntouched, errors.Wrap(err, "failed to read parent command file")
	}

	// Whether the parent matches its recorded hash is decided before this run
	// writes into it; the hash is refreshed afterwards only when it did.
	// Recording the hash of a hand-edited parent made the edit read as
	// generated, and the reshape or the next regenerate overwrote it (F23).
	written := g.registrationOver(fsrc)

	g.props.Logger.Debug("Parsing parent command AST...")

	f, err := decorator.Parse(fsrc)
	if err != nil {
		return parentUntouched, errors.Wrap(err, "failed to parse parent command file")
	}

	if slices.Contains(g.commandRegistrations(f, ctx.parentFile), ctx.constructor(g.config.Name)) {
		// The scan follows registrations this writer cannot see, such as one
		// inside an if or through a dot import. Writing another would register
		// the command twice, or unconditionally.
		g.props.Logger.Debug("parent already registers the subcommand, leaving the file alone", "command", g.config.Name)

		return parentUntouched, nil
	}

	g.resolveImportAlias(f, ctx)

	g.props.Logger.Debug("adding import", "import", ctx.importPath)
	g.addSubcommandImport(f, ctx.importPath, ctx.pkgName)

	targetFunc, err := g.findSubcommandTargetFunction(f, ctx.parentName, ctx.parentFile)
	if err != nil {
		return parentUntouched, err
	}

	g.props.Logger.Debug(fmt.Sprintf("Analyzing target function NewCmd%s for existing registrations", PascalCase(ctx.parentName)))
	g.analyzeTargetFunction(f, targetFunc, ctx)

	if ctx.registered {
		// The parent already registers this command. Writing the parsed file
		// back would reformat a file the author may have kept, and recording
		// its hash would make that content read as generated, so the next
		// regenerate saw no conflict and overwrote it.
		g.props.Logger.Debug("subcommand already registered in parent, leaving the file alone", "command", g.config.Name)

		return parentUntouched, nil
	}

	if err := g.applySubcommandRegistration(f, targetFunc, ctx); err != nil {
		return parentUntouched, err
	}

	return written, nil
}

// registrationOver is what writing into a parent holding content does to it.
// A parent the manifest records no hash for stays unrecorded, because
// regenerate treats such a file as not created by gtb (#255). The root records
// no hash and is always gtb's.
func (g *Generator) registrationOver(content []byte) parentRegistration {
	parentParts := g.getParentPathParts()
	if len(parentParts) == 0 {
		return parentWritten
	}

	m, err := g.decodeManifestFile(ManifestPathFor(g.config.Path))
	if err != nil {
		return parentWrittenUnrecorded
	}

	var recorded string
	if cmd := walkCommandPath(m.Commands, parentParts); cmd != nil {
		recorded = cmd.Hashes["cmd.go"]
	}

	switch recorded {
	case "":
		return parentWrittenUnrecorded
	case calculateHash(content):
		return parentWritten
	default:
		return parentWrittenOverEdit
	}
}

// constructor is the child's constructor as the scan names it, by import
// path, so a parent's own function of the same name is not mistaken for it.
func (ctx *subcommandContext) constructor(name string) string {
	return ctx.importPath + ".NewCmd" + PascalCase(name)
}

// parentImportAlias is the alias the parent file imports the command under. A
// parent that already imports it keeps its alias, or the package name when it
// has none (generators before cli/v0.41.0 wrote no alias), so its registration
// is still found. Otherwise a name the file uses, or another file in its
// package declares, takes a "cmd" suffix.
func parentImportAlias(f *dst.File, importPath, pkgName, alias string, declared map[string]bool) string {
	quoted := strconv.Quote(importPath)

	for _, imp := range f.Imports {
		if imp.Path.Value == quoted {
			if imp.Name == nil {
				return pkgName
			}

			return imp.Name.Name
		}
	}

	used := usedNames(f)
	for used[alias] || declared[alias] {
		alias += "cmd"
	}

	return alias
}

// usedNames is every identifier in the file's declarations. An import without
// an alias binds its package's own name, which its path need not show
// (k8s.io/api/core/v1 is v1), but Go compiles only an import the file uses.
func usedNames(f *dst.File) map[string]bool {
	used := map[string]bool{}

	for _, decl := range f.Decls {
		dst.Inspect(decl, func(n dst.Node) bool {
			if id, ok := n.(*dst.Ident); ok {
				used[id.Name] = true
			}

			return true
		})
	}

	return used
}

// resolveImportAlias settles the alias against what the parent file already
// imports, so registering and removing a command name it the same way.
func (g *Generator) resolveImportAlias(f *dst.File, ctx *subcommandContext) {
	ctx.setImportAlias(parentImportAlias(f, ctx.importPath, commandPackageName(g.config.Name), ctx.pkgName,
		g.declaredBeside(ctx.parentFile)))
}

func (ctx *subcommandContext) setImportAlias(alias string) {
	ctx.pkgName = alias
}

func (g *Generator) prepareSubcommandContext() (*subcommandContext, error) {
	parentParts := g.getParentPathParts()
	isRoot := len(parentParts) == 0

	ctx := &subcommandContext{
		isRoot:            isRoot,
		capacity:          g.calculateManifestCapacity(),
		assetsVarName:     "assets",
		propsVarName:      "props",
		optsVarName:       "opts",
		cmdVarName:        "cmd",
		rootCmdInitIdx:    -1,
		firstAllAssetsIdx: -1,
		pkgName:           commandImportAlias(g.config.Name),
	}

	var parentRelPath string

	if isRoot {
		parentRelPath = filepath.Join("pkg", "cmd", "root")
		ctx.parentName = "root"
	} else {
		ctx.parentName = parentParts[len(parentParts)-1]
		parentRelPath = filepath.Join("pkg", "cmd", filepath.Join(parentParts...))
	}

	ctx.parentFile = filepath.Join(g.config.Path, parentRelPath, "cmd.go")

	if _, err := g.props.FS.Stat(ctx.parentFile); os.IsNotExist(err) {
		ctx.parentFile = g.fallbackParentFile(parentRelPath, ctx.parentName, isRoot)

		if _, err := g.props.FS.Stat(ctx.parentFile); os.IsNotExist(err) {
			return nil, errors.Newf("%w in %s", ErrParentCommandFileNotFound, parentRelPath)
		}
	}

	moduleName, err := g.getModuleName()
	if err != nil {
		return nil, err
	}

	cmdSubPath, err := g.getCommandPath()
	if err != nil {
		return nil, err
	}

	relCmdPath, err := filepath.Rel(g.config.Path, cmdSubPath)
	if err != nil {
		return nil, err
	}

	ctx.importPath = fmt.Sprintf("%s/%s", moduleName, relCmdPath)
	ctx.setImportAlias(ctx.pkgName)
	ctx.funcNameToBeCalled = "NewCmd" + PascalCase(g.config.Name)

	return ctx, nil
}

func (g *Generator) calculateManifestCapacity() int {
	manifestPath := filepath.Join(g.config.Path, ".gtb", "manifest.yaml")
	capacity := 0

	if data, err := afero.ReadFile(g.props.FS, manifestPath); err == nil {
		var m Manifest

		if err := yaml.Unmarshal(data, &m); err == nil {
			capacity = countCommandsWithAssets(m.Commands) + 1 // +1 for root

			if g.config.WithAssets {
				capacity++
			}
		}
	}

	const fallbackCapacity = 2

	if capacity == 0 {
		return fallbackCapacity
	}

	return capacity
}

func (g *Generator) fallbackParentFile(relPath, name string, isRoot bool) string {
	if isRoot {
		return filepath.Join(g.config.Path, relPath, "root.go")
	}

	return filepath.Join(g.config.Path, relPath, name+".go")
}

func (g *Generator) addSubcommandImport(f *dst.File, path, alias string) {
	g.ensureImport(f, alias, fmt.Sprintf("\"%s\"", path))
}

// ensureImport adds quotedPath (a double-quoted import path) to f's imports if it
// is not already present, appending to the last import block or creating one. The
// import is given an explicit alias so the dst-incremental form matches the
// alias-everything style the jennifer renderer emits on a full regenerate —
// otherwise a freshly-generated subcommand import gains an alias on the first
// `regenerate project` (cosmetic round-trip churn).
func (g *Generator) ensureImport(f *dst.File, alias, quotedPath string) {
	if g.hasImport(f, quotedPath) {
		return
	}

	spec := &dst.ImportSpec{Path: &dst.BasicLit{Kind: token.STRING, Value: quotedPath}}
	if alias != "" {
		spec.Name = dst.NewIdent(alias)
	}

	if decl := g.findLastImportDecl(f); decl != nil {
		decl.Specs = append(decl.Specs, spec)

		return
	}

	f.Decls = append([]dst.Decl{&dst.GenDecl{
		Tok:   token.IMPORT,
		Specs: []dst.Spec{spec},
	}}, f.Decls...)
}

func (g *Generator) hasImport(f *dst.File, path string) bool {
	for _, imp := range f.Imports {
		if imp.Path.Value == path {
			return true
		}
	}

	return false
}

func (g *Generator) findLastImportDecl(f *dst.File) *dst.GenDecl {
	var lastImportDecl *dst.GenDecl

	for _, decl := range f.Decls {
		if gd, ok := decl.(*dst.GenDecl); ok && gd.Tok == token.IMPORT {
			lastImportDecl = gd
		}
	}

	return lastImportDecl
}

func (g *Generator) findSubcommandTargetFunction(f *dst.File, parentName, parentFile string) (*dst.FuncDecl, error) {
	funcName := "NewCmd" + PascalCase(parentName)

	for _, decl := range f.Decls {
		if fn, ok := decl.(*dst.FuncDecl); ok && fn.Name.Name == funcName {
			return fn, nil
		}
	}

	return nil, errors.Newf("%w %s in %s", ErrFuncNotFound, funcName, parentFile)
}

func (g *Generator) analyzeTargetFunction(f *dst.File, fn *dst.FuncDecl, ctx *subcommandContext) {
	g.findAssetsVariableName(f, ctx)

	g.findPropsFromParams(fn, ctx)
	g.collectInitVars(fn, ctx)

	for i, stmt := range fn.Body.List {
		if as, ok := stmt.(*dst.AssignStmt); ok {
			g.analyzeAssignStmt(as, i, ctx)
		}

		if ds, ok := stmt.(*dst.DeclStmt); ok {
			g.checkAllAssetsInitialized(ds, ctx)
		}

		if es, ok := stmt.(*dst.ExprStmt); ok {
			g.analyzeExprStmt(es, ctx)
		}
	}

	g.removeMarkedStatements(fn, ctx)
}

func (g *Generator) checkAllAssetsInitialized(ds *dst.DeclStmt, ctx *subcommandContext) {
	gd, ok := ds.Decl.(*dst.GenDecl)
	if !ok || gd.Tok != token.VAR {
		return
	}

	for _, spec := range gd.Specs {
		v, ok := spec.(*dst.ValueSpec)
		if !ok {
			continue
		}

		for _, name := range v.Names {
			if name.Name == "allAssets" {
				ctx.allAssetsInitialized = true
			}
		}
	}
}

func (g *Generator) findAssetsVariableName(f *dst.File, ctx *subcommandContext) {
	for _, decl := range f.Decls {
		g.processAssetsVarDecl(decl, ctx)
	}
}

func (g *Generator) processAssetsVarDecl(decl dst.Decl, ctx *subcommandContext) {
	gd, ok := decl.(*dst.GenDecl)
	if !ok || gd.Tok != token.VAR {
		return
	}

	for _, spec := range gd.Specs {
		v, ok := spec.(*dst.ValueSpec)
		if !ok {
			continue
		}

		for _, name := range v.Names {
			if strings.Contains(name.Name, "assets") {
				ctx.assetsVarName = name.Name
			}

			if name.Name == "allAssets" {
				ctx.allAssetsInitialized = true
			}
		}
	}
}

func (g *Generator) findPropsFromParams(fn *dst.FuncDecl, ctx *subcommandContext) {
	for _, field := range fn.Type.Params.List {
		for _, name := range field.Names {
			lower := strings.ToLower(name.Name)
			if lower == "props" || lower == "p" {
				ctx.propsVarName = name.Name

				return
			}

			if strings.Contains(lower, "props") {
				ctx.propsVarName = name.Name

				return
			}
		}
	}
}

func (g *Generator) removeMarkedStatements(fn *dst.FuncDecl, ctx *subcommandContext) {
	for i := len(ctx.stmtIdxToRemove) - 1; i >= 0; i-- {
		idx := ctx.stmtIdxToRemove[i]
		fn.Body.List = append(fn.Body.List[:idx], fn.Body.List[idx+1:]...)

		if idx < ctx.rootCmdInitIdx {
			ctx.rootCmdInitIdx--
		}
	}
}

func (g *Generator) analyzeAssignStmt(as *dst.AssignStmt, idx int, ctx *subcommandContext) {
	for i, expr := range as.Rhs {
		g.checkRegistrationAndRootInit(as, expr, idx, i, ctx)

		g.checkPropsAssignment(as, expr, i, ctx)
		g.checkOptsAssignment(as, expr, i, ctx)

		if i < len(as.Lhs) {
			if id, ok := as.Lhs[i].(*dst.Ident); ok && id.Name == "allAssets" {
				g.handleAllAssetsAssignment(as, expr, idx, ctx)
			}
		}
	}
}

func (g *Generator) analyzeExprStmt(es *dst.ExprStmt, ctx *subcommandContext) {
	call, ok := es.X.(*dst.CallExpr)
	if !ok {
		return
	}

	sel, ok := call.Fun.(*dst.SelectorExpr)
	if !ok {
		return
	}

	switch sel.Sel.Name {
	case "AddCommand", "Register":
		// parent.AddCommand(...) and parent.Register(...) both register
		// a child against the parent — either matters for idempotency.
		for _, arg := range call.Args {
			if g.isRegistrationArg(arg, ctx) {
				ctx.registered = true
			}
		}
	}
}

func (g *Generator) isRegistrationArg(arg dst.Expr, ctx *subcommandContext) bool {
	// Inline constructor: cmd.Register(pkg.NewCmdSub(props)) — the live form —
	// or the legacy cmd.AddCommand(pkg.NewCmdSub(props)).
	if argCall, ok := arg.(*dst.CallExpr); ok {
		if argSel, ok := argCall.Fun.(*dst.SelectorExpr); ok {
			if xid, ok := argSel.X.(*dst.Ident); ok && xid.Name == ctx.pkgName && argSel.Sel.Name == ctx.funcNameToBeCalled {
				return true
			}
		}
	}

	// Variable form: cmd.Register(k), with k bound to the constructor.
	id, ok := arg.(*dst.Ident)

	return ok && slices.Contains(ctx.initVars, id.Name)
}

func (g *Generator) checkRegistrationAndRootInit(as *dst.AssignStmt, expr dst.Expr, idx, i int, ctx *subcommandContext) {
	call, ok := expr.(*dst.CallExpr)
	if !ok {
		return
	}

	sel, ok := call.Fun.(*dst.SelectorExpr)
	if !ok {
		return
	}

	if xid, ok := sel.X.(*dst.Ident); ok && xid.Name == ctx.pkgName && sel.Sel.Name == ctx.funcNameToBeCalled {
		ctx.registered = true
	}

	if sel.Sel.Name == "NewCmdRoot" {
		g.handleNewCmdRootInit(as, call, idx, i, ctx)
	}
}

func (g *Generator) handleNewCmdRootInit(as *dst.AssignStmt, call *dst.CallExpr, idx, i int, ctx *subcommandContext) {
	ctx.rootCmdInitIdx = idx

	if i < len(as.Lhs) {
		if id, ok := as.Lhs[i].(*dst.Ident); ok {
			ctx.cmdVarName = id.Name
		}
	}

	// Check arguments for inline subcommand initialization; with the external
	// adapter attached the local commands sit in a literal inside append.
	for _, arg := range rootCommandArgs(call) {
		if argCall, ok := arg.(*dst.CallExpr); ok {
			if argSel, ok := argCall.Fun.(*dst.SelectorExpr); ok {
				if xid, ok := argSel.X.(*dst.Ident); ok && xid.Name == ctx.pkgName && argSel.Sel.Name == ctx.funcNameToBeCalled {
					ctx.registered = true
				}
			}
		}
	}
}

func (g *Generator) checkPropsAssignment(as *dst.AssignStmt, expr dst.Expr, i int, ctx *subcommandContext) {
	unary, ok := expr.(*dst.UnaryExpr)
	if !ok || unary.Op != token.AND {
		return
	}

	composite, ok := unary.X.(*dst.CompositeLit)
	if !ok {
		return
	}

	if sel, ok := composite.Type.(*dst.SelectorExpr); ok && sel.Sel.Name == "Props" {
		if i < len(as.Lhs) {
			if id, ok := as.Lhs[i].(*dst.Ident); ok {
				ctx.propsVarName = id.Name
			}
		}
	}
}

func (g *Generator) checkOptsAssignment(as *dst.AssignStmt, expr dst.Expr, i int, ctx *subcommandContext) {
	unary, ok := expr.(*dst.UnaryExpr)
	if !ok || unary.Op != token.AND {
		return
	}

	composite, ok := unary.X.(*dst.CompositeLit)
	if !ok {
		return
	}

	if sel, ok := composite.Type.(*dst.SelectorExpr); ok && strings.HasSuffix(sel.Sel.Name, "Options") {
		if i < len(as.Lhs) {
			if id, ok := as.Lhs[i].(*dst.Ident); ok {
				ctx.optsVarName = id.Name
			}
		}
	}
}

func (g *Generator) handleAllAssetsAssignment(as *dst.AssignStmt, expr dst.Expr, idx int, ctx *subcommandContext) {
	if call, ok := expr.(*dst.CallExpr); ok {
		if fid, ok := call.Fun.(*dst.Ident); ok && fid.Name == "make" {
			ctx.allAssetsInitialized = true

			const maxArgs = 3

			if len(call.Args) >= maxArgs {
				call.Args[2] = &dst.BasicLit{Kind: token.INT, Value: fmt.Sprintf("%d", ctx.capacity)}
			}

			return
		}
	}

	if ctx.isRoot && as.Tok == token.DEFINE {
		ctx.stmtIdxToRemove = append(ctx.stmtIdxToRemove, idx)

		if ctx.firstAllAssetsIdx == -1 {
			ctx.firstAllAssetsIdx = idx
		}
	}
}

func (g *Generator) applySubcommandRegistration(f *dst.File, fn *dst.FuncDecl, ctx *subcommandContext) error {
	if ctx.isRoot && ctx.rootCmdInitIdx != -1 {
		g.props.Logger.Debug("inserting subcommand into root NewCmdRoot call", "command", g.config.Name)
		g.insertIntoRoot(fn, ctx)
	} else {
		g.props.Logger.Debug("inserting Register call before return statement", "command", g.config.Name)

		stmt := g.createRegistrationStmts(ctx)
		g.insertGeneric(fn, stmt)
	}

	return g.saveAstFile(f, ctx.parentFile)
}

func (g *Generator) createRegistrationStmts(ctx *subcommandContext) dst.Stmt {
	// Emit: cmd.Register(pkg.NewCmdName(props))
	//
	// Each NewCmd<Name> returns *setup.Command carrying its own feature, so
	// the parent only needs to attach the child via Register — middleware is
	// wired once at attach time. This replaces the now-removed
	// setup.AddCommandWithMiddleware(parent, child, props.<Name>Cmd) emission,
	// which referenced a feature constant the generator never created.
	newCmdCall := &dst.CallExpr{
		Fun: &dst.SelectorExpr{
			X:   dst.NewIdent(ctx.pkgName),
			Sel: dst.NewIdent("NewCmd" + PascalCase(g.config.Name)),
		},
		Args: []dst.Expr{dst.NewIdent(ctx.propsVarName)},
	}

	callExpr := &dst.CallExpr{
		Fun: &dst.SelectorExpr{
			X:   dst.NewIdent(ctx.cmdVarName),
			Sel: dst.NewIdent("Register"),
		},
		Args: []dst.Expr{newCmdCall},
	}

	addCmdStmt := &dst.ExprStmt{
		X: callExpr,
	}

	// Ensure newline before Register
	addCmdStmt.Decs.Before = dst.NewLine

	return addCmdStmt
}

func (g *Generator) insertIntoRoot(fn *dst.FuncDecl, ctx *subcommandContext) {
	// We no longer need initStmt (subCmd := NewSubCmd(p)) or appendAssetsStmt (allAssets = append(...))
	// Instead, we inject the NewSubCmd call directly into NewCmdRoot
	g.appendSubcommandCallToRootInit(fn, ctx)
}

func (g *Generator) appendSubcommandCallToRootInit(fn *dst.FuncDecl, ctx *subcommandContext) {
	for _, stmt := range fn.Body.List {
		as, ok := stmt.(*dst.AssignStmt)
		if !ok {
			continue
		}

		for _, expr := range as.Rhs {
			if call := rootCall(expr); call != nil {
				insertIntoRootCall(call, ctx)

				return
			}
		}
	}
}

// rootCall returns expr as the NewCmdRoot call it is, or nil.
func rootCall(expr dst.Expr) *dst.CallExpr {
	call, ok := expr.(*dst.CallExpr)
	if !ok {
		return nil
	}

	if sel, ok := call.Fun.(*dst.SelectorExpr); ok && sel.Sel.Name == "NewCmdRoot" {
		return call
	}

	return nil
}

// insertIntoRootCall adds pkg.NewCmdName(p) to the root call. With the
// external adapter the call is
// NewCmdRoot(p, append([]*setup.Command{…}, external.Commands(p)...)...) and Go
// forbids an argument after the spread, so the command goes inside the
// literal; otherwise it is one more variadic argument. Both stay on the line
// the skeleton renders them on, so a following regenerate changes nothing.
func insertIntoRootCall(call *dst.CallExpr, ctx *subcommandContext) {
	newCmdCall := &dst.CallExpr{
		Fun: &dst.SelectorExpr{
			X:   dst.NewIdent(ctx.pkgName),
			Sel: dst.NewIdent(ctx.funcNameToBeCalled),
		},
		Args: []dst.Expr{dst.NewIdent("p")},
	}

	if lit := rootCommandLiteral(call); lit != nil {
		lit.Elts = append(lit.Elts, newCmdCall)

		return
	}

	call.Args = append(call.Args, newCmdCall)
}

// rootCommandLiteral returns the composite literal holding the local commands
// when the root call has the external adapter's shape,
// NewCmdRoot(p, append([]*setup.Command{…}, external.Commands(p)...)...),
// and nil for the plain variadic form.
func rootCommandLiteral(call *dst.CallExpr) *dst.CompositeLit {
	const rootAndSpread = 2

	if !call.Ellipsis || len(call.Args) != rootAndSpread {
		return nil
	}

	appendCall, ok := call.Args[1].(*dst.CallExpr)
	if !ok || len(appendCall.Args) == 0 {
		return nil
	}

	if fn, ok := appendCall.Fun.(*dst.Ident); !ok || fn.Name != "append" {
		return nil
	}

	lit, _ := appendCall.Args[0].(*dst.CompositeLit)

	return lit
}

// rootCommandArgs is every expression that registers a command in the root
// call, whichever shape the call has.
func rootCommandArgs(call *dst.CallExpr) []dst.Expr {
	if lit := rootCommandLiteral(call); lit != nil {
		return lit.Elts
	}

	return call.Args
}

func (g *Generator) insertGeneric(fn *dst.FuncDecl, stmt dst.Stmt) {
	for i, s := range fn.Body.List {
		if _, ok := s.(*dst.ReturnStmt); ok {
			// Insert before the return statement
			fn.Body.List = append(fn.Body.List[:i], append([]dst.Stmt{stmt}, fn.Body.List[i:]...)...)

			return
		}
	}

	// Fallback: append to end if no return found (unlikely for NewCmd...)
	fn.Body.List = append(fn.Body.List, stmt)
}

// saveAstFile renders f in full before it touches path, so a failed render
// leaves the file as it was (#301).
func (g *Generator) saveAstFile(f *dst.File, path string) error {
	g.props.Logger.Debug("writing modified AST", "path", path)

	var rendered bytes.Buffer
	if err := decorator.NewRestorer().Fprint(&rendered, f); err != nil {
		return errors.Wrapf(err, "rendering %s", path)
	}

	return g.files().wire(path, "editing registrations", rendered.Bytes())
}

func (g *Generator) getModuleName() (string, error) {
	content, err := afero.ReadFile(g.props.FS, filepath.Join(g.config.Path, "go.mod"))
	if err != nil {
		return "", err
	}

	lines := strings.Split(string(content), "\n")

	if len(lines) > 0 && strings.HasPrefix(lines[0], "module ") {
		return strings.TrimSpace(strings.TrimPrefix(lines[0], "module ")), nil
	}

	return "", ErrModuleNotFound
}

func (g *Generator) getParentPathParts() []string {
	p := strings.TrimSpace(g.config.Parent)

	if p == "root" || p == "" {
		return []string{}
	}

	p = strings.Trim(p, "/")

	return strings.Split(p, "/")
}

func (g *Generator) getCommandPath() (string, error) {
	pathParts := g.getParentPathParts()

	if len(pathParts) == 0 {
		return g.containedCommandPath(g.config.Name)
	}

	m, err := g.decodeManifestFile(ManifestPathFor(g.config.Path))
	if err != nil {
		return "", err
	}

	// Verify parent path exists in manifest
	if !verifyPathExists(m.Commands, pathParts) {
		return "", errors.Newf("%w: %s", ErrParentPathNotFound, g.config.Parent)
	}

	return g.containedCommandPath(filepath.Join(append(pathParts, g.config.Name)...))
}

// containedCommandPath joins rel under <project>/pkg/cmd and rejects any
// result that escapes that directory (or resolves to the directory itself).
// This is the single chokepoint in front of the command-directory
// write/RemoveAll sinks: even if a hostile name slips past entry-point
// validation, the traversal is stopped here.
func (g *Generator) containedCommandPath(rel string) (string, error) {
	cmdRoot := filepath.Join(g.config.Path, "pkg", "cmd")

	target, contained, err := joinContained(cmdRoot, rel)
	if err != nil || contained == "." {
		return "", errors.Newf("command path %q escapes the project command directory", rel)
	}

	return target, nil
}

// joinContained joins rel beneath root and returns the result together with
// its root-relative form, rejecting any result that escapes root. Shared by
// the command-directory chokepoint above and the AI doc-tool containment in
// docs.go so the two guards cannot drift apart.
func relEscapes(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Within reports whether path is root or lies beneath it, both resolved
// against the working directory.
func Within(root, path string) (bool, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false, errors.Wrapf(err, "resolving %s", root)
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return false, errors.Wrapf(err, "resolving %s", path)
	}

	rel, err := filepath.Rel(absRoot, absPath)

	return err == nil && !relEscapes(rel), nil
}

func joinContained(root, rel string) (target, contained string, err error) {
	target = filepath.Join(root, rel)

	contained, rerr := filepath.Rel(root, target)
	if rerr != nil || relEscapes(contained) {
		return "", "", errors.Newf("path %q escapes %q", rel, root)
	}

	return target, contained, nil
}

// deregistration is a parent's cmd.go without one subcommand, worked out and not
// yet written. file is nil when the parent has nothing to take out.
type deregistration struct {
	file    *dst.File
	path    string
	written parentRegistration
}

func (g *Generator) planDeregistration() (deregistration, error) {
	ctx, err := g.prepareSubcommandContext()
	if err != nil {
		return deregistration{}, err
	}

	if err := g.refuseOtherImporters(ctx); err != nil {
		return deregistration{}, err
	}

	fsrc, err := afero.ReadFile(g.props.FS, ctx.parentFile)
	if err != nil {
		return deregistration{}, errors.Wrap(err, "failed to read parent command file")
	}

	f, err := decorator.Parse(fsrc)
	if err != nil {
		return deregistration{}, errors.Wrap(err, "failed to parse parent command file")
	}

	if relPath := g.relProjectPath(ctx.parentFile); g.ignoreRules().IsSealed(relPath) {
		return deregistration{path: ctx.parentFile}, g.refuseSealedParent(f, ctx, relPath)
	}

	g.resolveImportAlias(f, ctx)

	targetFunc, err := g.findSubcommandTargetFunction(f, ctx.parentName, ctx.parentFile)
	if err != nil {
		return deregistration{}, err
	}

	g.removeSubcommandRegistration(targetFunc, ctx)

	// Any registration left, followed or not, names the import or a variable.
	if namesAny(targetFunc.Body, ctx.initVars) || namesImport(f, ctx) {
		return deregistration{}, notRemovable(ctx.parentFile+" registers "+g.config.Name, g.config.Name)
	}

	// After the check, which resolves what is left through this import.
	g.removeSubcommandImport(f, ctx.importPath)

	return deregistration{file: f, path: ctx.parentFile, written: g.registrationOver(fsrc)}, nil
}

// refuseSealedParent fails while a parent gtb may not edit still imports the
// command, because deleting the command would leave a project that doesn't
// build.
func (g *Generator) refuseSealedParent(f *dst.File, ctx *subcommandContext, relPath string) error {
	imported := slices.ContainsFunc(f.Imports, func(imp *dst.ImportSpec) bool {
		return imp.Path.Value == strconv.Quote(ctx.importPath)
	})
	if !imported {
		return nil
	}

	return errors.WithHintf(
		errors.Newf("%w: %s is sealed in .gtb/ignore and still registers %s", ErrRegistrationNotRemovable, relPath, g.config.Name),
		"Nothing was changed. Take the registration out of %s by hand, or run: gtb ignore unseal '%s'", relPath, g.ignoreRules().sealedBy(relPath))
}

func (g *Generator) deregisterSubcommand(plan deregistration) error {
	if plan.file == nil {
		return nil
	}

	return g.saveAstFile(plan.file, plan.path)
}

func notRemovable(why, command string) error {
	return errors.WithHintf(errors.Newf("%w: %s", ErrRegistrationNotRemovable, why),
		"gtb removes a registration written as its own statement in the parent's cmd.go, cmd.Register(pkg.NewCmdX(props)), "+
			"or through a variable, with %s imported once and nowhere else. "+
			"Remove the rest by hand and run remove again. Nothing has been changed.", command)
}

// refuseOtherImporters refuses while a non-test file outside the command's own
// directory imports its package or one below it, apart from the one import of
// the command in the parent that remove takes out: deleting the directory
// would leave the rest naming a package that is gone. It refuses too when it
// cannot look.
func (g *Generator) refuseOtherImporters(ctx *subcommandContext) error {
	cmdDir, err := g.getCommandPath()
	if err != nil {
		return notRemovable("cannot find "+g.config.Name+"'s directory: "+err.Error(), g.config.Name)
	}

	sources, err := g.goSources(g.config.Path)
	if err != nil {
		return notRemovable(unreadableSource(g.config.Path, err).Error(), g.config.Name)
	}

	for _, path := range sources {
		if strings.HasPrefix(path, cmdDir+string(filepath.Separator)) {
			continue
		}

		imports, err := g.commandImports(path, ctx.importPath)
		if err != nil {
			return notRemovable(err.Error(), g.config.Name)
		}

		if path == ctx.parentFile {
			if taken := slices.Index(imports, ctx.importPath); taken >= 0 {
				imports = slices.Delete(imports, taken, taken+1)
			}
		}

		if len(imports) > 0 {
			importer, _ := filepath.Rel(g.config.Path, path)

			return notRemovable(importer+" imports "+imports[0], g.config.Name)
		}
	}

	return nil
}

// commandImports are the file's imports of importPath or a package below it.
func (g *Generator) commandImports(path, importPath string) ([]string, error) {
	src, err := afero.ReadFile(g.props.FS, path)
	if err != nil {
		return nil, unreadableSource(path, err)
	}

	// A file that does not parse is the build's to report; it names no import.
	f, _ := parser.ParseFile(token.NewFileSet(), path, src, parser.ImportsOnly)
	if f == nil {
		return nil, nil
	}

	var found []string

	for _, imp := range f.Imports {
		if imported := strings.Trim(imp.Path.Value, `"`); imported == importPath || strings.HasPrefix(imported, importPath+"/") {
			found = append(found, imported)
		}
	}

	return found, nil
}

// namesAny reports whether the body still names any of the variables, as a
// registration in a block or a reassignment the remover left behind would.
func namesAny(body *dst.BlockStmt, names []string) bool {
	return refersTo(body, func(id *dst.Ident) bool { return slices.Contains(names, id.Name) })
}

// namesImport reports whether the file still uses the subcommand's import,
// which the remover is about to delete: through its alias, or for a dot
// import through the constructor.
func namesImport(f *dst.File, ctx *subcommandContext) bool {
	found := false

	for _, decl := range f.Decls {
		if gd, ok := decl.(*dst.GenDecl); ok && gd.Tok == token.IMPORT {
			continue
		}

		dst.Inspect(decl, func(n dst.Node) bool {
			switch n := n.(type) {
			case *dst.SelectorExpr:
				x, ok := n.X.(*dst.Ident)
				found = found || ok && x.Name == ctx.pkgName
			case *dst.Ident:
				found = found || ctx.pkgName == "." && n.Name == ctx.funcNameToBeCalled
			}

			return !found
		})
	}

	return found
}

// refersTo reports whether node refers to a name match accepts. A selector's
// field and a struct field's name are not references.
func refersTo(node dst.Node, match func(*dst.Ident) bool) bool {
	found := false

	dst.Inspect(node, func(n dst.Node) bool {
		switch n := n.(type) {
		case *dst.SelectorExpr:
			found = found || refersTo(n.X, match)

			return false
		case *dst.Field:
			if n.Type != nil {
				found = found || refersTo(n.Type, match)
			}

			return false
		case *dst.Ident:
			found = found || match(n)
		}

		return !found
	})

	return found
}

func (g *Generator) removeSubcommandImport(f *dst.File, path string) {
	importPath := fmt.Sprintf("\"%s\"", path)

	for i, imp := range f.Imports {
		if imp.Path.Value == importPath {
			g.removeSpecFromGenDecl(f, importPath)
			f.Imports = append(f.Imports[:i], f.Imports[i+1:]...)

			break
		}
	}
}

func (g *Generator) removeSpecFromGenDecl(f *dst.File, importPath string) {
	for j, decl := range f.Decls {
		gd, ok := decl.(*dst.GenDecl)
		if !ok || gd.Tok != token.IMPORT {
			continue
		}

		for k, spec := range gd.Specs {
			if ispec, ok := spec.(*dst.ImportSpec); ok && ispec.Path.Value == importPath {
				gd.Specs = append(gd.Specs[:k], gd.Specs[k+1:]...)

				if len(gd.Specs) == 0 {
					f.Decls = append(f.Decls[:j], f.Decls[j+1:]...)
				}

				return
			}
		}
	}
}

func (g *Generator) removeSubcommandRegistration(fn *dst.FuncDecl, ctx *subcommandContext) {
	var newList []dst.Stmt

	g.collectInitVars(fn, ctx)

	for _, stmt := range fn.Body.List {
		if g.isSubcommandInit(stmt, ctx) || g.isSubcommandRegistration(stmt, ctx) || g.isSubcommandAssetAppend(stmt, ctx) {
			continue
		}

		// A root-level command is registered as a variadic argument inside the
		// gtbRoot.NewCmdRoot(p, foo.NewCmdFoo(p), ...) call, not as its own
		// statement — strip that argument in place rather than dropping the whole
		// statement (keryx v0.19.0 Bug 1: the import was removed but the call left
		// behind, breaking the build).
		g.stripSubcommandRegistrationArg(stmt, ctx)

		newList = append(newList, stmt)
	}

	fn.Body.List = newList
}

// stripSubcommandRegistrationArg removes the `<pkg>.NewCmd<Name>(...)` argument
// from any call on a kept statement's right-hand side, preserving the statement
// and its other arguments. That is the variadic NewCmdRoot(p, child1, child2)
// registration, or the literal inside an adapter root's spread.
func (g *Generator) stripSubcommandRegistrationArg(stmt dst.Stmt, ctx *subcommandContext) {
	as, ok := stmt.(*dst.AssignStmt)
	if !ok {
		return
	}

	for _, rhs := range as.Rhs {
		call, ok := rhs.(*dst.CallExpr)
		if !ok {
			continue
		}

		if lit := rootCommandLiteral(call); lit != nil {
			lit.Elts = g.withoutSubcommandCall(lit.Elts, ctx)
		}

		call.Args = g.withoutSubcommandCall(call.Args, ctx)
	}
}

func (g *Generator) withoutSubcommandCall(exprs []dst.Expr, ctx *subcommandContext) []dst.Expr {
	return slices.DeleteFunc(exprs, func(expr dst.Expr) bool { return g.isSubcommandConstructorCall(expr, ctx) })
}

// isSubcommandConstructorCall reports whether expr is the constructor call for
// the subcommand being removed, e.g. `foo.NewCmdFoo(p)` for pkg "foo".
func (g *Generator) isSubcommandConstructorCall(expr dst.Expr, ctx *subcommandContext) bool {
	call, ok := expr.(*dst.CallExpr)
	if !ok {
		return false
	}

	sel, ok := call.Fun.(*dst.SelectorExpr)
	if !ok {
		return false
	}

	xid, ok := sel.X.(*dst.Ident)

	return ok && xid.Name == ctx.pkgName && sel.Sel.Name == ctx.funcNameToBeCalled
}

// collectInitVars records the variables fn binds to the subcommand's
// constructor, which are the only names that stand for the subcommand.
func (g *Generator) collectInitVars(fn *dst.FuncDecl, ctx *subcommandContext) {
	ctx.initVars = nil

	for _, stmt := range fn.Body.List {
		ctx.initVars = append(ctx.initVars, g.subcommandInitNames(stmt, ctx)...)
	}
}

func (g *Generator) isSubcommandInit(stmt dst.Stmt, ctx *subcommandContext) bool {
	return len(g.subcommandInitNames(stmt, ctx)) > 0
}

// subcommandInitNames are the variables stmt binds to the subcommand's
// constructor, as k := pkg.NewCmdX(props) or var k = pkg.NewCmdX(props). A
// statement or var group binding other names too is left whole, so removing it cannot take
// another command with it; the import check then refuses it.
func (g *Generator) subcommandInitNames(stmt dst.Stmt, ctx *subcommandContext) []string {
	var names []string

	bind := func(lhs []*dst.Ident, values []dst.Expr) {
		if len(lhs) == 1 && len(values) == 1 && g.isSubcommandConstructorCall(values[0], ctx) {
			names = append(names, lhs[0].Name)
		}
	}

	switch s := stmt.(type) {
	case *dst.AssignStmt:
		if s.Tok == token.DEFINE {
			var lhs []*dst.Ident

			for _, expr := range s.Lhs {
				if id, ok := expr.(*dst.Ident); ok {
					lhs = append(lhs, id)
				}
			}

			bind(lhs, s.Rhs)
		}
	case *dst.DeclStmt:
		if specs := varSpecs(s); len(specs) == 1 {
			bind(specs[0].Names, specs[0].Values)
		}
	}

	return names
}

func (g *Generator) isSubcommandRegistration(stmt dst.Stmt, ctx *subcommandContext) bool {
	exprStmt, ok := stmt.(*dst.ExprStmt)
	if !ok {
		return false
	}

	call, ok := exprStmt.X.(*dst.CallExpr)
	if !ok {
		return false
	}

	sel, ok := call.Fun.(*dst.SelectorExpr)
	// cobra's parent.AddCommand(child) and the GTB setup.Command wrapper's
	// parent.Register(child) both register a subcommand; a parent built on the
	// wrapper uses Register, so removal must recognise it too.
	if !ok || (sel.Sel.Name != "AddCommand" && sel.Sel.Name != "Register") {
		return false
	}

	// A call registering others too is left whole, so removing it cannot take
	// them with it; the remover's checks then refuse it.
	return len(call.Args) == 1 && g.argRegistersSubcommand(call.Args[0], ctx)
}

// argRegistersSubcommand reports whether a registration-call argument refers to
// the subcommand in ctx — either the `<pkg>Cmd` variable (the AddCommand(var)
// form) or the `<pkg>.NewCmd<Name>(props)` constructor call (the Register form).
func (g *Generator) argRegistersSubcommand(arg dst.Expr, ctx *subcommandContext) bool {
	if id, ok := arg.(*dst.Ident); ok && slices.Contains(ctx.initVars, id.Name) {
		return true
	}

	return g.isSubcommandConstructorCall(arg, ctx)
}

func (g *Generator) isSubcommandAssetAppend(stmt dst.Stmt, ctx *subcommandContext) bool {
	as, ok := stmt.(*dst.AssignStmt)
	if !ok || as.Tok != token.ASSIGN {
		return false
	}

	for _, lhs := range as.Lhs {
		if id, ok := lhs.(*dst.Ident); ok && id.Name == "allAssets" {
			return g.checkAssetAppendRHS(as.Rhs, ctx)
		}
	}

	return false
}

func (g *Generator) checkAssetAppendRHS(rhs []dst.Expr, ctx *subcommandContext) bool {
	for _, expr := range rhs {
		call, ok := expr.(*dst.CallExpr)
		if !ok {
			continue
		}

		id, ok := call.Fun.(*dst.Ident)
		if !ok || id.Name != "append" {
			continue
		}

		if len(call.Args) > 1 {
			if aid, ok := call.Args[1].(*dst.Ident); ok && strings.HasSuffix(aid.Name, "Assets") && strings.HasPrefix(aid.Name, ctx.pkgName) {
				return true
			}
		}
	}

	return false
}
