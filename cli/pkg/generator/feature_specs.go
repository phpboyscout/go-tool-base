package generator

import (
	"path"
	"path/filepath"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// ErrSpecConflict is two described features, or one and a built-in, claiming
// one constant, file, command or props.Tool sub-field.
var ErrSpecConflict = errors.NewSentinel("gtb.generator.spec_conflict",
	"two features would write the same thing into the project")

// featureSpecs are the specs of the described features enabled in features,
// refused if one is invalid or two claim the same thing (spec 0227 D5).
func featureSpecs(descriptions []scaffold.Feature, features []ManifestFeature) ([]scaffold.Spec, error) {
	var specs []scaffold.Spec

	claims := map[string]props.FeatureID{}

	for _, f := range descriptions {
		id := f.Descriptor().ID
		if !featureEnabledIn(features, string(id)) {
			continue
		}

		spec, err := describedSpec(f, optionValues(f, features))
		if err != nil {
			return nil, err
		}

		if err := claim(claims, id, spec); err != nil {
			return nil, err
		}

		specs = append(specs, spec)
	}

	return specs, nil
}

// describedSpec is f's spec at the option values given, validated.
func describedSpec(f scaffold.Feature, values map[string]string) (scaffold.Spec, error) {
	id := f.Descriptor().ID

	spec, err := f.Spec(values)
	if err != nil {
		return scaffold.Spec{}, errors.Wrapf(err, "the %s feature", id)
	}

	if err := spec.Validate(); err != nil {
		return scaffold.Spec{}, errors.Wrapf(err, "the %s feature", id)
	}

	return spec, nil
}

func claim(claims map[string]props.FeatureID, id props.FeatureID, spec scaffold.Spec) error {
	for _, c := range spec.Commands {
		if featureCommandNames[c] || frameworkCommandNames[c] {
			return errors.Wrapf(ErrSpecConflict, "the %s feature's command %s is a built-in's", id, c)
		}
	}

	for _, k := range claimKeys(spec) {
		if other, held := claims[k]; held && other != id {
			return errors.Wrapf(ErrSpecConflict, "%s: the %s and %s features", k, other, id)
		}

		claims[k] = id
	}

	return nil
}

// claimKeys are the things a spec writes that only one feature may write.
func claimKeys(spec scaffold.Spec) []string {
	keys := make([]string, 0, len(spec.Commands)+len(spec.Consts)+len(spec.Files))

	for _, c := range spec.Commands {
		keys = append(keys, "command "+c)
	}

	for _, c := range spec.Consts {
		keys = append(keys, "constant "+c.Name)
	}

	for _, f := range spec.Files {
		keys = append(keys, "file "+path.Clean(f.Path))
	}

	for _, tf := range spec.ToolFields {
		for _, v := range tf.Values {
			keys = append(keys, "props.Tool."+tf.Field+"."+v.Name)
		}
	}

	return keys
}

// syncFeatureFiles writes each described feature's files while it is enabled
// and removes them, with the directories they leave empty, when it is not. A
// .gtb/ignore rule keeps a file either way.
func (g *Generator) syncFeatureFiles(vars scaffold.Vars, descriptions []scaffold.Feature, features []ManifestFeature) error {
	for _, f := range descriptions {
		spec, err := describedSpec(f, optionValues(f, features))
		if err != nil {
			return err
		}

		files, err := spec.RenderFiles(vars)
		if err != nil {
			return errors.Wrapf(err, "the %s feature", f.Descriptor().ID)
		}

		enabled := featureEnabledIn(features, string(f.Descriptor().ID))

		for _, file := range files {
			rel := filepath.FromSlash(file.Path)

			if !g.managedGeneratedFile(rel) {
				continue
			}

			if enabled {
				err = g.writeGeneratedBytes(g.config.Path, rel, file.Body)
			} else {
				err = g.removeFeatureFile(rel)
			}

			if err != nil {
				return err
			}
		}
	}

	return nil
}

func (g *Generator) removeFeatureFile(rel string) error {
	if err := g.removeGeneratedFile(rel); err != nil {
		return err
	}

	for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
		full := filepath.Join(g.config.Path, dir)

		exists, err := afero.DirExists(g.props.FS, full)
		if err != nil {
			return errors.Newf("failed to read %s: %w", dir, err)
		}

		if !exists {
			continue
		}

		empty, err := afero.IsEmpty(g.props.FS, full)
		if err != nil {
			return errors.Newf("failed to read %s: %w", dir, err)
		}

		if !empty {
			return nil
		}

		if err := g.props.FS.Remove(full); err != nil {
			return errors.Newf("failed to remove %s: %w", dir, err)
		}
	}

	return nil
}

// writeFeatureFilesAt writes the specs' files into a new project at root.
func (g *Generator) writeFeatureFilesAt(root string, vars scaffold.Vars, specs []scaffold.Spec) error {
	for _, spec := range specs {
		files, err := spec.RenderFiles(vars)
		if err != nil {
			return err
		}

		for _, file := range files {
			if err := g.writeGeneratedBytes(root, filepath.FromSlash(file.Path), file.Body); err != nil {
				return err
			}
		}
	}

	return nil
}

// commandOwner is the feature whose root command is name: a built-in, or a
// described feature that names it among its commands (spec 0227 D7).
func commandOwner(name string) (string, bool) {
	return commandOwnerIn(templates.Descriptions, name)
}

func commandOwnerIn(descriptions []scaffold.Feature, name string) (string, bool) {
	if featureCommandNames[name] {
		return name, true
	}

	for _, f := range descriptions {
		spec, err := describedSpec(f, scaffold.WithDefaults(f, nil))
		if err != nil {
			continue
		}

		for _, c := range spec.Commands {
			if c == name {
				return string(f.Descriptor().ID), true
			}
		}
	}

	return "", false
}
