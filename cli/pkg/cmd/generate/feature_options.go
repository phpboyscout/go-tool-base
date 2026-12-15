package generate

import (
	"maps"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
)

// takeFeatureOptionArgs parses the --feature-option values into
// FeatureOptions. It runs before the wizard, so the wizard's pages open on
// the flag's values and a person's answer there has the last word.
func (o *SkeletonOptions) takeFeatureOptionArgs() error {
	if len(o.featureOptionArgs) == 0 {
		return nil
	}

	requested := map[string]map[string]string{}

	for _, arg := range o.featureOptionArgs {
		feature, option, value, err := generator.ParseFeatureOption(arg)
		if err != nil {
			return err
		}

		if requested[feature] == nil {
			requested[feature] = map[string]string{}
		}

		requested[feature][option] = value
	}

	if err := generator.ValidateFeatureOptionValues(requested); err != nil {
		return err
	}

	if o.FeatureOptions == nil {
		o.FeatureOptions = map[string]map[string]string{}
	}

	for feature, options := range requested {
		merged := maps.Clone(o.FeatureOptions[feature])
		if merged == nil {
			merged = map[string]string{}
		}

		maps.Copy(merged, options)
		o.FeatureOptions[feature] = merged
	}

	o.requestedFeatureOptions = requested
	o.featureOptionArgs = nil

	return nil
}

// checkRequestedFeatureOptions refuses a --feature-option for a feature the
// run does not enable. It runs after the wizard, which may change the
// selection.
func (o *SkeletonOptions) checkRequestedFeatureOptions() error {
	if len(o.requestedFeatureOptions) == 0 {
		return nil
	}

	return generator.CheckRequestedFeatureOptions(
		generator.ApplyFeatureOptions(o.resolveFeatures(), o.requestedFeatureOptions))
}
