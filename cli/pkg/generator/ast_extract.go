package generator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func verifyPathExists(commands []ManifestCommand, path []string) bool {
	if len(path) == 0 {
		return true
	}

	for _, cmd := range commands {
		if cmd.Name == path[0] {
			return verifyPathExists(cmd.Commands, path[1:])
		}
	}

	return false
}

func countCommandsWithAssets(commands []ManifestCommand) int {
	count := 0

	for _, cmd := range commands {
		if cmd.WithAssets {
			count++
		}

		count += countCommandsWithAssets(cmd.Commands)
	}

	return count
}

// errNoConstructor is a Go file that declares no command.
var errNoConstructor = errors.NewSentinel("gtb.generator.no_constructor", "could not find command constructor")

// errUnreadableUse is a command whose Use the scan can't work out. Guessing the
// name would rename the command in the manifest.
var errUnreadableUse = errors.NewSentinel("gtb.generator.unreadable_use", "can't read the command's name from its Use field")

func (g *Generator) extractCommandMetadata(path string) (*ManifestCommand, string, []string, error) {
	fsrc, err := afero.ReadFile(g.props.FS, path)
	if err != nil {
		return nil, "", nil, err
	}

	f, err := decorator.Parse(fsrc)
	if err != nil {
		return nil, "", nil, err
	}

	cmd := &ManifestCommand{}
	g.detectAssets(path, f, cmd)
	g.detectInitializer(path, cmd)
	g.detectConfigValidation(path, cmd)

	cmdName := filepath.Base(filepath.Dir(path))

	targetFunc := commandConstructor(f, path)
	if targetFunc == nil {
		return nil, "", nil, errors.Wrapf(errNoConstructor, "%s", path)
	}

	scope := g.newCallScope(f, path)

	constructorName := fmt.Sprintf("%s.%s", scope.pkgPath, targetFunc.Name.Name)

	subcommandFuncs := g.processCommandBody(f, targetFunc, cmd, path, scope)

	if cmd.Name == "" {
		if setsUse(targetFunc) {
			return nil, "", nil, errors.WithHintf(errors.Newf("%w: %s", errUnreadableUse, targetFunc.Name.Name),
				"Set Use to a string, or to a constant declared in the same file.")
		}

		cmd.Name = cmdName
	}

	return cmd, constructorName, subcommandFuncs, nil
}

// commandConstructor is the function the scan reads a command from: NewCmd and
// the directory's name, or else the first function returning a command.
func commandConstructor(f *dst.File, path string) *dst.FuncDecl {
	if fn := findTargetFunction(f, "NewCmd"+PascalCase(filepath.Base(filepath.Dir(path)))); fn != nil {
		return fn
	}

	return fallbackFindTargetFunction(f)
}

// commandRegistrations are the constructors the command file at path registers,
// as regenerate manifest reads them. Adding and removing a registration ask it,
// so they never act on a registration the manifest would not record.
func (g *Generator) commandRegistrations(f *dst.File, path string) []string {
	targetFunc := commandConstructor(f, path)
	if targetFunc == nil {
		return nil
	}

	return g.processCommandBody(f, targetFunc, &ManifestCommand{}, path, g.newCallScope(f, path))
}

// unquoteLiteral decodes a Go string literal into the value it denotes. It is
// the single decoder every literal read in this file goes through.
//
// It must decode rather than trim. A double-quoted literal carries its content
// escaped, so trimming the delimiters leaves `\n` as a backslash followed by an
// n. Written into a YAML plain scalar those two characters survive verbatim,
// and a command's long description then reaches the user's terminal through
// --help with literal backslash-n where the line breaks should be — 23 of 67
// commands on keryx (issue #16). Every other escape (`\t`, `\"`, `\\`) was
// mangled the same way.
//
// Trimming was also lossy at the edges: strings.Trim removes *every* leading
// and trailing quote or backtick, so a value that legitimately ends in one lost
// it silently.
func unquoteLiteral(raw string) string {
	if unquoted, err := strconv.Unquote(raw); err == nil {
		return unquoted
	}

	// Not a well-formed literal — an unresolved constant, or a fragment a
	// caller has already flattened. Remove at most one matched pair of
	// delimiters, which is the most a malformed value can safely give up.
	for _, delim := range []string{"`", `"`} {
		if len(raw) >= 2 && strings.HasPrefix(raw, delim) && strings.HasSuffix(raw, delim) {
			return raw[1 : len(raw)-1]
		}
	}

	return raw
}

// resolveText is the string an expression spells with literals and the file's
// texts, joined with + or not. The only call it reads is string's.
func resolveText(expr dst.Expr, texts map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *dst.BasicLit:
		return unquoteLiteral(e.Value), e.Kind == token.STRING
	case *dst.Ident:
		text, ok := texts[e.Name]

		return text, ok
	case *dst.ParenExpr:
		return resolveText(e.X, texts)
	case *dst.CallExpr:
		if isStringConversion(e) {
			return resolveText(e.Args[0], texts)
		}
	case *dst.BinaryExpr:
		left, leftOK := resolveText(e.X, texts)
		right, rightOK := resolveText(e.Y, texts)

		if e.Op == token.ADD && leftOK && rightOK {
			return left + right, true
		}
	}

	return "", false
}

func isStringConversion(call *dst.CallExpr) bool {
	fn, ok := call.Fun.(*dst.Ident)

	return ok && fn.Name == "string" && len(call.Args) == 1
}

// setsUse reports whether a constructor's cobra.Command has a Use field.
func setsUse(constructor *dst.FuncDecl) bool {
	found := false

	dst.Inspect(constructor, func(n dst.Node) bool {
		literal, ok := n.(*dst.CompositeLit)
		if ok && cobraCommandComposite(&dst.UnaryExpr{Op: token.AND, X: literal}) != nil {
			found = found || slices.ContainsFunc(literal.Elts, func(elt dst.Expr) bool {
				field, ok := elt.(*dst.KeyValueExpr)
				if !ok {
					return false
				}

				key, ok := field.Key.(*dst.Ident)

				return ok && key.Name == "Use"
			})
		}

		return !found
	})

	return found
}

// Helper to resolve string values from literals or constants.
func resolveStringValue(expr dst.Expr, constants map[string]string) (string, bool) {
	if lit, ok := expr.(*dst.BasicLit); ok {
		return unquoteLiteral(lit.Value), true
	}

	if id, ok := expr.(*dst.Ident); ok {
		if val, ok := constants[id.Name]; ok {
			return val, true
		}

		if id.Name == "true" || id.Name == "false" || id.Name == "nil" {
			return id.Name, true
		}

		return id.Name, false
	}

	if _, ok := expr.(*dst.CompositeLit); ok {
		// Just return empty [] for now as raw representation for empty composite literal
		// We could be more fancy and try to print it if it has elements, but for []string{} it's []
		return "[]", true
	}

	// Unwrap an inline conversion default like int(int64(0)), recursing to the
	// inner value (keryx Bug 2). A conversion has exactly one argument.
	if call, ok := expr.(*dst.CallExpr); ok {
		if len(call.Args) == 1 {
			return resolveStringValue(call.Args[0], constants)
		}
	}

	return "", false
}

