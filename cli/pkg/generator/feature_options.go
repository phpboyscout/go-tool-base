package generator

import (
	"context"
	"maps"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// ErrNoFeatureOptions is an option given for a feature that takes none.
var ErrNoFeatureOptions = errors.NewSentinel("gtb.generator.no_feature_options",
	"the feature takes no options")

// describedFeature is the description of the feature named id, if the
// generator has one.
func describedFeature(id string) (scaffold.Feature, bool) {
	return templates.DescriptionOf(props.FeatureID(id))
}

// optionedFeature is the description of id, refused when it has no options.
func optionedFeature(id string) (scaffold.Feature, error) {
	f, ok := describedFeature(id)
	if !ok || len(f.Options()) == 0 {
		return nil, errors.Wrapf(ErrNoFeatureOptions, "%s", id)
	}

	return f, nil
}

// storedOptions are the options the manifest records for the feature id.
func storedOptions(features []ManifestFeature, id string) map[string]string {
	for _, f := range features {
		if f.Name == id {
			return f.Options
		}
	}

	return nil
}

// optionValues are f's option values: the stored ones over the defaults.
func optionValues(f scaffold.Feature, features []ManifestFeature) map[string]string {
	return scaffold.WithDefaults(f, storedOptions(features, string(f.Descriptor().ID)))
}

// featureOptionValue is the effective value of one option: stored or default.
func featureOptionValue(features []ManifestFeature, id, option string) (string, error) {
	f, err := optionedFeature(id)
	if err != nil {
		return "", err
	}

	values := optionValues(f, features)

	value, ok := values[option]
	if !ok {
		return "", errors.Wrapf(scaffold.ErrUnknownOption, "%s.%s", id, option)
	}

	return value, nil
}

// setFeatureOption records value for the option, creating the feature's entry
// when there is none. A default value is not recorded (spec 0227 D6).
func setFeatureOption(features []ManifestFeature, id, option, value string) ([]ManifestFeature, error) {
	f, err := optionedFeature(id)
	if err != nil {
		return nil, err
	}

	if err := scaffold.CheckValues(f, map[string]string{option: value}); err != nil {
		return nil, err
	}

	options := maps.Clone(storedOptions(features, id))
	if options == nil {
		options = map[string]string{}
	}

	options[option] = value

	return withFeatureOptions(features, id, options), nil
}

// unsetFeatureOption removes the option, so it takes its default.
func unsetFeatureOption(features []ManifestFeature, id, option string) ([]ManifestFeature, error) {
	if _, err := featureOptionValue(features, id, option); err != nil {
		return nil, err
	}

	options := maps.Clone(storedOptions(features, id))
	delete(options, option)

	return withFeatureOptions(features, id, options), nil
}

// withFeatureOptions replaces the feature's options, keeping its state, and
// drops an entry left saying only what the defaults say.
func withFeatureOptions(features []ManifestFeature, id string, options map[string]string) []ManifestFeature {
	entry := ManifestFeature{Name: id, Enabled: featureEnabledIn(features, id), Options: options}
	out := make([]ManifestFeature, 0, len(features)+1)

	for _, f := range features {
		if f.Name != id {
			out = append(out, f)
		}
	}

	return append(out, normaliseManifestFeatures([]ManifestFeature{entry})...)
}

// nonDefaultOptions are the options of the feature named id whose values
// differ from the option's default.
func nonDefaultOptions(id string, options map[string]string) map[string]string {
	f, ok := describedFeature(id)
	if !ok || len(options) == 0 {
		return options
	}

	out := map[string]string{}

	for _, o := range f.Options() {
		if v, set := options[o.Name]; set && v != o.Default {
			out[o.Name] = v
		}
	}

	if len(out) == 0 {
		return nil
	}

	return out
}

// validateFeatureOptions refuses a stored option for a feature that takes
// none, an option a feature does not take, or a value outside its choices.
func validateFeatureOptions(features []ManifestFeature) error {
	for _, mf := range features {
		if len(mf.Options) == 0 {
			continue
		}

		f, err := optionedFeature(mf.Name)
		if err != nil {
			return err
		}

		if err := scaffold.CheckValues(f, mf.Options); err != nil {
			return err
		}
	}

	return nil
}

// ParseFeatureOption splits a --feature-option value, feature.option=value.
func ParseFeatureOption(s string) (feature, option, value string, err error) {
	const rule = "a feature option is <feature>.<option>=<value>"

	key, value, ok := strings.Cut(s, "=")
	if !ok || value == "" {
		return "", "", "", rejectf("FeatureOption", rule, s)
	}

	feature, option, ok = strings.Cut(key, ".")
	if !ok || feature == "" || option == "" {
		return "", "", "", rejectf("FeatureOption", rule, s)
	}

	return feature, option, value, nil
}

// ApplyFeatureOptions returns features with each named feature's options set,
// adding an entry at the feature's default state for one the list does not
// name.
func ApplyFeatureOptions(features []ManifestFeature, options map[string]map[string]string) []ManifestFeature {
	out := slices.Clone(features)

	for _, id := range slices.Sorted(maps.Keys(options)) {
		i := slices.IndexFunc(out, func(f ManifestFeature) bool { return f.Name == id })
		if i < 0 {
			out = append(out, ManifestFeature{Name: id, Enabled: featureDefaultEnabled(id)})
			i = len(out) - 1
		}

		out[i].Options = maps.Clone(options[id])
	}

	return out
}

// FeatureOptionsOf are the options the features carry, by feature.
func FeatureOptionsOf(features []ManifestFeature) map[string]map[string]string {
	out := map[string]map[string]string{}

	for _, f := range features {
		if len(f.Options) > 0 {
			out[f.Name] = maps.Clone(f.Options)
		}
	}

	return out
}

// ValidateFeatureOptionValues refuses an option for a feature that takes
// none, an option a feature does not take, or a value outside its choices,
// whatever the features' state.
func ValidateFeatureOptionValues(options map[string]map[string]string) error {
	return validateFeatureOptions(ApplyFeatureOptions(nil, options))
}

// CheckRequestedFeatureOptions refuses options a generate run was given for a
// feature it does not enable, or that its feature does not take.
func CheckRequestedFeatureOptions(features []ManifestFeature) error {
	for _, f := range features {
		if len(f.Options) > 0 && !f.Enabled {
			return rejectf("FeatureOption", "an option is given only for a feature the project enables", f.Name)
		}
	}

	return validateFeatureOptions(features)
}

// featureOptionPath splits features.<feature>.<option>, with or without the
// properties prefix.
func featureOptionPath(path string) (feature, option string, ok bool) {
	rest, ok := strings.CutPrefix(strings.TrimPrefix(path, propertiesPrefix), "features.")
	if !ok {
		return "", "", false
	}

	feature, option, ok = strings.Cut(rest, ".")
	if !ok || feature == "" || option == "" || strings.Contains(option, ".") {
		return "", "", false
	}

	return feature, option, true
}

// editFeatureOption applies edit to the manifest's feature list and commits
// it as any other setting is committed.
func (g *Generator) editFeatureOption(ctx context.Context, edit func([]ManifestFeature) ([]ManifestFeature, error)) error {
	if err := g.verifyProject(); err != nil {
		return err
	}

	m, err := g.loadManifest()
	if err != nil {
		return err
	}

	features, err := edit(m.Properties.Features)
	if err != nil {
		return err
	}

	m.Properties.Features = sortManifestFeatures(features)

	if err := ValidateManifest(m); err != nil {
		return err
	}

	return g.commitSetting(ctx, m)
}

func (g *Generator) setFeatureOptionSetting(ctx context.Context, feature, option string, values []string) error {
	if len(values) != 1 {
		return rejectf("FeatureOption", "a feature option takes one value", strings.Join(values, ","))
	}

	return g.editFeatureOption(ctx, func(features []ManifestFeature) ([]ManifestFeature, error) {
		return setFeatureOption(features, feature, option, values[0])
	})
}

func (g *Generator) unsetFeatureOptionSetting(ctx context.Context, feature, option string) error {
	return g.editFeatureOption(ctx, func(features []ManifestFeature) ([]ManifestFeature, error) {
		return unsetFeatureOption(features, feature, option)
	})
}

func (g *Generator) getFeatureOptionSetting(feature, option string) ([]string, error) {
	m, err := g.loadManifest()
	if err != nil {
		return nil, err
	}

	value, err := featureOptionValue(m.Properties.Features, feature, option)
	if err != nil {
		return nil, err
	}

	return []string{value}, nil
}

// OptionsOf are the options the feature named id takes, none for a feature
// the generator has no description of.
func OptionsOf(id string) []scaffold.Option {
	f, ok := describedFeature(id)
	if !ok {
		return nil
	}

	return f.Options()
}

// OptionedFeatures are the features that take options, in catalogue order.
func OptionedFeatures() []string {
	var ids []string

	for _, f := range templates.Descriptions {
		if len(f.Options()) > 0 {
			ids = append(ids, string(f.Descriptor().ID))
		}
	}

	return ids
}

// diffFeatureOptions lists each option whose effective value differs between
// two feature lists, as `features.<feature>.<option>: old -> new`.
func diffFeatureOptions(before, after []ManifestFeature) []string {
	var out []string

	for _, f := range templates.Descriptions {
		id := string(f.Descriptor().ID)
		was, now := optionValues(f, before), optionValues(f, after)

		for _, o := range f.Options() {
			if was[o.Name] != now[o.Name] {
				out = append(out, "features."+id+"."+o.Name+": "+was[o.Name]+" -> "+now[o.Name])
			}
		}
	}

	return out
}

// EnableFeatureWithOptions turns the feature named id on and records options
// for it, in one manifest write.
func (g *Generator) EnableFeatureWithOptions(ctx context.Context, id string, options map[string]string) error {
	return g.editFeatureOption(ctx, func(features []ManifestFeature) ([]ManifestFeature, error) {
		var err error

		for _, option := range slices.Sorted(maps.Keys(options)) {
			if features, err = setFeatureOption(features, id, option, options[option]); err != nil {
				return nil, err
			}
		}

		return upsertOrClearFeature(features, id, true), nil
	})
}

// FeatureOptions are the options of the feature named id as the manifest
// records them, defaults filled in.
func (g *Generator) FeatureOptions(id string) (map[string]string, error) {
	f, err := optionedFeature(id)
	if err != nil {
		return nil, err
	}

	m, err := g.loadManifest()
	if err != nil {
		return nil, err
	}

	return optionValues(f, m.Properties.Features), nil
}
