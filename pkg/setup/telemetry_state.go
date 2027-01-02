package setup

import (
	"strconv"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// TelemetryDecidedByAuthor is TelemetryState.EnabledBy when the tool's author
// has forced telemetry on.
const TelemetryDecidedByAuthor = "the tool's author"

// TelemetryState is whether this run collects telemetry, and what decided it.
type TelemetryState struct {
	Enabled   bool
	LocalOnly bool
	// EnabledBy names what overrode config for Enabled, or is empty when
	// config decided.
	EnabledBy string
	// LocalOnlyBy is EnabledBy for LocalOnly.
	LocalOnlyBy string
}

// ResolveTelemetry works out the state the collector runs with. Read it rather
// than the config keys, which TELEMETRY_ENABLED, TELEMETRY_LOCAL and a tool's
// ForceEnabled all override.
func ResolveTelemetry(p *props.Props) TelemetryState {
	var state TelemetryState

	state.Enabled, state.EnabledBy = telemetrySwitch(p, EnvTelemetryEnabled, ConfigKeyTelemetryEnabled)
	state.LocalOnly, state.LocalOnlyBy = telemetrySwitch(p, EnvTelemetryLocal, ConfigKeyTelemetryLocalOnly)

	if p.Tool.Telemetry.ForceEnabled {
		state.Enabled, state.EnabledBy = true, TelemetryDecidedByAuthor
	}

	return state
}

// telemetrySwitch counts a variable that isn't a boolean as off.
func telemetrySwitch(p *props.Props, variable, key string) (bool, string) {
	if val, ok := p.LookupByNameEnv(variable, key); ok {
		on, _ := strconv.ParseBool(val)

		return on, variable
	}

	return p.Config.View().GetBool(key), ""
}
