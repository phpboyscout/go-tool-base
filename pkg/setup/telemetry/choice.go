package telemetry

import (
	"context"
	"strconv"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// SavedChoice says what saving a telemetry choice did beyond the user's own
// config file.
type SavedChoice struct {
	// ProjectFile is the project file telemetry was also turned off in, or
	// empty when none was changed.
	ProjectFile string
	// TrustWithdrawn is true when changing ProjectFile ended the trust the
	// user had given it.
	TrustWithdrawn bool
	// OverriddenBy names the source that still decides otherwise, or is empty
	// when the choice holds.
	OverriddenBy string
}

// SaveChoice saves whether telemetry is on to the user's own config file. A
// project file that turns telemetry on is changed only to turn it off.
func SaveChoice(ctx context.Context, p *props.Props, enabled bool) (SavedChoice, error) {
	var saved SavedChoice

	// A tool without init may not have its directory yet.
	if _, err := setup.EnsureDefaultConfigDir(p.FS, p.Tool); err != nil {
		return saved, err
	}

	if err := set(ctx, p, enabled, ownConfigFile(p)); err != nil {
		return saved, errors.Wrap(err, "failed to persist telemetry setting")
	}

	source, overridden := overriding(p, enabled)
	if overridden && !enabled && isProjectFile(p, source) {
		// Asked before the write, which changes the content trust is tied to.
		trusted := isTrusted(p, source.Name)

		if err := set(ctx, p, false, source.Name); err != nil {
			return saved, errors.Wrapf(err, "telemetry is off in your own config, but %s still turns it on", source.Name)
		}

		saved.ProjectFile = source.Name
		saved.TrustWithdrawn = trusted && !isTrusted(p, source.Name)

		source, overridden = overriding(p, enabled)
	}

	saved.OverriddenBy = decider(p, enabled, source, overridden)

	return saved, nil
}

// decider names what decides against the choice, or is empty when it holds.
// An author who forces telemetry on wins over everything. TELEMETRY_ENABLED is
// read outside the store and wins over everything in it.
func decider(p *props.Props, enabled bool, source config.Source, overridden bool) string {
	if p.Tool.Telemetry.ForceEnabled {
		if enabled {
			return ""
		}

		return setup.TelemetryDecidedByAuthor
	}

	if val, set := p.LookupByNameEnv(setup.EnvTelemetryEnabled, setup.ConfigKeyTelemetryEnabled); set {
		if decided, _ := strconv.ParseBool(val); decided != enabled {
			return setup.EnvTelemetryEnabled
		}

		return ""
	}

	switch {
	case !overridden:
		return ""
	case source.Name != "":
		return source.Name
	default:
		return source.String()
	}
}

// set writes the choice to the named file, or where the store routes it when
// name is empty.
func set(ctx context.Context, p *props.Props, enabled bool, name string) error {
	var opts []config.ChangeOption
	if name != "" {
		opts = append(opts, config.To(name))
	}

	_, err := p.Config.Apply(ctx, config.Set(setup.ConfigKeyTelemetryEnabled, enabled, opts...))

	return err
}

// ownConfigFile is the highest-precedence config file that isn't a project
// file. It is empty when --config names nothing else.
func ownConfigFile(p *props.Props) string {
	var own string

	for _, target := range p.Config.WritableTargets() {
		if target.Kind == config.SourceFile && !isProjectFile(p, target) {
			own = target.Name
		}
	}

	return own
}

func overriding(p *props.Props, enabled bool) (config.Source, bool) {
	view := p.Config.View()
	if view.GetBool(setup.ConfigKeyTelemetryEnabled) == enabled {
		return config.Source{}, false
	}

	return view.Origin(setup.ConfigKeyTelemetryEnabled)
}

func isProjectFile(p *props.Props, source config.Source) bool {
	return source.Kind == config.SourceFile && setup.IsProjectConfigName(source.Name, p.Tool.Name)
}

func isTrusted(p *props.Props, path string) bool {
	trusted, err := setup.IsProjectConfigTrusted(p.FS, p.Tool, path)

	return err == nil && trusted
}
