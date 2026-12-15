package generate

import (
	"slices"

	"charm.land/huh/v2"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/internal/formpage"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// featureOptionAnswer is one option of a feature, as the wizard asks it and
// the summary shows it.
type featureOptionAnswer struct {
	feature string
	option  scaffold.Option
	value   string
}

func (a *featureOptionAnswer) label() string { return a.feature + " " + a.option.Name }

// featureOptionPages are one page per feature that takes options, each
// hidden while its feature is unselected (spec 0227 D6). Every page exists
// whatever the selection, because a terminal builds the pages before the
// basics page is answered.
func (o *SkeletonOptions) featureOptionPages() []formpage.Page {
	o.optionAnswers = nil

	ids := generator.OptionedFeatures()
	pages := make([]formpage.Page, 0, len(ids))

	for _, id := range ids {
		pages = append(pages, formpage.Deferred(func() *huh.Group { return o.featureOptionsGroup(id) }).
			HiddenWhen(func() bool { return !slices.Contains(o.Features, id) }))
	}

	return pages
}

// storedOrDefault is the value the project has for one option.
func (o *SkeletonOptions) storedOrDefault(feature string, option scaffold.Option) string {
	if value, ok := o.FeatureOptions[feature][option.Name]; ok {
		return value
	}

	return option.Default
}

// featureOptionsGroup asks one select per option of feature.
func (o *SkeletonOptions) featureOptionsGroup(feature string) *huh.Group {
	options := generator.OptionsOf(feature)
	fields := make([]huh.Field, 0, len(options))

	for _, option := range options {
		a := &featureOptionAnswer{feature: feature, option: option, value: o.storedOrDefault(feature, option)}
		o.optionAnswers = append(o.optionAnswers, a)

		choices := make([]huh.Option[string], 0, len(option.Choices))
		for _, c := range option.Choices {
			label := c
			if c == option.Default {
				label += " (the default)"
			}

			choices = append(choices, huh.NewOption(label, c))
		}

		fields = append(fields, huh.NewSelect[string]().Key("feature-option-"+feature+"."+option.Name).
			Title(a.label()).Description(option.Usage).Options(choices...).Value(&a.value))
	}

	return huh.NewGroup(fields...).
		Title(feature + " options").
		Description("Recorded on the feature's entry under properties.features, where it differs from the default.\n")
}

// shownFeatureOptions are the options of the selected features at the value
// the wizard would record: the page's answer once asked, else the project's.
func (o *SkeletonOptions) shownFeatureOptions() []*featureOptionAnswer {
	var out []*featureOptionAnswer

	for _, feature := range o.Features {
		for _, option := range generator.OptionsOf(feature) {
			a := &featureOptionAnswer{feature: feature, option: option, value: o.storedOrDefault(feature, option)}

			for _, asked := range o.optionAnswers {
				if asked.feature == feature && asked.option.Name == option.Name {
					a.value = asked.value
				}
			}

			out = append(out, a)
		}
	}

	return out
}

// applyFeatureOptionAnswers records the selected features' answers. An
// answer at the default removes the option, so a revisit that changes
// nothing writes nothing. An unselected feature keeps the options it had.
func (o *SkeletonOptions) applyFeatureOptionAnswers() {
	for _, a := range o.optionAnswers {
		if !slices.Contains(o.Features, a.feature) {
			continue
		}

		options := map[string]string{}
		for k, v := range o.FeatureOptions[a.feature] {
			options[k] = v
		}

		if a.value == a.option.Default {
			delete(options, a.option.Name)
		} else {
			options[a.option.Name] = a.value
		}

		o.setFeatureOptions(a.feature, options)
	}

	o.optionAnswers = nil
}

func (o *SkeletonOptions) setFeatureOptions(feature string, options map[string]string) {
	if len(options) == 0 {
		delete(o.FeatureOptions, feature)

		return
	}

	if o.FeatureOptions == nil {
		o.FeatureOptions = map[string]map[string]string{}
	}

	o.FeatureOptions[feature] = options
}
