// Package scaffold is the data a framework feature hands the gtb generator, so
// the generator can scaffold the feature into a project without importing it
// (spec 0227). It imports nothing heavier than props, so a feature's
// description package stays free of the feature and of the generator.
package scaffold

import (
	"bytes"
	"go/token"
	"path"
	"slices"
	"strings"
	"text/template"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

var (
	// ErrUnknownOption reports a value for an option the feature does not take.
	ErrUnknownOption = errors.NewSentinel("gtb.scaffold.unknown_option", "scaffold: the feature has no such option")
	// ErrBadValue reports an option value outside the option's choices.
	ErrBadValue = errors.NewSentinel("gtb.scaffold.bad_value", "scaffold: the value is not one of the option's choices")
	// ErrInvalidSpec reports a Spec the generator cannot write.
	ErrInvalidSpec = errors.NewSentinel("gtb.scaffold.invalid_spec", "scaffold: invalid spec")
)

// Feature is a feature the generator can scaffold without importing it.
type Feature interface {
	// Descriptor is the value the feature's link package registers.
	Descriptor() props.FeatureDescriptor
	// Options are the settings an author may choose.
	Options() []Option
	// Spec is what the feature adds to a project, for the given option values.
	// It is a pure function: no I/O and no global state.
	Spec(values map[string]string) (Spec, error)
}

// Option is a setting an author chooses when the feature is scaffolded. Its
// value is always one of Choices, which is also what lets the generator recover
// it from a project's code when the manifest is lost (spec 0227 D2).
type Option struct {
	Name    string
	Usage   string
	Default string
	Choices []string
}

// Spec is everything the generator writes into a project for a feature.
type Spec struct {
	// Commands are the root command names the feature adds, for the
	// generator's reserved-name guard.
	Commands   []string
	Files      []File
	Consts     []Const
	ToolFields []ToolField
}

// Vars are the fields a File's Path and Body may use as text/template values.
type Vars struct {
	Name       string
	ModulePath string
}

// File is a project file the feature owns. Path is slash-separated and
// relative to the project root. An empty Body writes an empty file.
type File struct {
	Path string
	Body string
}

// RenderedFile is a File with its templates executed.
type RenderedFile struct {
	Path string
	Body []byte
}

// Const is a constant the generated root declares. Value is a bool, string or
// int. A constant rather than a variable, so -ldflags -X cannot change it.
type Const struct {
	Name  string
	Value any
	Doc   string
}

// ToolField sets one props.Tool field to a literal of the props struct type
// Type. The generator merges the values of every source that writes the field.
type ToolField struct {
	Field  string
	Type   string
	Values []FieldValue
}

// FieldValue is one field of a ToolField literal. Exactly one source is set:
// a Const of the same Spec, a constant exported by props, or a Call.
type FieldValue struct {
	Name       string
	Const      string
	PropsConst string
	Call       *Call
}

// Call is a no-argument call to Func in the project package at Package, a path
// relative to the project's module.
type Call struct {
	Package string
	Func    string
}

// CheckValues reports a value for an option f does not take, or one outside
// its option's choices.
func CheckValues(f Feature, values map[string]string) error {
	options := f.Options()

	for name, value := range values {
		i := slices.IndexFunc(options, func(o Option) bool { return o.Name == name })
		if i < 0 {
			return errors.Wrapf(ErrUnknownOption, "%s.%s", f.Descriptor().ID, name)
		}

		if !slices.Contains(options[i].Choices, value) {
			return errors.Wrapf(ErrBadValue, "%s.%s=%q, want one of %s",
				f.Descriptor().ID, name, value, strings.Join(options[i].Choices, ", "))
		}
	}

	return nil
}

// WithDefaults returns values with every option f takes filled in, from values
// where set and from the option's default otherwise.
func WithDefaults(f Feature, values map[string]string) map[string]string {
	out := make(map[string]string, len(f.Options()))

	for _, o := range f.Options() {
		out[o.Name] = o.Default
		if v, ok := values[o.Name]; ok {
			out[o.Name] = v
		}
	}

	return out
}

// Validate reports a Spec the generator could not write: a constant that is
// not an identifier or not a bool, string or int, a field value with other
// than one source or naming an undeclared constant, or a file path outside
// the project.
func (s Spec) Validate() error {
	declared := make([]string, 0, len(s.Consts))

	for _, c := range s.Consts {
		if !token.IsIdentifier(c.Name) {
			return errors.Wrapf(ErrInvalidSpec, "const %q is not an identifier", c.Name)
		}

		switch c.Value.(type) {
		case bool, string, int:
		default:
			return errors.Wrapf(ErrInvalidSpec, "const %s is a %T, want bool, string or int", c.Name, c.Value)
		}

		declared = append(declared, c.Name)
	}

	for _, tf := range s.ToolFields {
		for _, v := range tf.Values {
			if err := v.validate(tf.Field, declared); err != nil {
				return err
			}
		}
	}

	for _, f := range s.Files {
		if err := checkPath(f.Path); err != nil {
			return err
		}
	}

	return nil
}

func (v FieldValue) validate(field string, declared []string) error {
	sources := 0

	for _, set := range []bool{v.Const != "", v.PropsConst != "", v.Call != nil} {
		if set {
			sources++
		}
	}

	if sources != 1 {
		return errors.Wrapf(ErrInvalidSpec, "%s.%s has %d sources, want one", field, v.Name, sources)
	}

	if v.Const != "" && !slices.Contains(declared, v.Const) {
		return errors.Wrapf(ErrInvalidSpec, "%s.%s names undeclared const %s", field, v.Name, v.Const)
	}

	return nil
}

func checkPath(p string) error {
	clean := path.Clean(p)
	if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return errors.Wrapf(ErrInvalidSpec, "file %q is outside the project", p)
	}

	return nil
}

// RenderFiles executes each File's Path and Body over v.
func (s Spec) RenderFiles(v Vars) ([]RenderedFile, error) {
	out := make([]RenderedFile, 0, len(s.Files))

	for _, f := range s.Files {
		p, err := execute(f.Path, v)
		if err != nil {
			return nil, err
		}

		if err := checkPath(string(p)); err != nil {
			return nil, err
		}

		body, err := execute(f.Body, v)
		if err != nil {
			return nil, err
		}

		out = append(out, RenderedFile{Path: string(p), Body: body})
	}

	return out, nil
}

func execute(text string, v Vars) ([]byte, error) {
	t, err := template.New("").Option("missingkey=error").Parse(text)
	if err != nil {
		return nil, errors.Wrapf(ErrInvalidSpec, "template %q: %v", text, err)
	}

	buf := bytes.NewBuffer([]byte{})
	if err := t.Execute(buf, v); err != nil {
		return nil, errors.Wrapf(ErrInvalidSpec, "template %q: %v", text, err)
	}

	return buf.Bytes(), nil
}
