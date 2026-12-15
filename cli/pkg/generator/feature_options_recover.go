package generator

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// rootView is what a generated root states that a feature's spec can write:
// the props.Tool sub-fields and the top-level constants, each as source text.
type rootView map[string]bool

// readRootView parses a root command source. Unparseable source states
// nothing, so recovery falls back to the defaults.
func readRootView(src []byte) rootView {
	view := rootView{}

	file, err := decorator.Parse(src)
	if err != nil {
		return view
	}

	dst.Inspect(file, func(n dst.Node) bool {
		switch n := n.(type) {
		case *dst.ValueSpec:
			view.addConsts(n)
		case *dst.KeyValueExpr:
			view.addToolFields(n)
		}

		return true
	})

	return view
}

func (v rootView) addConsts(spec *dst.ValueSpec) {
	for i, name := range spec.Names {
		if i < len(spec.Values) {
			if lit := exprText(spec.Values[i]); lit != "" {
				v["const "+name.Name+" = "+lit] = true
			}
		}
	}
}

// addToolFields records Field.Name=value for each keyed element of a struct
// literal that is itself the value of a keyed element, which is how a
// props.Tool sub-field is rendered.
func (v rootView) addToolFields(kv *dst.KeyValueExpr) {
	field, ok := kv.Key.(*dst.Ident)
	if !ok {
		return
	}

	lit, ok := kv.Value.(*dst.CompositeLit)
	if !ok {
		return
	}

	for _, elt := range lit.Elts {
		inner, ok := elt.(*dst.KeyValueExpr)
		if !ok {
			continue
		}

		if name, ok := inner.Key.(*dst.Ident); ok {
			if text := exprText(inner.Value); text != "" {
				v[field.Name+"."+name.Name+"="+text] = true
			}
		}
	}
}

// exprText is the source text of the expression forms a spec renders: a
// literal, an identifier, a qualified identifier and a no-argument call,
// whose package qualifier is dropped because the generator chooses it.
func exprText(e dst.Expr) string {
	switch e := e.(type) {
	case *dst.BasicLit:
		return e.Value
	case *dst.Ident:
		return e.Name
	case *dst.SelectorExpr:
		if x, ok := e.X.(*dst.Ident); ok {
			return x.Name + "." + e.Sel.Name
		}
	case *dst.CallExpr:
		if sel, ok := e.Fun.(*dst.SelectorExpr); ok && len(e.Args) == 0 {
			return sel.Sel.Name + "()"
		}
	}

	return ""
}

// specMarks are the lines of a root a spec's constants and tool fields render.
func specMarks(spec scaffold.Spec) []string {
	marks := make([]string, 0, len(spec.Consts))

	for _, c := range spec.Consts {
		marks = append(marks, "const "+c.Name+" = "+constText(c.Value))
	}

	for _, tf := range spec.ToolFields {
		for _, fv := range tf.Values {
			marks = append(marks, tf.Field+"."+fv.Name+"="+fieldValueText(fv))
		}
	}

	return marks
}

func constText(v any) string {
	if s, ok := v.(string); ok {
		return strconv.Quote(s)
	}

	return fmt.Sprint(v)
}

func fieldValueText(fv scaffold.FieldValue) string {
	switch {
	case fv.Const != "":
		return fv.Const
	case fv.PropsConst != "":
		return "props." + fv.PropsConst
	default:
		return fv.Call.Func + "()"
	}
}

// recoverFeatureOptions records, for each enabled described feature, the
// option choices the root carries: a choice whose rendering adds lines over
// the default rendering, all of which the root states (spec 0227 D6). A
// disabled feature renders nothing, so its options are not recoverable.
func recoverFeatureOptions(features []ManifestFeature, root rootView) []ManifestFeature {
	return recoverFeatureOptionsFrom(templates.Descriptions, features, root)
}

func recoverFeatureOptionsFrom(descriptions []scaffold.Feature, features []ManifestFeature, root rootView) []ManifestFeature {
	recovered := map[string]map[string]string{}

	for _, f := range descriptions {
		id := string(f.Descriptor().ID)
		if len(f.Options()) == 0 || !featureEnabledIn(features, id) {
			continue
		}

		if options := chosenOptions(f, root); len(options) > 0 {
			recovered[id] = options
		}
	}

	return ApplyFeatureOptions(features, recovered)
}

func chosenOptions(f scaffold.Feature, root rootView) map[string]string {
	defaults := scaffold.WithDefaults(f, nil)

	base, err := f.Spec(defaults)
	if err != nil {
		return nil
	}

	baseMarks := specMarks(base)
	chosen := map[string]string{}

	for _, o := range f.Options() {
		for _, choice := range o.Choices {
			if choice == o.Default {
				continue
			}

			values := maps.Clone(defaults)
			values[o.Name] = choice

			if root.carriesAdditions(f, values, baseMarks) {
				chosen[o.Name] = choice

				break
			}
		}
	}

	return chosen
}

// carriesAdditions reports whether the root states every line the spec at
// values renders beyond baseMarks, and there is at least one such line.
func (v rootView) carriesAdditions(f scaffold.Feature, values map[string]string, baseMarks []string) bool {
	spec, err := f.Spec(values)
	if err != nil {
		return false
	}

	added := 0

	for _, mark := range specMarks(spec) {
		if slices.Contains(baseMarks, mark) {
			continue
		}

		if !v[mark] {
			return false
		}

		added++
	}

	return added > 0
}
