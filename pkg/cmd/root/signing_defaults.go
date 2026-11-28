package root

import (
	"fmt"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
	signingdefaults "gitlab.com/phpboyscout/go/signing/verify" //nolint:staticcheck // read only to refuse a tool that still sets them (spec 0225 D3)
)

// ErrOldSigningDefault is a tool that still sets one of go/signing/verify's
// Default variables, which gtb no longer reads. Running on would silently drop
// the signing posture the variable asked for (spec 0225 D3).
var ErrOldSigningDefault = errors.NewSentinel("gtb.root.old_signing_default",
	"a go/signing/verify Default variable is set, which gtb no longer reads")

type oldSigningDefaults struct {
	requireSignature          bool
	keySource                 string
	requireExternalCrosscheck bool
	externalKeyEmail          string
}

func currentOldSigningDefaults() oldSigningDefaults {
	return oldSigningDefaults{
		requireSignature:          signingdefaults.DefaultRequireSignature,
		keySource:                 signingdefaults.DefaultKeySource,
		requireExternalCrosscheck: signingdefaults.DefaultRequireExternalCrosscheck,
		externalKeyEmail:          signingdefaults.DefaultExternalKeyEmail,
	}
}

// refuseOldSigningDefaults compares old with go/signing v0.16.0's own defaults.
func refuseOldSigningDefaults(old oldSigningDefaults) error {
	var set []string

	if old.requireSignature {
		set = append(set, "DefaultRequireSignature = true: set props.Tool.Signing.RequireSignature")
	}

	if old.keySource != "both" {
		set = append(set, fmt.Sprintf("DefaultKeySource = %q: set props.Tool.Signing.KeySource", old.keySource))
	}

	if old.requireExternalCrosscheck {
		set = append(set, "DefaultRequireExternalCrosscheck = true: set props.Tool.Signing.RequireExternalCrosscheck")
	}

	if old.externalKeyEmail != "" {
		set = append(set, fmt.Sprintf("DefaultExternalKeyEmail = %q: set props.Tool.Signing.ExternalKeyEmail", old.externalKeyEmail))
	}

	if len(set) == 0 {
		return nil
	}

	return errors.WithHint(
		errors.Wrap(ErrOldSigningDefault, strings.Join(set, "; ")),
		"Move each setting from go/signing/verify onto the tool's props.Tool.Signing. A generated project gets this from `gtb regenerate project`.",
	)
}