func (g *Generator) extractFromCobraLiteral(expr dst.Expr, constructor string, cmd *ManifestCommand, texts map[string]string) {
	// Real generated constructors wrap the cobra literal in the setup.Command
	// middleware helper, e.g. `setup.Wrap("name", &cobra.Command{...})`. The
	// &cobra.Command literal is then an argument of that call, not the bare
	// expression. Dig into call arguments so Short/Long (and the rest) are still
	// read — otherwise a regenerate manifest blanks every description and the
	// following regenerate project wipes the help text.
	if call, ok := expr.(*dst.CallExpr); ok {
		for _, arg := range call.Args {
			g.extractFromCobraLiteral(arg, constructor, cmd, texts)
		}

		return
	}

	composite := cobraCommandComposite(expr)
	if composite == nil {
		return
	}

	g.applyCobraLiteralFields(composite, constructor, cmd, texts)
}

// cobraCommandComposite returns the &cobra.Command{...} composite literal that
// expr points at, or nil if expr is not such a literal.
func cobraCommandComposite(expr dst.Expr) *dst.CompositeLit {
	unary, ok := expr.(*dst.UnaryExpr)
	if !ok || unary.Op != token.AND {
		return nil
	}

	composite, ok := unary.X.(*dst.CompositeLit)
	if !ok {
		return nil
	}

	sel, ok := composite.Type.(*dst.SelectorExpr)
	if !ok || sel.Sel.Name != "Command" {
		return nil
	}

	return composite
}

// applyCobraLiteralFields reads each Key: value field of a cobra.Command
// literal into the manifest command (Use, Short, Long, Aliases, …).
func (g *Generator) applyCobraLiteralFields(composite *dst.CompositeLit, constructor string, cmd *ManifestCommand, texts map[string]string) {
	var use string

	for _, elt := range composite.Elts {
		kve, ok := elt.(*dst.KeyValueExpr)
		if !ok {
			continue
		}

		key, ok := kve.Key.(*dst.Ident)
		if !ok {
			continue
		}

		val, read := resolveText(kve.Value, texts)
		if !read && (key.Name == "Short" || key.Name == "Long") {
			cmd.unreadHelp = append(cmd.unreadHelp, key.Name)
		}

		if key.Name == "Use" {
			use = val
		}

		g.processCobraKey(key.Name, val, kve.Value, constructor, cmd)
	}

	cmd.ArgNames, cmd.argNamesRead = readArgNames(use, cmd.Args)
}

func (g *Generator) processCobraKey(keyName, val string, valueExpr dst.Expr, constructor string, cmd *ManifestCommand) {
	switch keyName {
	case "Use":
		cmd.Name, _, _ = strings.Cut(strings.TrimSpace(val), " ")
	case "Short":
		cmd.Description = MultilineString(val)
	case "Long":
		cmd.LongDescription = MultilineString(val)
	case "PersistentPreRun", "PersistentPreRunE":
		if fn, ok := valueExpr.(*dst.FuncLit); ok {
			cmd.PersistentPreRun = callsHook(fn.Body, "PersistentPreRun", constructor)
		} else {
			cmd.PersistentPreRun = true
		}
	case "PreRun", "PreRunE":
		if fn, ok := valueExpr.(*dst.FuncLit); ok {
			cmd.PreRun = callsHook(fn.Body, "PreRun", constructor)
		} else {
			cmd.PreRun = true
		}
	case "Aliases":
		g.extractAliases(valueExpr, cmd)
	case "Args":
		g.recordArgs(valueExpr, constructor, cmd)
	}
}

func (g *Generator) extractAliases(expr dst.Expr, cmd *ManifestCommand) {
	if comp, ok := expr.(*dst.CompositeLit); ok {
		for _, elt := range comp.Elts {
			if lit, ok := elt.(*dst.BasicLit); ok {
				cmd.Aliases = append(cmd.Aliases, unquoteLiteral(lit.Value))
			}
		}
	}
}

// recordArgs leaves out a validator the manifest can't hold, since recording it
// would make the whole manifest invalid.
func (g *Generator) recordArgs(expr dst.Expr, constructor string, cmd *ManifestCommand) {
	g.extractArgs(expr, cmd)

	if ValidateArgs(cmd.Args) == nil {
		return
	}

	g.props.Logger.Warn("not recording a command's argument validator: the manifest can't express it",
		"command", constructor, "validator", cmd.Args, "accepted", templates.ArgsValidatorForms)

	cmd.Args = ""
}

func (g *Generator) extractArgs(expr dst.Expr, cmd *ManifestCommand) {
	if sel, ok := expr.(*dst.SelectorExpr); ok {
		// Handle cobra.NoArgs, cobra.ArbitraryArgs, etc.
		cmd.Args = sel.Sel.Name
	} else if call, ok := expr.(*dst.CallExpr); ok {
		// Handle cobra.ExactArgs(1), cobra.MinimumNArgs(1), etc.
		if sel, ok := call.Fun.(*dst.SelectorExpr); ok {
			var args []string

			for _, arg := range call.Args {
				if lit, ok := arg.(*dst.BasicLit); ok {
					args = append(args, lit.Value)
				}
			}

			cmd.Args = fmt.Sprintf("%s(%s)", sel.Sel.Name, strings.Join(args, ", "))
		}
	}
}

func (g *Generator) extractFlagFromCall(call *dst.CallExpr, constants map[string]string, cmdPath string) (*ManifestFlag, bool) {
	sel, ok := call.Fun.(*dst.SelectorExpr)
	if !ok {
		return nil, false
	}

	name := sel.Sel.Name
	if strings.Contains(name, "Flags") {
		return nil, false
	}

	// Check if it's a call on a Flags object
	subCall, ok := sel.X.(*dst.CallExpr)
	if !ok {
		return nil, false
	}

	subSel, ok := subCall.Fun.(*dst.SelectorExpr)
	if !ok || !strings.HasSuffix(subSel.Sel.Name, "Flags") {
		return nil, false
	}

	if strings.HasPrefix(name, "Mark") {
		return nil, false
	}

	flag := &ManifestFlag{}
	flag.Persistent = (subSel.Sel.Name == "PersistentFlags")

	return g.parseFlagArgs(call, flag, name, constants, cmdPath)
}

func evaluateTimeBinaryExpr(binary *dst.BinaryExpr) (string, bool) {
	if binary.Op != token.MUL {
		return "", false
	}

	x := binary.X
	y := binary.Y

	// Normalize: put basic lit in x, selector in y
	if _, ok := x.(*dst.SelectorExpr); ok {
		x, y = y, x
	}

	lit, ok := x.(*dst.BasicLit)
	if !ok {
		return "", false
	}

	sel, ok := y.(*dst.SelectorExpr)
	if !ok {
		return "", false
	}

	if xid, ok := sel.X.(*dst.Ident); !ok || xid.Name != "time" {
		return "", false
	}

	multiplier := 0
	if lit.Kind == token.INT {
		if _, err := fmt.Sscanf(lit.Value, "%d", &multiplier); err != nil {
			return "", false
		}
	} else {
		return "", false
	}

	suffix, ok := timeSuffixes[sel.Sel.Name]
	if !ok {
		return "", false
	}

	return fmt.Sprintf("%d%s", multiplier, suffix), true
}

