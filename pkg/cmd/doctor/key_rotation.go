package doctor

import (
	"context"
	"fmt"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"
	trust "gitlab.com/phpboyscout/go/signing-trust"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// checkKeyRotation reports whether a tool that can follow a release-key
// rotation will. Turned off, a key the maintainers revoke stays trusted, so it
// is a warning while it lasts (spec 0101 D18).
func checkKeyRotation(ctx context.Context, props *p.Props) CheckResult {
	const name = "Key rotation"

	if props == nil || len(props.Tool.Signing.RotationAuthorityKeys) == 0 {
		return CheckResult{Name: name, Status: CheckSkip, Message: "no rotation authority keys"}
	}

	if !props.GetFeatures().Enabled(p.UpdateCmd) {
		return CheckResult{Name: name, Status: CheckSkip, Message: "self-update disabled"}
	}

	return rotationPosture(ctx, props, name)
}

// rotationPosture is the state of a tool that rotation applies to. The
// authority keys are parsed only past the checks that stop update reading
// them, so a bad key is not reported as refusing an update that never parses it.
func rotationPosture(ctx context.Context, props *p.Props, name string) CheckResult {
	var cfg config.Reader
	if props.Config != nil {
		cfg = props.Config.View()
	}

	if len(props.Tool.Signing.EmbeddedKeys) == 0 && setup.ExternalKeyEmail(cfg, props.Tool.Signing) == "" {
		return CheckResult{Name: name, Status: CheckWarn, Message: "authority keys are set but no release key is, so there is nothing to rotate"}
	}

	if props.Config != nil && !setup.RotationEnabled(cfg) {
		return CheckResult{
			Name:    name,
			Status:  CheckWarn,
			Message: setup.ConfigKeyUpdateRotationEnabled + " is false, so a release key the maintainers revoke stays trusted",
		}
	}

	if _, err := trust.NewRotationAuthority(props.Tool.Signing.RotationAuthorityKeys...); err != nil {
		return CheckResult{Name: name, Status: CheckFail, Message: "an authority key does not parse, so update refuses to run: " + err.Error()}
	}

	return recordPosture(ctx, props, cfg, name)
}

// recordPosture checks the applied rotation record the way update loads it.
func recordPosture(ctx context.Context, props *p.Props, cfg config.Reader, name string) CheckResult {
	// Under key_source external, update applies the record to the WKD key set,
	// which doctor does not fetch, so the two can disagree (go-tool-base#272).
	var checkedAgainst string
	if props.FS != nil && len(props.Tool.Signing.EmbeddedKeys) > 0 && setup.KeySource(cfg, props.Tool.Signing) == "external" {
		checkedAgainst = "; the record was checked against the embedded keys, while update applies it to the keys it fetches over WKD"
	}

	if props.FS != nil {
		if err := setup.CheckRotationRecord(ctx, props.FS, props.Tool); err != nil {
			// A record that cannot be read fails whatever keys update uses.
			note := checkedAgainst
			if errors.Is(err, setup.ErrRotationStoreCorrupt) {
				note = ""
			}

			return CheckResult{Name: name, Status: CheckFail, Message: "update refuses to run: " + err.Error() + note, Details: errors.FlattenHints(err)}
		}

		if err := setup.CanKeepRotationRecord(props.FS, props.Tool); err != nil {
			return CheckResult{
				Name:    name,
				Status:  CheckWarn,
				Message: "a release key the maintainers revoke is trusted again after the update that revokes it: " + err.Error(),
				Details: errors.FlattenHints(err),
			}
		}
	}

	return CheckResult{
		Name:    name,
		Status:  CheckPass,
		Message: fmt.Sprintf("on, %d authority key(s)%s", len(props.Tool.Signing.RotationAuthorityKeys), checkedAgainst),
	}
}
