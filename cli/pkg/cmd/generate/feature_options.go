package generate

import (
	"maps"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
)

// takeFeatureOptionArgs parses the --feature-option values into
// FeatureOptions, refusing one for a feature this run does not enable.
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

	if err := generator.CheckRequestedFeatureOptions(
		generator.ApplyFeatureOptions(o.resolveFeatures(), requested)); err != nil {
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

	o.featureOptionArgs = nil

	return nil
}