var timeSuffixes = map[string]string{
	"Nanosecond":  "ns",
	"Microsecond": "us",
	"Millisecond": "ms",
	"Second":      "s",
	"Minute":      "m",
	"Hour":        "h",
}

// callsHook reports whether body calls the command's own hook, in whatever
// statement or wrapper: each generation of cmd.go has called its hooks a
// different way, and a manifest is rebuilt from all of them. Only that exact
// name counts: an author may call other helpers here.
func callsHook(body *dst.BlockStmt, hook, constructor string) bool {
	name, isCommand := strings.CutPrefix(constructor, "NewCmd")
	if !isCommand || body == nil {
		return false
	}

	found := false

	dst.Inspect(body, func(n dst.Node) bool {
		if call, ok := n.(*dst.CallExpr); ok {
			id, ok := call.Fun.(*dst.Ident)
			found = found || ok && id.Name == hook+name
		}

		return !found
	})

	return found
}

func (g *Generator) detectAssets(path string, f *dst.File, cmd *ManifestCommand) {
	cmdDir := filepath.Dir(path)
	if exists, _ := afero.DirExists(g.props.FS, filepath.Join(cmdDir, "assets")); exists {
		cmd.WithAssets = true

		return
	}

	for _, decl := range f.Decls {
		if gd, ok := decl.(*dst.GenDecl); ok && gd.Tok == token.VAR {
			for _, spec := range gd.Specs {
				if v, ok := spec.(*dst.ValueSpec); ok {
					for _, s := range v.Decs.Start.All() {
						if strings.Contains(s, "//go:embed assets/*") {
							cmd.WithAssets = true

							return
						}
					}
				}
			}
		}
	}
}

// detectMCPMarker recognises a setup.ExcludeFromMCP(cmd) / setup.IncludeInMCP(cmd)
// statement in the command constructor and records the corresponding mcp_enabled
// value on cmd, so the MCP-exposure decision round-trips through
// `regenerate manifest` (code → manifest). Returns true when call was a
// recognised marker. Generated code always references the package as "setup".
func detectMCPMarker(call *dst.CallExpr, cmd *ManifestCommand) bool {
	funcName, pkgAlias := getCallInfo(call)
	if pkgAlias != "setup" {
		return false
	}

	switch funcName {
	case "ExcludeFromMCP":
		excluded := false
		cmd.MCPEnabled = &excluded

		return true
	case "IncludeInMCP":
		exposed := true
		cmd.MCPEnabled = &exposed

		return true
	default:
		return false
	}
}

// detectFlagsHook recognises the call to the command's own Flags<Name> and
// records flags_hook, so the switch round-trips through `regenerate manifest`.
// Only that exact name counts: an author may call other helpers here.
func detectFlagsHook(call *dst.CallExpr, constructor string, cmd *ManifestCommand) bool {
	name, isCommand := strings.CutPrefix(constructor, "NewCmd")
	funcName, pkgAlias := getCallInfo(call)

	if !isCommand || pkgAlias != "" || funcName != "Flags"+name {
		return false
	}

	if _, isIdent := call.Fun.(*dst.Ident); !isIdent {
		return false
	}

	cmd.FlagsHook = true

	return true
}

// detectMCPHints recognises setup.AnnotateMCP(cmd, setup.MCPHints{...}) and
// records the block on cmd, so hints round-trip through `regenerate manifest`.
// Only the shape the template emits is read: string literal titles and
// new(true|false) hints.
func detectMCPHints(call *dst.CallExpr, cmd *ManifestCommand) bool {
	funcName, pkgAlias := getCallInfo(call)
	if pkgAlias != "setup" || funcName != "AnnotateMCP" || len(call.Args) != 2 {
		return false
	}

	lit, ok := call.Args[1].(*dst.CompositeLit)
	if !ok {
		return true
	}

	var hints setup.MCPHints

	for _, elt := range lit.Elts {
		if kv, ok := elt.(*dst.KeyValueExpr); ok {
			readMCPHintField(kv, &hints)
		}
	}

	cmd.MCPHints = ManifestMCPHintsFrom(hints)

	return true
}

// readMCPHintField records one Key: Value pair of a setup.MCPHints literal.
func readMCPHintField(kv *dst.KeyValueExpr, hints *setup.MCPHints) {
	key, ok := kv.Key.(*dst.Ident)
	if !ok {
		return
	}

	switch key.Name {
	case "Title":
		if s, ok := kv.Value.(*dst.BasicLit); ok && s.Kind == token.STRING {
			hints.Title, _ = strconv.Unquote(s.Value)
		}
	case "ReadOnly":
		hints.ReadOnly = new(boolPtrCallValue(kv.Value))
	case "Destructive":
		hints.Destructive = new(boolPtrCallValue(kv.Value))
	case "Idempotent":
		hints.Idempotent = new(boolPtrCallValue(kv.Value))
	case "OpenWorld":
		hints.OpenWorld = new(boolPtrCallValue(kv.Value))
	}
}

// detectInitializer sets cmd.WithInitializer when the init.go beside path is the
// one gtb generates for the command, whose name is the folder's.
func (g *Generator) detectInitializer(path string, cmd *ManifestCommand) {
	dir := filepath.Dir(path)

	cmd.WithInitializer = g.registersInitialiser(filepath.Join(dir, "init.go"), PascalCase(filepath.Base(dir)))
}

// detectConfigValidation sets cmd.WithConfigValidation if a config.go file
// exists in the same directory as path, indicating the command was generated
// with the Config Validation option.
func (g *Generator) detectConfigValidation(path string, cmd *ManifestCommand) {
	configPath := filepath.Join(filepath.Dir(path), "config.go")
	if exists, _ := afero.Exists(g.props.FS, configPath); exists {
		cmd.WithConfigValidation = true
	}
}

// extractConstants are the values the file's constants and variables are
// declared with, where the source alone gives one.
func extractConstants(f *dst.File) map[string]string {
	constants := make(map[string]string)

	for name, value := range declaredValues(f) {
		if val, ok := resolveConstantValue(value); ok {
			constants[name] = val
		}
	}

	maps.Copy(constants, extractTexts(f))

	return constants
}

// extractTexts are the constants and variables that certainly hold the text
// recorded here. extractConstants reads any call with one argument as a
// conversion, which a flag's default needs, so it can mistake a function's
// argument for its result.
func extractTexts(f *dst.File) map[string]string {
	texts, unread := make(map[string]string), declaredValues(f)

	// Go lets a constant use one declared after it, so go round until nothing new
	// can be read.
	for read := true; read; {
		read = false

		for name, value := range unread {
			if text, ok := resolveText(value, texts); ok {
				texts[name], read = text, true

				delete(unread, name)
			}
		}
	}

	return texts
}

// declaredValues are the file's top-level constants and variables that are given
// a value of their own.
func declaredValues(f *dst.File) map[string]dst.Expr {
	values := make(map[string]dst.Expr)

	for _, decl := range f.Decls {
		gd, ok := decl.(*dst.GenDecl)
		if !ok || (gd.Tok != token.CONST && gd.Tok != token.VAR) {
			continue
		}

		for _, spec := range gd.Specs {
			vs, ok := spec.(*dst.ValueSpec)
			if !ok {
				continue
			}

			for i, name := range vs.Names {
				if i < len(vs.Values) {
					values[name.Name] = vs.Values[i]
				}
			}
		}
	}

	return values
}

