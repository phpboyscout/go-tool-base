package feature_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

func constValue(t *testing.T, spec scaffold.Spec, name string) any {
	t.Helper()

	for _, c := range spec.Consts {
		if c.Name == name {
			return c.Value
		}
	}

	t.Fatalf("no constant %s", name)

	return nil
}

func TestDescriptor_IsAnOptInLinkOnOnceLinked(t *testing.T) {
	t.Parallel()

	d := feature.Feature{}.Descriptor()
	assert.True(t, d.OptIn, "a project hosts plugins only when its author asks (spec 0223 D9)")
	assert.True(t, d.Default, "a linked host is on")
	assert.False(t, d.GeneratedByDefault())
}

// Spec 0223 D58 and D68: verification on and the embedded key by default,
// both fixed as constants of the generated root.
func TestSpec_DefaultsVerifyAgainstTheEmbeddedKey(t *testing.T) {
	t.Parallel()

	f := feature.Feature{}

	spec, err := f.Spec(nil)
	require.NoError(t, err)
	require.NoError(t, spec.Validate())

	assert.Equal(t, false, constValue(t, spec, "pluginsUnverified"))
	assert.Equal(t, "embedded", constValue(t, spec, "pluginKeySource"))
	assert.ElementsMatch(t, []string{"plugin", "plugins"}, spec.Commands)

	require.Len(t, spec.ToolFields, 1)
	tf := spec.ToolFields[0]
	assert.Equal(t, "Plugins", tf.Field)
	assert.Equal(t, "PluginHostConfig", tf.Type)

	byName := map[string]scaffold.FieldValue{}
	for _, v := range tf.Values {
		byName[v.Name] = v
	}

	assert.Equal(t, "pluginsUnverified", byName["Unverified"].Const)
	assert.Equal(t, "pluginKeySource", byName["KeySource"].Const)
	assert.Equal(t, &scaffold.Call{Package: "internal/trustkeys", Func: "PluginKeys"}, byName["Keys"].Call)
	assert.Equal(t, &scaffold.Call{Package: "internal/trustkeys", Func: "PluginPartners"}, byName["Partners"].Call)
	assert.NotContains(t, byName, "KeyEmail", "the host reads the address from the key (spec 0227 OQ2)")

	// Spec 0223 D74 and D75: the root always wires the revocation list and
	// the keys site, which are empty until gtb enable plugins writes them.
	assert.Equal(t, &scaffold.Call{Package: "internal/trustkeys", Func: "PluginRevocationList"}, byName["RevocationList"].Call)
	assert.Equal(t, &scaffold.Call{Package: "internal/trustkeys", Func: "PluginRevocationListSignature"}, byName["RevocationListSignature"].Call)
	assert.Equal(t, &scaffold.Call{Package: "internal/trustkeys", Func: "PluginRevocationListURL"}, byName["RevocationListURL"].Call)
}

func TestSpec_CarriesTheChosenOptions(t *testing.T) {
	t.Parallel()

	spec, err := feature.Feature{}.Spec(map[string]string{"verification": "off", "key-source": "both"})
	require.NoError(t, err)

	assert.Equal(t, true, constValue(t, spec, "pluginsUnverified"))
	assert.Equal(t, "both", constValue(t, spec, "pluginKeySource"))
}

func TestSpec_RefusesAValueOutsideTheChoices(t *testing.T) {
	t.Parallel()

	_, err := feature.Feature{}.Spec(map[string]string{"key-source": "dns"})
	require.ErrorIs(t, err, scaffold.ErrBadValue)

	_, err = feature.Feature{}.Spec(map[string]string{"email": "a@example.test"})
	assert.ErrorIs(t, err, scaffold.ErrUnknownOption)
}

// The plugin key accessor is Go the generator writes verbatim, so it must at
// least parse, and the key directories must exist for its embed to compile.
func TestSpec_WritesTheTrustKeysPluginFiles(t *testing.T) {
	t.Parallel()

	spec, err := feature.Feature{}.Spec(nil)
	require.NoError(t, err)

	files, err := spec.RenderFiles(scaffold.Vars{Name: "tool", ModulePath: "example.test/tool"})
	require.NoError(t, err)

	paths := map[string][]byte{}
	for _, f := range files {
		paths[f.Path] = f.Body
	}

	require.Contains(t, paths, "internal/trustkeys/plugins.go")
	assert.Contains(t, paths, feature.TrustKeysDir+"/.gitkeep")
	assert.Contains(t, paths, feature.TrustKeysDir+"/partners/.gitkeep")
	assert.Contains(t, paths, feature.RevocationDir+"/.gitkeep", "the revocation embed needs its directory")

	_, err = parser.ParseFile(token.NewFileSet(), "plugins.go", paths["internal/trustkeys/plugins.go"], parser.ParseComments)
	assert.NoError(t, err)
}

// The accessors read literal paths, and gtb writes the files under the
// constants, so a drift between them builds a host that carries no list.
func TestRevocationAccessorsReadTheFilesGtbWrites(t *testing.T) {
	t.Parallel()

	spec, err := feature.Feature{}.Spec(nil)
	require.NoError(t, err)

	var body string

	for _, f := range spec.Files {
		if f.Path == "internal/trustkeys/plugins.go" {
			body = f.Body
		}
	}

	file, err := parser.ParseFile(token.NewFileSet(), "plugins.go", body, 0)
	require.NoError(t, err)

	embedded := path.Base(feature.RevocationDir)
	want := map[string]string{
		"PluginRevocationList":          path.Join(embedded, feature.RevocationListFile),
		"PluginRevocationListSignature": path.Join(embedded, feature.RevocationSignatureFile),
		"PluginRevocationListURL":       path.Join(embedded, feature.RevocationURLFile),
	}

	got := map[string]string{}

	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && want[fn.Name.Name] != "" {
			got[fn.Name.Name] = readFileArg(fn)
		}
	}

	assert.Equal(t, want, got)
}

// readFileArg is the literal path fn passes to ReadFile.
func readFileArg(fn *ast.FuncDecl) string {
	var arg string

	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return true
		}

		sel, isSel := call.Fun.(*ast.SelectorExpr)
		lit, isLit := call.Args[0].(*ast.BasicLit)

		if isSel && isLit && sel.Sel.Name == "ReadFile" {
			arg, _ = strconv.Unquote(lit.Value)
		}

		return true
	})

	return arg
}
