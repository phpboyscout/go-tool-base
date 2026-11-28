package root

import (
	"embed"
	"encoding/base64"
	"os"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/root"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	ver "gitlab.com/phpboyscout/go-tool-base/pkg/version"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/annotate"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/attach"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/detach"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/disable"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/enable"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/generate"
	ignorecmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/ignore"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/regenerate"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/remove"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/settings"
	tmplcmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/template"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/trustkeys"

	// Register telemetry initialiser with the setup system.
	_ "gitlab.com/phpboyscout/go-tool-base/pkg/setup/telemetry"

	// gtb's own init question on AI generation (spec 0211 D5).
	_ "gitlab.com/phpboyscout/go-tool-base/cli/pkg/aigeneration"
)

//go:embed all:assets
var assets embed.FS

const otelInstanceID = "1576673"

// otelAuth is injected at compile time via ldflags as a pre-encoded
// base64("<instanceID>:<token>") string. For local development, the
// OTEL_API_KEY env var can supply the raw token — init() encodes it.
var otelAuth string

func init() {
	otelAuth = otelAuthFrom(os.Getenv("OTEL_API_KEY"), otelAuth)
}

// otelAuthFrom prefers a raw OTEL_API_KEY token, encoded with the instance ID,
// over the compiled-in value.
func otelAuthFrom(raw, compiled string) string {
	if raw == "" {
		return compiled
	}

	return base64.StdEncoding.EncodeToString([]byte(otelInstanceID + ":" + raw))
}

// NewCmdRoot builds gtb's own root through props.New, the one construction
// path (spec 0199 D4). The error is a contract violation in this file (an
// unnamed tool, an undeclared feature enabled) and main exits 2 on it.
func NewCmdRoot(v ver.Info) (*setup.Command, *props.Props, error) {
	l := logger.NewCharm(os.Stderr, logger.WithTimestamp(true))

	tool := props.Tool{
		Name:        "gtb",
		Summary:     "The gtb CLI",
		Description: "A CLI tool for managing and generating gtb projects.",
		// gtb self-updates from the static release channel (spec 0203 D11):
		// the pointer and per-tag manifests its own release publishes to the
		// store. No forge is consulted, so a gtb whose forge adapters or
		// configuration are broken can still pull its own fix.
		ReleaseSource: props.ReleaseSource{
			Type:    props.ReleaseSourceStatic,
			BaseURL: "https://pkg.phpboyscout.uk/go-tool-base",
		},
		Features: props.SetFeatures(
			props.Disable(props.InitCmd),
			props.Enable(props.AiCmd),
			props.Enable(props.TelemetryCmd),
		),
		// The framework default is disabled (opt-in); the gtb CLI itself
		// prompts so its users are nudged to upgrade without being blocked.
		UpdatePolicy: props.UpdatePolicyPrompt,
		EnvPrefix:    "GTB",
		Telemetry: props.TelemetryConfig{
			OTelEndpoint: "https://otlp-gateway-prod-gb-south-1.grafana.net/otlp",
			OTelHeaders: map[string]string{
				"Authorization": "Basic " + otelAuth,
			},
		},
		// Embedded release public key(s) for self-update signature
		// verification. Empty until a key is added under
		// internal/trustkeys/keys/*.asc — see phase2-signing-prep.md.
		Signing: props.SigningConfig{
			EmbeddedKeys: trustkeys.Keys(),

			// The rotation-authority key is served in the same WKD bucket,
			// so it must be in the set for the cross-check to agree, but it
			// may never sign a release (#124).
			AnchorOnlyKeys: trustkeys.AuthorityKeys(),

			// Minisign keys that may sign a key-rotation manifest (spec 0101).
			RotationAuthorityKeys: trustkeys.RotationAuthorityKeys(),

			// GoReleaser has always produced checksums.txt on every
			// release, so gtb fails closed: a future release with a
			// broken pipeline aborts the update with an actionable
			// error rather than quietly installing an unverified
			// binary. Runtime `update.require_checksum` still wins.
			RequireChecksum: props.BoolPtr(true),

			// Every release since v0.12.2 is signed, so gtb fails closed on
			// an update with no valid signature. Runtime
			// `update.require_signature` still wins.
			RequireSignature: props.BoolPtr(true),

			// Cross-checks the embedded key against the copy WKD serves.
			// Without it the default key source "both" has no external leg
			// and verification is embedded-only.
			ExternalKeyEmail: "release-v2@phpboyscout.uk",
		},
	}

	p, err := props.New(tool, l, afero.NewOsFs(),
		props.WithAssets(props.NewAssets(props.AssetMap{"root": &assets})),
		props.WithVersion(v),
	)
	if err != nil {
		return nil, nil, err
	}

	// Create root command using the library functionality, with gtb-specific
	// subcommands registered through the new composed Register pipeline so they
	// pick up global middleware automatically.
	rootCmd := root.NewCmdRoot(p,
		generate.NewCmdGenerate(p),
		remove.NewCmdRemove(p),
		regenerate.NewCmdRegenerate(p),
		enable.NewCmdEnable(p),
		disable.NewCmdDisable(p),
		annotate.NewCmdAnnotate(p),
		generate.NewCmdWizard(p),
		settings.NewCmdSet(p),
		settings.NewCmdUnset(p),
		settings.NewCmdGet(p),
		attach.NewCmdAttach(p),
		detach.NewCmdDetach(p),
		tmplcmd.NewCmdTemplate(p),
		ignorecmd.NewCmdIgnore(p),
	)

	return rootCmd, p, nil
}