func resolveConstantValue(expr dst.Expr) (string, bool) {
	if lit, ok := expr.(*dst.BasicLit); ok {
		return unquoteLiteral(lit.Value), true
	}

	// Unwrap a conversion like int(0) or the nested int(int64(0)) the
	// generator's own templates emit, recursing to the inner literal
	// (keryx Bug 2 — a nested conversion was previously left unresolved,
	// silently dropping a non-zero code-constant flag default).
	if call, ok := expr.(*dst.CallExpr); ok {
		if len(call.Args) == 1 {
			return resolveConstantValue(call.Args[0])
		}
	}

	if binary, ok := expr.(*dst.BinaryExpr); ok {
		return evaluateTimeBinaryExpr(binary)
	}

	return "", false
}

func findTargetFunction(f *dst.File, funcName string) *dst.FuncDecl {
	for _, decl := range f.Decls {
		if fn, ok := decl.(*dst.FuncDecl); ok && fn.Name.Name == funcName {
			return fn
		}
	}

	return nil
}

func fallbackFindTargetFunction(f *dst.File) *dst.FuncDecl {
	for _, decl := range f.Decls {
		fn, ok := decl.(*dst.FuncDecl)
		if !ok {
			continue
		}

		if isCobraCommandConstructor(fn) {
			return fn
		}
	}

	return nil
}

func isCobraCommandConstructor(fn *dst.FuncDecl) bool {
	if fn.Type.Results == nil || len(fn.Type.Results.List) == 0 {
		return false
	}

	star, ok := fn.Type.Results.List[0].Type.(*dst.StarExpr)
	if !ok {
		return false
	}

	sel, ok := star.X.(*dst.SelectorExpr)
	if !ok {
		return false
	}

	xid, ok := sel.X.(*dst.Ident)

	return ok && xid.Name == "cobra" && sel.Sel.Name == "Command"
}

// callScope resolves a call in one command file to the package declaring it.
type callScope struct {
	byAlias map[string]string
	// dotFuncs are the functions a dot import supplies, which an unqualified
	// call names without saying where they come from.
	dotFuncs map[string]string
	pkgPath  string
}

func (g *Generator) newCallScope(f *dst.File, path string) *callScope {
	moduleName, _ := g.getModuleName() // Best effort
	relPath, _ := filepath.Rel(g.config.Path, filepath.Dir(path))

	scope := &callScope{byAlias: make(map[string]string), pkgPath: filepath.Join(moduleName, relPath)}

	var dots []string

	for _, imp := range f.Imports {
		importPath := strings.Trim(imp.Path.Value, "\"")

		switch {
		case imp.Name == nil:
			alias := importPath[strings.LastIndex(importPath, "/")+1:]
			scope.byAlias[strings.NewReplacer("-", "_", ".", "_").Replace(alias)] = importPath
		case imp.Name.Name == ".":
			dots = append(dots, importPath)
		case imp.Name.Name != "_":
			scope.byAlias[imp.Name.Name] = importPath
		}
	}

	if len(dots) > 0 && moduleName != "" {
		scope.dotFuncs = g.dotImportedFuncs(moduleName, dots)
	}

	return scope
}

// dotImportedFuncs maps each function a dot import from this module declares to
// its package. Go refuses a name both the importing package and a dot import
// declare, so any other unqualified call is to the package's own function.
func (g *Generator) dotImportedFuncs(moduleName string, dots []string) map[string]string {
	funcs := make(map[string]string)

	for _, importPath := range dots {
		rel, inModule := strings.CutPrefix(importPath, moduleName+"/")
		if !inModule {
			continue
		}

		for name := range g.packageFuncs(filepath.Join(g.config.Path, rel)) {
			funcs[name] = importPath
		}
	}

	return funcs
}

// packageFuncs are the top-level functions the Go files in dir declare, tests
// left out.
func (g *Generator) packageFuncs(dir string) map[string]bool {
	funcs := make(map[string]bool)

	entries, err := afero.ReadDir(g.props.FS, dir)
	if err != nil {
		return funcs
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}

		for _, name := range g.fileFuncs(filepath.Join(dir, entry.Name())) {
			funcs[name] = true
		}
	}

	return funcs
}

// fileFuncs are the top-level functions a Go file declares. A file that cannot
// be read or parsed declares none.
func (g *Generator) fileFuncs(path string) []string {
	src, err := afero.ReadFile(g.props.FS, path)
	if err != nil {
		return nil
	}

	f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}

	var names []string

	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
			names = append(names, fn.Name.Name)
		}
	}

	return names
}

// qualify names the function a call reaches as <package path>.<func>.
func (s *callScope) qualify(funcName, pkgAlias string) string {
	if pkgAlias == "" {
		if pkgPath, ok := s.dotFuncs[funcName]; ok {
			return pkgPath + "." + funcName
		}

		return s.pkgPath + "." + funcName
	}

	if pkgPath, ok := s.byAlias[pkgAlias]; ok {
		return pkgPath + "." + funcName
	}

	return pkgAlias + "." + funcName
}

// innerStatements are the statements a compound statement holds, its init
// statement first. A function literal's body is not among them, since it runs
// later, if at all.
func innerStatements(stmt dst.Stmt) ([]dst.Stmt, bool) {
	if init, body, ok := withInit(stmt); ok {
		return append([]dst.Stmt{init}, body...), true
	}

	switch s := stmt.(type) {
	case *dst.BlockStmt:
		return s.List, true
	case *dst.LabeledStmt:
		return []dst.Stmt{s.Stmt}, true
	case *dst.RangeStmt:
		return s.Body.List, true
	case *dst.SelectStmt:
		return s.Body.List, true
	case *dst.CaseClause:
		return s.Body, true
	}

	return nil, false
}

// withInit splits a statement that can open with an init or comm statement
// from the statements it then holds. An if's body and else are blocks of their
// own beneath the init, so neither sees what the other declares.
func withInit(stmt dst.Stmt) (dst.Stmt, []dst.Stmt, bool) {
	switch s := stmt.(type) {
	case *dst.IfStmt:
		return s.Init, []dst.Stmt{s.Body, s.Else}, true
	case *dst.ForStmt:
		return s.Init, s.Body.List, true
	case *dst.SwitchStmt:
		return s.Init, s.Body.List, true
	case *dst.TypeSwitchStmt:
		return s.Init, s.Body.List, true
	case *dst.CommClause:
		return s.Comm, s.Body, true
	}

	return nil, nil, false
}

func (g *Generator) processCommandBody(f *dst.File, targetFunc *dst.FuncDecl, cmd *ManifestCommand, path string, scope *callScope) []string {
	var subcommandFuncs []string

	vars := commandVariables(targetFunc, scope)
	constructor := targetFunc.Name.Name
	constants, texts := extractConstants(f), extractTexts(f)

	for _, stmt := range targetFunc.Body.List {
		if inner, compound := innerStatements(stmt); compound {
			g.followNestedRegistrations(inner, scope, vars, &subcommandFuncs)

			continue
		}

		var exprs []dst.Expr

		switch s := stmt.(type) {
		case *dst.AssignStmt:
			exprs = g.readValues(s.Rhs, constructor, cmd, texts)
		case *dst.ExprStmt:
			exprs = append(exprs, s.X)
		case *dst.DeclStmt:
			for _, vs := range varSpecs(s) {
				exprs = append(exprs, g.readValues(vs.Values, constructor, cmd, texts)...)
			}
		case *dst.ReturnStmt:
			exprs = g.readValues(s.Results, constructor, cmd, texts)
		}

		for _, expr := range exprs {
			g.classifyBodyExpr(expr, constructor, cmd, constants, path, scope, vars, &subcommandFuncs)
		}
	}

	return subcommandFuncs
}

