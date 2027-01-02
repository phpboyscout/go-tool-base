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
	// NotUnderstood names the variables that decided something with a value
	// that isn't a boolean.
	NotUnderstood []string
}

// ResolveTelemetry works out the state the collector runs with. Read it rather
// than the config keys, which TELEMETRY_ENABLED, TELEMETRY_LOCAL and a tool's
// ForceEnabled all override.
func ResolveTelemetry(p *props.Props) TelemetryState {
	enabled := telemetrySwitch(p, EnvTelemetryEnabled, ConfigKeyTelemetryEnabled, false)
	localOnly := telemetrySwitch(p, EnvTelemetryLocal, ConfigKeyTelemetryLocalOnly, true)

	if p.Tool.Telemetry.ForceEnabled {
		enabled = telemetryDecision{on: true, by: TelemetryDecidedByAuthor}
	}

	state := TelemetryState{Enabled: enabled.on, EnabledBy: enabled.by, LocalOnly: localOnly.on, LocalOnlyBy: localOnly.by}

	if enabled.notUnderstood {
		state.NotUnderstood = append(state.NotUnderstood, enabled.by)
	}

	if enabled.on && localOnly.notUnderstood {
		state.NotUnderstood = append(state.NotUnderstood, localOnly.by)
	}

	return state
}

type telemetryDecision struct {
	on            bool
	by            string
	notUnderstood bool
}

// telemetrySwitch gives a variable that isn't a boolean the fallback, which is
// the answer that sends less.
func telemetrySwitch(p *props.Props, variable, key string, fallback bool) telemetryDecision {
	val, ok := p.LookupByNameEnv(variable, key)
	if !ok {
		return telemetryDecision{on: p.Config.View().GetBool(key)}
	}

	on, err := strconv.ParseBool(val)
	if err != nil {
		return telemetryDecision{on: fallback, by: variable, notUnderstood: true}
	}

	return telemetryDecision{on: on, by: variable}
}
