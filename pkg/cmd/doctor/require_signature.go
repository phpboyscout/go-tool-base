package doctor

import (
	"context"

	"gitlab.com/phpboyscout/go/config"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// checkRequireSignature warns while a tool with a release key still installs
// an update that carries no signature. The generator holds
// require_signature back for a first release (spec 0197 D5), and nothing else
// reminds an author to turn it on once signed releases exist (#278).
func checkRequireSignature(_ context.Context, props *p.Props) CheckResult {
	const name = "Update signatures"

	if props == nil || !props.GetFeatures().Enabled(p.UpdateCmd) {
		return CheckResult{Name: name, Status: CheckSkip, Message: "self-update disabled"}
	}

	var cfg config.Reader
	if props.Config != nil {
		cfg = props.Config.View()
	}

	signing := props.Tool.Signing
	if len(signing.EmbeddedKeys) == 0 && setup.ExternalKeyEmail(cfg, signing) == "" {
		return CheckResult{Name: name, Status: CheckSkip, Message: "no release key"}
	}

	if setup.RequireSignature(cfg, signing) {
		return CheckResult{Name: name, Status: CheckPass, Message: "required"}
	}

	return CheckResult{
		Name:   name,
		Status: CheckWarn,
		Message: setup.ConfigKeyUpdateRequireSignature + " is off, so update installs a release that carries no " +
			"signature, or whose signing key cannot be fetched",
		Details: "The tool's maintainers turn it on with `gtb enable signing --require-signature` once their " +
			"releases are signed. A user can set " + setup.ConfigKeyUpdateRequireSignature + ": true in their own config.",
	}
}