// followNestedRegistrations follows the registrations made inside a block of
// the constructor, so one made conditionally is not lost. It reads nothing else
// there: a branch's return or flag does not describe the command every run
// builds.
func (g *Generator) followNestedRegistrations(stmts []dst.Stmt, scope *callScope, vars commandVars, subcommandFuncs *[]string) {
	for _, stmt := range stmts {
		if inner, compound := innerStatements(stmt); compound {
			g.followNestedRegistrations(inner, scope, vars, subcommandFuncs)

			continue
		}

		if s, ok := stmt.(*dst.ExprStmt); ok {
			if call, ok := s.X.(*dst.CallExpr); ok && registers(call) {
				g.extractAddCommand(call, scope, vars, subcommandFuncs)
			}
		}
	}
}

// registers reports a cobra parent.AddCommand or setup.Command parent.Register call.
func registers(call *dst.CallExpr) bool {
	sel, ok := call.Fun.(*dst.SelectorExpr)

	return ok && (sel.Sel.Name == "AddCommand" || sel.Sel.Name == "Register")
}

// classifyBodyExpr inspects a single statement expression from the command
// constructor and routes it: an MCP-exposure marker records the decision, a
// flag call appends a flag, and anything else is handed to subcommand/metadata
// extraction. Non-call expressions are ignored.
func (g *Generator) classifyBodyExpr(expr dst.Expr, constructor string, cmd *ManifestCommand, constants map[string]string, path string, scope *callScope, vars commandVars, subcommandFuncs *[]string) {
	call, ok := expr.(*dst.CallExpr)
	if !ok {
		return
	}

	// A setup.ExcludeFromMCP / IncludeInMCP marker is neither a flag nor a
	// subcommand; record the exposure decision and move on.
	if detectMCPMarker(call, cmd) || detectMCPHints(call, cmd) {
		return
	}

	if detectFlagsHook(call, constructor, cmd) {
		return
	}

	if flag, ok := g.extractFlagFromCall(call, constants, path); ok {
		cmd.Flags = append(cmd.Flags, *flag)

		return
	}

	g.extractSubcommandOrMeta(call, cmd, scope, vars, subcommandFuncs)
}

func (g *Generator) readValues(values []dst.Expr, constructor string, cmd *ManifestCommand, texts map[string]string) []dst.Expr {
	for _, value := range values {
		g.extractFromCobraLiteral(value, constructor, cmd, texts)
	}

	return values
}

func assignedNames(s *dst.AssignStmt) []string {
	var names []string

	for _, lhs := range s.Lhs {
		if id, ok := lhs.(*dst.Ident); ok {
			names = append(names, id.Name)
		}
	}

	return names
}

// varSpecs are the specs of a var declaration, and none of any other.
func varSpecs(s *dst.DeclStmt) []*dst.ValueSpec {
	gd, ok := s.Decl.(*dst.GenDecl)
	if !ok || gd.Tok != token.VAR {
		return nil
	}

	var specs []*dst.ValueSpec

	for _, spec := range gd.Specs {
		if vs, ok := spec.(*dst.ValueSpec); ok {
			specs = append(specs, vs)
		}
	}

	return specs
}

func identNames(ids []*dst.Ident) []string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, id.Name)
	}

	return names
}

// commandVars are the variables of a constructor a registration may name.
type commandVars struct {
	// held maps a variable standing for one subcommand to its constructor.
	held map[string]string
	// own is the variable holding the command the constructor returns, or ""
	// when it returns no variable.
	own string
	// builds are the calls that make the command the constructor returns: the
	// one bound to own, or the one returned.
	builds map[*dst.CallExpr]bool
}

// commandVariables finds the variables a registration may name. Only a
// variable bound once in the whole function, to a call, is one: any other
// binding, or taking its address, would make what it holds depend on the run,
// which a manifest cannot record. A registration of anything else is left
// unlinked, and the scan refuses an unlinked command that is imported.
func commandVariables(fn *dst.FuncDecl, scope *callScope) commandVars {
	b := &bindings{count: map[string]int{}, held: map[string]string{}, scope: scope}

	for _, fields := range []*dst.FieldList{fn.Recv, fn.Type.Params, fn.Type.Results} {
		b.declare(fields)
	}

	dst.Inspect(fn.Body, b.visit)

	for name := range b.held {
		if b.count[name] != 1 {
			delete(b.held, name)
		}
	}

	own := returnedVariable(fn)
	if own != "" && b.count[own] > 1 {
		// Rebound, the name may stand for another command where it registers.
		own = rebound
	}

	return commandVars{held: b.held, own: own, builds: ownCalls(fn.Body.List, own)}
}

// declare counts the names a receiver, parameter or result list binds.
func (b *bindings) declare(fields *dst.FieldList) {
	if fields == nil {
		return
	}

	for _, field := range fields.List {
		for _, name := range field.Names {
			b.count[name.Name]++
		}
	}
}

// bindings counts how often a function binds each name, and which call each
// name was assigned.
type bindings struct {
	count map[string]int
	held  map[string]string
	scope *callScope
}

func (b *bindings) bind(names []string, values []dst.Expr) {
	for _, name := range names {
		b.count[name]++
	}

	for name, call := range pairCalls(names, values) {
		if funcName, pkgAlias := getCallInfo(call); funcName != "" {
			b.held[name] = b.scope.qualify(funcName, pkgAlias)
		}
	}
}

func (b *bindings) visit(n dst.Node) bool {
	switch s := n.(type) {
	case *dst.AssignStmt:
		b.bind(assignedNames(s), s.Rhs)
	case *dst.ValueSpec:
		b.bind(identNames(s.Names), s.Values)
	case *dst.RangeStmt:
		b.bind(assignedNames(&dst.AssignStmt{Lhs: []dst.Expr{s.Key, s.Value}}), nil)
	case *dst.UnaryExpr:
		// Through its address a variable can be given anything, anywhere.
		if id, ok := s.X.(*dst.Ident); ok && s.Op == token.AND {
			b.bind([]string{id.Name, id.Name}, nil)
		}
	}

	return true
}

// rebound stands in for a returned variable bound more than once, so no
// registration's receiver matches it.
const rebound = "-"

// ownReceiver reports whether a registration on the variable named receiver
// adds to the command the constructor returns.
func (v commandVars) ownReceiver(receiver string) bool {
	return v.own != "" && receiver == v.own
}

