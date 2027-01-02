package trustkeys

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The embedded files can't be made to fail here, so this reads the source: an
// accessor that drops its read error would leave the tool with no keys.
func TestAccessors_RefuseTheStartOnAReadError(t *testing.T) {
	t.Parallel()

	file, err := parser.ParseFile(token.NewFileSet(), "trustkeys.go", nil, parser.SkipObjectResolution)
	require.NoError(t, err)

	refuses := map[string]bool{}

	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.IsExported() && len(fn.Type.Results.List) == 1 {
			refuses[fn.Name.Name] = returnsOrRefuse(fn)
		}
	}

	assert.Equal(t, map[string]bool{"Keys": true, "AuthorityKeys": true, "RotationAuthorityKeys": true}, refuses)
}

func returnsOrRefuse(fn *ast.FuncDecl) bool {
	if len(fn.Body.List) != 1 {
		return false
	}

	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}

	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok {
		return false
	}

	name, ok := call.Fun.(*ast.Ident)

	return ok && name.Name == "orRefuse"
}
