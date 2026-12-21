package templates

import (
	"path"

	"github.com/dave/jennifer/jen"

	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// addScaffoldConsts declares each spec's constants at the root's top level.
func addScaffoldConsts(f *jen.File, specs []scaffold.Spec) {
	for _, s := range specs {
		for _, c := range s.Consts {
			if c.Doc != "" {
				f.Comment(c.Doc)
			}

			f.Const().Id(c.Name).Op("=").Lit(c.Value)
		}
	}
}

type toolFieldLit struct {
	typ    string
	fields jen.Dict
}

// toolFieldLits are the props.Tool struct literals the root sets, by field.
// The generator and a feature may each set part of one literal, as mcp's mode
// sits beside the generator's withheld commands.
type toolFieldLits map[string]*toolFieldLit

func (l toolFieldLits) set(field, typ, name string, value jen.Code) {
	lit, ok := l[field]
	if !ok {
		lit = &toolFieldLit{typ: typ, fields: jen.Dict{}}
		l[field] = lit
	}

	lit.fields[jen.Id(name)] = value
}

func (l toolFieldLits) emit(toolDict jen.Dict) {
	for field, lit := range l {
		toolDict[jen.Id(field)] = jen.Qual(propsPkg, lit.typ).Values(lit.fields)
	}
}

// toolFieldLitsFor are the props.Tool literals the features and the
// generator's own withheld MCP paths set.
func toolFieldLitsFor(data SkeletonRootData) toolFieldLits {
	lits := scaffoldToolFields(data.ModulePath, data.Scaffolds)
	if len(data.MCPWithhold) > 0 {
		lits.set("MCP", "MCPConfig", "Withhold", stringSliceLit(data.MCPWithhold))
	}

	if len(data.MCPEnable) > 0 {
		lits.set("MCP", "MCPConfig", "Enable", stringSliceLit(data.MCPEnable))
	}

	return lits
}

func scaffoldToolFields(modulePath string, specs []scaffold.Spec) toolFieldLits {
	lits := toolFieldLits{}

	for _, s := range specs {
		for _, tf := range s.ToolFields {
			for _, v := range tf.Values {
				lits.set(tf.Field, tf.Type, v.Name, fieldValueCode(modulePath, v))
			}
		}
	}

	return lits
}

// fieldValueCode is v's one source; Spec.Validate has refused any other shape.
func fieldValueCode(modulePath string, v scaffold.FieldValue) jen.Code {
	switch {
	case v.Const != "":
		return jen.Id(v.Const)
	case v.PropsConst != "":
		return jen.Qual(propsPkg, v.PropsConst)
	default:
		return jen.Qual(path.Join(modulePath, v.Call.Package), v.Call.Func).Call()
	}
}