// ownCalls are the top-level calls whose result is the constructor's own
// command, bound to the returned variable or returned directly.
func ownCalls(stmts []dst.Stmt, own string) map[*dst.CallExpr]bool {
	calls := map[*dst.CallExpr]bool{}

	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *dst.AssignStmt:
			if call := pairCalls(assignedNames(s), s.Rhs)[own]; call != nil {
				calls[call] = true
			}
		case *dst.DeclStmt:
			for _, vs := range varSpecs(s) {
				if call := pairCalls(specNames(vs), vs.Values)[own]; call != nil {
					calls[call] = true
				}
			}
		case *dst.ReturnStmt:
			if len(s.Results) > 0 {
				if call, ok := s.Results[0].(*dst.CallExpr); ok {
					calls[call] = true
				}
			}
		}
	}

	return calls
}

// specNames are the names a var spec declares.
func specNames(vs *dst.ValueSpec) []string {
	names := make([]string, 0, len(vs.Names))
	for _, name := range vs.Names {
		names = append(names, name.Name)
	}

	return names
}

// returnedVariable is the variable holding the command the constructor
// returns first, as return cmd, return cmd.Command, a generated root's
// return rootCmd, p, nil, or a helper handed it, as
// return setup.ExcludeFromMCP(cmd). It is "" when no single variable is.
func returnedVariable(fn *dst.FuncDecl) string {
	for _, stmt := range fn.Body.List {
		if ret, ok := stmt.(*dst.ReturnStmt); ok && len(ret.Results) > 0 {
			names := returnedNames(ret.Results[0])
			if len(names) != 1 {
				return ""
			}

			return names[0]
		}
	}

	return ""
}

