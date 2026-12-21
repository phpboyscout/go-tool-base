package generate

import (
	"strings"

	"charm.land/huh/v2"
	"gitlab.com/phpboyscout/go/errorhandling"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
)

var (
	ErrCommandNameRequired      = errors.NewSentinel("gtb.generate.command_name_required", "command name is required")
	ErrFlagNameRequired         = errors.NewSentinel("gtb.generate.flag_name_required", "flag name is required")
	ErrNameRequired             = errors.NewSentinel("gtb.generate.name_required", "name is required")
	ErrRepositoryRequired       = errors.NewSentinel("gtb.generate.repository_required", "repository is required")
	ErrEmptyCommandPath         = errors.NewSentinel("gtb.generate.empty_command_path", "empty command path")
	ErrCommandNotFound          = errors.NewSentinel("gtb.generate.command_not_found", "command not found in manifest")
	ErrUpdateManifestFailed     = errors.NewSentinel("gtb.generate.update_manifest_failed", "failed to update manifest")
	ErrNonInteractive           = errors.NewSentinel("gtb.generate.non_interactive", "non-interactive mode detected, missing required flags: run from a terminal, pass the answers as flags, or add --accessible (GTB_ACCESSIBLE=true) for line prompts on a piped stdin")
	ErrInvalidOverwriteValue    = errors.NewSentinel("gtb.generate.invalid_overwrite_value", "invalid --overwrite value: must be allow, deny, or ask")
	ErrInvalidSigningKeySource  = errors.NewSentinel("gtb.generate.invalid_signing_key_source", "invalid --signing-key-source: must be embedded, external, or both")
	ErrInvalidSigningBackend    = errors.NewSentinel("gtb.generate.invalid_signing_backend", "invalid --signing-backend: not a backend sigillum signs with")
	ErrGitFlagsConflict         = errors.NewSentinel("gtb.generate.git_flags_conflict", "conflicting flags: --no-git skips the initial commit that --push would publish")
	ErrModuleRequired           = errors.NewSentinel("gtb.generate.module_required", "a project that is not hosted on a forge needs --module")
	ErrReleaseChannelRequired   = errors.NewSentinel("gtb.generate.release_channel_required", "self-update needs a release channel: the project's forge (--release-channel forge, hosted projects only) or a static location (--release-channel static --release-base-url <https URL>), or drop update from --features")
	ErrReleaseBaseURLRequired   = errors.NewSentinel("gtb.generate.release_base_url_required", "the static release channel needs the location its releases are published under: --release-base-url <https URL>")
	ErrReleaseBaseURLNotStatic  = errors.NewSentinel("gtb.generate.release_base_url_not_static", "--release-base-url is read only with --release-channel static")
	ErrHelpChannelRequired      = errors.NewSentinel("gtb.generate.help_channel_required", "a help channel type needs its channel: --slack-channel for slack, --teams-channel for teams")
	ErrSigningKeyWithoutSigning = errors.NewSentinel("gtb.generate.signing_key_without_signing", "--signing-key-id wires the release pipeline's signs block, which needs --signing (or --signing-email)")
	ErrMCPPageLoading           = errors.NewSentinel("gtb.generate.mcp_page_loading", "the list is catching up with the features you chose: press Enter again")
)

// usageError marks what ValidateOrPrompt refused as a usage error, so the
// process exits errorhandling.ExitCodeUsage as the reference promises rather
// than the generic 1. A refusal is a missing or invalid input: the generator's
// ErrInvalidInput, or one of this package's own sentinels. A wizard the user
// cancelled is neither, and nor is a failure past validation.
func usageError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, huh.ErrUserAborted):
		return err
	case errors.Is(err, generator.ErrInvalidInput), isGenerateRefusal(err):
		return errorhandling.WithExitCode(err, errorhandling.ExitCodeUsage)
	default:
		return err
	}
}

// isGenerateRefusal reports whether err is one of this package's own refusals
// (every sentinel here is one, by construction).
func isGenerateRefusal(err error) bool {
	return strings.HasPrefix(errors.KindOf(err), "gtb.generate.")
}
