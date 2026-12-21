package regenerate

import "gitlab.com/phpboyscout/go/errors"

var ErrInvalidOverwriteValue = errors.NewSentinel("gtb.regenerate.invalid_overwrite_value", "invalid --overwrite value: must be allow, deny, or ask")

// ErrMCPFlagsWithDryRun is returned when --mcp-enable or --mcp-withhold meets
// --dry-run, since turning a command on or off writes the manifest.
var ErrMCPFlagsWithDryRun = errors.NewSentinel("gtb.regenerate.mcp_flags_with_dry_run",
	"--mcp-enable and --mcp-withhold write the manifest, so they cannot run with --dry-run")