// returnedNames are the distinct variables an expression returns, itself or
// as an argument to the calls it is wrapped in.
func returnedNames(expr dst.Expr) []string {
	if name := commandIdent(expr); name != "" {
		return []string{name}
	}

	call, ok := expr.(*dst.CallExpr)
	if !ok {
		return nil
	}

	var names []string

	for _, arg := range call.Args {
		for _, name := range returnedNames(arg) {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}

	return names
}

// commandIdent is the variable an expression names as a command, as cmd or
// the cobra command it embeds, cmd.Command, or "". A field such as s.kid is
// another value, so it names none.
func commandIdent(expr dst.Expr) string {
	switch e := expr.(type) {
	case *dst.Ident:
		return e.Name
	case *dst.SelectorExpr:
		if id, ok := e.X.(*dst.Ident); ok && e.Sel.Name == "Command" {
			return id.Name
		}
	}

	return ""
}

// pairCalls pairs names with the calls assigned them, in order. A call
// assigned several names, as in k, err := f(), is paired with none of them.
func pairCalls(names []string, values []dst.Expr) map[string]*dst.CallExpr {
	paired := map[string]*dst.CallExpr{}

	if len(values) != len(names) {
		return paired
	}

	for i, name := range names {
		if call, ok := values[i].(*dst.CallExpr); ok {
			paired[name] = call
		}
	}

	return paired
}

func getCallInfo(call *dst.CallExpr) (string, string) {
	if id, ok := call.Fun.(*dst.Ident); ok {
		return id.Name, ""
	} else if sel, ok := call.Fun.(*dst.SelectorExpr); ok {
		if x, ok := sel.X.(*dst.Ident); ok {
			return sel.Sel.Name, x.Name
		}

		return sel.Sel.Name, ""
	}

	return "", ""
}

// extractChildArguments follows the generated root's
// gtbRoot.NewCmdRoot(p, child.NewCmdX(p), ...), which registers its NewCmd*
// arguments on the command it builds. They are this constructor's only when
// that command is.
func extractChildArguments(call *dst.CallExpr, scope *callScope, vars commandVars, subcommandFuncs *[]string) {
	if !vars.builds[call] {
		return
	}

	for _, subCall := range childCalls(call.Args[1:]) {
		subName, subPkgAlias := getCallInfo(subCall)
		if strings.HasPrefix(subName, "NewCmd") {
			*subcommandFuncs = append(*subcommandFuncs, scope.qualify(subName, subPkgAlias))
		}
	}
}

// childCalls are the calls among a root's child arguments, including those in
// the generated adapter form append([]*setup.Command{...}, external...)...,
// whose spread is the adapter's and not a command of the tool.
func childCalls(args []dst.Expr) []*dst.CallExpr {
	var calls []*dst.CallExpr

	for _, arg := range args {
		switch e := arg.(type) {
		case *dst.CallExpr:
			if fn, ok := e.Fun.(*dst.Ident); ok && fn.Name == "append" {
				calls = append(calls, childCalls(e.Args)...)

				continue
			}

			calls = append(calls, e)
		case *dst.CompositeLit:
			calls = append(calls, childCalls(e.Elts)...)
		}
	}

	return calls
}

func (g *Generator) extractSubcommandOrMeta(call *dst.CallExpr, cmd *ManifestCommand, scope *callScope, vars commandVars, subcommandFuncs *[]string) {
	sel, ok := call.Fun.(*dst.SelectorExpr)
	if !ok {
		return
	}

	target := sel.Sel.Name

	switch target {
	// cobra's parent.AddCommand(child...) and the GTB setup.Command wrapper's
	// parent.Register(child...) both register subcommands. The wrapper is what
	// real generated parents use (for middleware), so the scanner must treat
	// Register identically — otherwise Register-wired children look orphaned and
	// are dropped from the rebuilt manifest. Mirrors the insertion side in
	// ast.go, which already handles both verbs.
	case "AddCommand", "Register":
		g.extractAddCommand(call, scope, vars, subcommandFuncs)

		return
	case "MarkFlagsMutuallyExclusive":
		g.extractMarkFlagsMutuallyExclusive(call, cmd)

		return
	case "MarkFlagsRequiredTogether":
		g.extractMarkFlagsRequiredTogether(call, cmd)

		return
	}

	if strings.HasPrefix(target, "NewCmd") && len(call.Args) > 1 {
		extractChildArguments(call, scope, vars, subcommandFuncs)

		return
	}

	// Handle MarkFlagRequired etc.
	g.extractMarkRequiredOrHidden(call, cmd, target)
}

// extractAddCommand follows a registration to the constructors it registers.
// One on another command than the one the constructor returns adds to that
// command, so it is not followed. Without a single returned variable no
// receiver is known to be the constructor's own, so none is followed.
func (g *Generator) extractAddCommand(call *dst.CallExpr, scope *callScope, vars commandVars, subcommandFuncs *[]string) {
	if sel, ok := call.Fun.(*dst.SelectorExpr); ok && !vars.ownReceiver(commandIdent(sel.X)) {
		return
	}

	for _, arg := range call.Args {
		if subCall, ok := arg.(*dst.CallExpr); ok {
			subName, subPkgAlias := getCallInfo(subCall)
			if subName != "" {
				*subcommandFuncs = append(*subcommandFuncs, scope.qualify(subName, subPkgAlias))
			}
		} else if subIdent, ok := arg.(*dst.Ident); ok {
			if constructor, ok := vars.held[subIdent.Name]; ok {
				*subcommandFuncs = append(*subcommandFuncs, constructor)
			}
		}
	}
}

func (g *Generator) extractMarkFlagsMutuallyExclusive(call *dst.CallExpr, cmd *ManifestCommand) {
	var group []string

	for _, arg := range call.Args {
		if lit, ok := arg.(*dst.BasicLit); ok {
			group = append(group, unquoteLiteral(lit.Value))
		}
	}

	if len(group) > 0 {
		cmd.MutuallyExclusive = append(cmd.MutuallyExclusive, group)
	}
}

func (g *Generator) extractMarkFlagsRequiredTogether(call *dst.CallExpr, cmd *ManifestCommand) {
	var group []string

	for _, arg := range call.Args {
		if lit, ok := arg.(*dst.BasicLit); ok {
			group = append(group, unquoteLiteral(lit.Value))
		}
	}

	if len(group) > 0 {
		cmd.RequiredTogether = append(cmd.RequiredTogether, group)
	}
}

func (g *Generator) extractMarkRequiredOrHidden(call *dst.CallExpr, cmd *ManifestCommand, target string) {
	if target == "MarkFlagRequired" || target == "MarkPersistentFlagRequired" {
		g.markFlagRequired(call, cmd)

		return
	}

	if target == "MarkFlagHidden" {
		g.markFlagHidden(call, cmd)

		return
	}

	g.markFlagRequiredOrHiddenComplex(call, cmd, target)
}

func (g *Generator) markFlagHidden(call *dst.CallExpr, cmd *ManifestCommand) {
	if len(call.Args) == 0 {
		return
	}

	lit, ok := call.Args[0].(*dst.BasicLit)
	if !ok {
		return
	}

	flagName := unquoteLiteral(lit.Value)
	for i := range cmd.Flags {
		if cmd.Flags[i].Name == flagName {
			cmd.Flags[i].Hidden = true
		}
	}
}

func (g *Generator) markFlagRequired(call *dst.CallExpr, cmd *ManifestCommand) {
	if len(call.Args) == 0 {
		return
	}

	lit, ok := call.Args[0].(*dst.BasicLit)
	if !ok {
		return
	}

	flagName := unquoteLiteral(lit.Value)
	for i := range cmd.Flags {
		if cmd.Flags[i].Name == flagName {
			cmd.Flags[i].Required = true
		}
	}
}

func (g *Generator) markFlagRequiredOrHiddenComplex(call *dst.CallExpr, cmd *ManifestCommand, target string) {
	sel, ok := call.Fun.(*dst.SelectorExpr)
	if !ok {
		return
	}

	subCall, ok := sel.X.(*dst.CallExpr)
	if !ok {
		return
	}

	subSel, ok := subCall.Fun.(*dst.SelectorExpr)
	if !ok || (subSel.Sel.Name != "Flags" && subSel.Sel.Name != "PersistentFlags") {
		return
	}

	if len(call.Args) == 0 {
		return
	}

	lit, ok := call.Args[0].(*dst.BasicLit)
	if !ok {
		return
	}

	flagName := unquoteLiteral(lit.Value)
	g.updateFlagStatus(cmd, flagName, target)
}

func (g *Generator) updateFlagStatus(cmd *ManifestCommand, flagName, target string) {
	for i := range cmd.Flags {
		if cmd.Flags[i].Name == flagName {
			if target == "MarkHidden" {
				cmd.Flags[i].Hidden = true
			} else {
				cmd.Flags[i].Required = true
			}
		}
	}
}

func (g *Generator) parseFlagArgs(call *dst.CallExpr, flag *ManifestFlag, name string, constants map[string]string, cmdPath string) (*ManifestFlag, bool) {
	isVar := strings.Contains(name, "Var")
	isP := strings.HasSuffix(name, "P")

	baseIdx := 0
	if isVar {
		baseIdx = 1
	}

	if len(call.Args) <= baseIdx {
		return nil, false
	}

	flag.Name, _ = resolveStringValue(call.Args[baseIdx], constants)

	g.parseFlagExtras(call, flag, baseIdx, isP, constants, cmdPath)

	// Description is usually at the end
	if len(call.Args) > 0 {
		desc, _ := resolveStringValue(call.Args[len(call.Args)-1], constants)
		flag.Description = MultilineString(desc)
	}

	typeName := strings.TrimSuffix(name, "VarP")
	typeName = strings.TrimSuffix(typeName, "Var")
	typeName = strings.TrimSuffix(typeName, "P")
	flag.Type = strings.ToLower(typeName)

	return flag, true
}

func (g *Generator) parseFlagExtras(call *dst.CallExpr, flag *ManifestFlag, baseIdx int, isP bool, constants map[string]string, cmdPath string) {
	if isP {
		if len(call.Args) > baseIdx+1 {
			flag.Shorthand, _ = resolveStringValue(call.Args[baseIdx+1], constants)
		}

		if len(call.Args) > baseIdx+2 {
			g.resolveFlagDefault(call.Args[baseIdx+2], flag, constants, cmdPath)
		}

		return
	}

	if len(call.Args) > baseIdx+1 {
		g.resolveFlagDefault(call.Args[baseIdx+1], flag, constants, cmdPath)
	}
}

// resolveFlagDefault sets flag.Default from a default-value argument. When the
// value is an unresolved identifier (e.g. a const the scanner can't evaluate,
// as legacy generators emitted), it warns and leaves the default unset rather
// than persisting the identifier — writing it back would make a later
// regenerate project round-trip the identifier as code instead of the literal
// (keryx v0.19.1 BUG 2).
func (g *Generator) resolveFlagDefault(expr dst.Expr, flag *ManifestFlag, constants map[string]string, cmdPath string) {
	raw, resolved := resolveStringValue(expr, constants)
	if resolved {
		flag.Default = raw

		return
	}

	g.props.Logger.Warn(fmt.Sprintf("Could not resolve default value for flag '%s' in '%s' (value: %s); leaving default unset", flag.Name, cmdPath, raw))
	flag.Warning = "WARNING: could not resolve default value: " + raw
}

// extractProjectProperties parses pkg/cmd/root/cmd.go and extracts project-level
// metadata (name, description, release source, features) from the &props.Props{Tool: ...}
// composite literal inside the NewCmdRoot constructor.
func (g *Generator) extractProjectProperties(rootCmdPath string) (*ManifestProperties, *ManifestReleaseSource, error) {
	src, err := afero.ReadFile(g.props.FS, rootCmdPath)
	if err != nil {
		return nil, nil, err
	}

	f, err := decorator.Parse(src)
	if err != nil {
		return nil, nil, err
	}

	targetFunc := findFuncDecl(f, "NewCmdRoot")
	if targetFunc == nil {
		return nil, nil, errors.New("NewCmdRoot not found in root cmd.go")
	}

	return findPropsLiteralInFunc(targetFunc)
}

// findFuncDecl returns the first function declaration with the given name, or nil.
func findFuncDecl(f *dst.File, name string) *dst.FuncDecl {
	for _, decl := range f.Decls {
		if fn, ok := decl.(*dst.FuncDecl); ok && fn.Name.Name == name {
			return fn
		}
	}

	return nil
}

// findPropsLiteralInFunc walks assignment statements in fn looking for the
// tool's properties: a props.Tool{...} composite literal (the shape the
// skeleton emits since spec 0199 D4, feeding props.New) or a &props.Props{...}
// literal with a Tool field (the shape before it), and extracts project
// properties from whichever it finds.
func findPropsLiteralInFunc(fn *dst.FuncDecl) (*ManifestProperties, *ManifestReleaseSource, error) {
	for _, stmt := range fn.Body.List {
		assign, ok := stmt.(*dst.AssignStmt)
		if !ok {
			continue
		}

		for _, rhs := range assign.Rhs {
			if comp, ok := rhs.(*dst.CompositeLit); ok && isTypeName(comp.Type, "Tool") {
				return extractFromToolLiteral(comp)
			}

			mp, rs, err := tryExtractPropsLiteral(rhs)
			if err == nil && mp != nil {
				return mp, rs, nil
			}
		}
	}

	return nil, nil, errors.New("props.Tool literal not found in NewCmdRoot")
}

// tryExtractPropsLiteral attempts to pull ManifestProperties and ManifestReleaseSource
// from a &props.Props{...} composite literal expression.
func tryExtractPropsLiteral(expr dst.Expr) (*ManifestProperties, *ManifestReleaseSource, error) {
	unary, ok := expr.(*dst.UnaryExpr)
	if !ok {
		return nil, nil, errors.New("not a unary expr")
	}

	comp, ok := unary.X.(*dst.CompositeLit)
	if !ok {
		return nil, nil, errors.New("not a composite lit")
	}

	if !isTypeName(comp.Type, "Props") {
		return nil, nil, errors.New("not Props")
	}

	for _, elt := range comp.Elts {
		kv, ok := elt.(*dst.KeyValueExpr)
		if !ok {
			continue
		}

		key, ok := kv.Key.(*dst.Ident)
		if !ok || key.Name != "Tool" {
			continue
		}

		toolComp, ok := kv.Value.(*dst.CompositeLit)
		if !ok {
			return nil, nil, errors.New("Tool value is not a composite lit")
		}

		return extractFromToolLiteral(toolComp)
	}

	return nil, nil, errors.New("Tool field not found in Props literal")
}

func extractFromToolLiteral(comp *dst.CompositeLit) (*ManifestProperties, *ManifestReleaseSource, error) {
	mp := &ManifestProperties{}
	rs := &ManifestReleaseSource{}

	for _, elt := range comp.Elts {
		kv, ok := elt.(*dst.KeyValueExpr)
		if !ok {
			continue
		}

		key, ok := kv.Key.(*dst.Ident)
		if !ok {
			continue
		}

		applyToolField(mp, rs, key.Name, kv.Value)
	}

	return mp, rs, nil
}

func applyToolField(mp *ManifestProperties, rs *ManifestReleaseSource, fieldName string, value dst.Expr) {
	switch fieldName {
	case "Name":
		if v, ok := stringLitValue(value); ok {
			mp.Name = v
		}
	case "Description":
		if v, ok := stringLitValue(value); ok {
			mp.Description = MultilineString(v)
		}
	case "Features":
		mp.Features = extractFeaturesFromSetFeatures(value)
	case "ReleaseSource":
		if inner, ok := value.(*dst.CompositeLit); ok {
			extractReleaseSourceLiteral(inner, rs)
		}
	default:
		// Every other field the renderer emits into the Tool literal
		// (EnvPrefix, UpdatePolicy, UpdateCheckInterval, Help, Telemetry,
		// Bootstrap) is recovered here so a from-scratch rebuild reproduces it.
		applyLiteralToolField(mp, fieldName, value)
	}
}

func extractReleaseSourceLiteral(comp *dst.CompositeLit, rs *ManifestReleaseSource) {
	for _, elt := range comp.Elts {
		kv, ok := elt.(*dst.KeyValueExpr)
		if !ok {
			continue
		}

		key, ok := kv.Key.(*dst.Ident)
		if !ok {
			continue
		}

		v, ok := stringLitValue(kv.Value)
		if !ok {
			continue
		}

		switch key.Name {
		case "Type":
			rs.Type = v
		case "Host":
			rs.Host = v
		case "Owner":
			rs.Owner = v
		case "Repo":
			rs.Repo = v
		}
	}
}

// extractFeaturesFromSetFeatures parses props.SetFeatures(props.Enable/Disable(...), ...)
// and returns a ManifestFeature slice. It seeds each feature at its default-enabled
// state and applies each Enable/Disable mutation found in the call arguments.
//
// The feature order, the seed defaults, and the constant-token->name map are all
// derived from the catalogue (templates.Catalogue) shared with
// the SetFeatures renderer — so this scanner recovers every built-in feature and
// stays complete as features are added. (It previously hardcoded only
// init/update/mcp/docs, silently dropping every other feature on a from-scratch
// manifest rebuild.)
func extractFeaturesFromSetFeatures(expr dst.Expr) []ManifestFeature {
	catalogue := templates.Catalogue()
	enabled := make(map[string]bool, len(catalogue))
	defaults := make(map[string]bool, len(catalogue))
	constToFeature := make(map[string]string, len(catalogue))
	order := make([]string, 0, len(catalogue))

	for _, d := range catalogue {
		// A link kind is toggled by its file, not by SetFeatures; the recover
		// path reads its artefact instead.
		if d.Kind == props.KindLink {
			continue
		}

		name := string(d.ID)
		enabled[name] = d.Default
		defaults[name] = d.Default
		constToFeature[d.ConstName] = name
		order = append(order, name)
	}

	if call, ok := expr.(*dst.CallExpr); ok {
		for _, arg := range call.Args {
			applyFeatureMutation(arg, constToFeature, enabled)
		}
	}

	// Emit the delta only: an entry is kept solely when a feature's resolved
	// state differs from its framework default, matching how the enable/disable
	// path normalises the manifest (upsertOrClearFeature). Features at their
	// default are inferred at read time (featureEnabledIn), so they carry no
	// entry — keeping the manifest and the rendered SetFeatures wiring minimal.
	features := make([]ManifestFeature, 0, len(order))
	for _, name := range order {
		if enabled[name] != defaults[name] {
			features = append(features, ManifestFeature{Name: name, Enabled: enabled[name]})
		}
	}

	return features
}

// applyFeatureMutation inspects a single argument to props.SetFeatures and,
// if it is an Enable/Disable call, updates the enabled map accordingly.
func applyFeatureMutation(arg dst.Expr, constToFeature map[string]string, enabled map[string]bool) {
	mutCall, ok := arg.(*dst.CallExpr)
	if !ok {
		return
	}

	sel, ok := mutCall.Fun.(*dst.SelectorExpr)
	if !ok {
		return
	}

	action := sel.Sel.Name
	if action != "Enable" && action != "Disable" {
		return
	}

	if len(mutCall.Args) == 0 {
		return
	}

	var constName string

	switch a := mutCall.Args[0].(type) {
	case *dst.SelectorExpr:
		constName = a.Sel.Name
	case *dst.Ident:
		constName = a.Name
	}

	if feat, ok := constToFeature[constName]; ok {
		enabled[feat] = action == "Enable"
	}
}

// isTypeName reports whether expr refers to the given simple type name,
// matching both bare identifiers (Props) and selector expressions (props.Props).
func isTypeName(expr dst.Expr, name string) bool {
	if id, ok := expr.(*dst.Ident); ok {
		return id.Name == name
	}

	if sel, ok := expr.(*dst.SelectorExpr); ok {
		return sel.Sel.Name == name
	}

	return false
}

// stringLitValue extracts the unquoted value from a basic string literal node.
func stringLitValue(expr dst.Expr) (string, bool) {
	lit, ok := expr.(*dst.BasicLit)
	if !ok {
		return "", false
	}

	return unquoteLiteral(lit.Value), true
}
