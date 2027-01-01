package config

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/huh/v2"
	"github.com/spf13/afero"
	"github.com/spf13/cobra"

	cfg "gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/redact"

	"gitlab.com/phpboyscout/go-tool-base/internal/secretname"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// setArgCount is the exact number of positional arguments required by "config set".
const setArgCount = 2

// NewCmdSet returns the "config set <key> <value>" subcommand. The masker hides
// a credential in the line that confirms the write. A nil masker means the one
// the config command uses.
func NewCmdSet(props *p.Props, masker *Masker) *cobra.Command {
	masker = orToolMasker(props, masker)

	cmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a configuration value",
		Long: `Write a single configuration value by its dot-notation key.

The value is type-coerced: booleans (true/false) and integers are stored as
their native types; everything else is stored as a string.`,
		Args: cobra.ExactArgs(setArgCount),
		RunE: func(cmd *cobra.Command, args []string) error {
			key, rawVal := args[0], args[1]

			if props.Config == nil {
				return errors.New("no configuration loaded")
			}

			// The default config dir may not exist yet (tools without
			// InitCmd); a missing file is a target Apply creates, but its
			// directory must exist.
			ensureDefaultConfigDir(props)

			change := cfg.Set(key, coerceValue(rawVal))

			if target := routeAroundProjectFile(props, key, &change); target != "" {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "writing %s to %s: %s keeps it out of project-local config files\n",
					key, target, props.Tool.Name)
			}

			// Writing a recognised credential into a project-local config file
			// risks committing the secret to version control. Warn — and, when
			// interactive, ask to confirm — but never block: a project-local
			// secret can be legitimate.
			proceed, err := confirmSensitiveProjectLocalWrite(cmd, props, key, rawVal, change)
			if err != nil {
				return err
			}

			if !proceed {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "aborted")

				return nil
			}

			trust := watchTrust(props)

			if err := applyAndHarden(cmd.Context(), props, change); err != nil {
				return persistError(err, setup.ConfigDir(props.Tool))
			}

			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "set %s = %v\n", key, masker.MaskTree(key, rawVal))
			trust.report(cmd.ErrOrStderr(), props)

			return nil
		},
	}

	return cmd
}

// ensureDefaultConfigDir creates the tool's default config directory so a
// write routed to the default path has somewhere to land. Best-effort: a
// custom --config path's directory already exists, because its file loaded.
func ensureDefaultConfigDir(props *p.Props) {
	_, _ = setup.EnsureDefaultConfigDir(writableFS(props), props.Tool)
}

// applyAndHarden commits changes through the store, then re-asserts owner-only
// (0600) permissions on every file the write touched.
//
// go/config preserves an existing file's mode on write — it treats the mode as
// the owner's choice and refuses to quietly tighten it. GTB's policy is
// stricter: a config file routinely holds credentials and must never be group-
// or world-readable (the R4 hardening invariant the setup wizards enforce), so
// the credential-writing commands re-tighten after every write. A file created
// fresh is already 0600, making the chmod idempotent, and it is best-effort
// because some filesystems (afero memfs) don't track modes.
//
// The plan is taken only to learn the target files; a planning error must not
// mask an otherwise successful write, so hardening is skipped rather than made
// fatal in that case.
func applyAndHarden(ctx context.Context, props *p.Props, changes ...cfg.Change) error {
	plan, planErr := props.Config.Plan(changes...)

	if _, err := props.Config.Apply(ctx, changes...); err != nil {
		return err
	}

	if planErr != nil {
		// The write already succeeded; the plan is only used to locate the
		// files to re-harden, so a planning failure just skips hardening rather
		// than reporting a write error that did not happen.
		return nil //nolint:nilerr // deliberate: planErr must not mask a successful Apply
	}

	fs := writableFS(props)
	seen := make(map[string]bool, len(plan.Operations))

	for _, op := range plan.Operations {
		path := op.Target.Name
		if path == "" || seen[path] {
			continue
		}

		seen[path] = true

		_ = fs.Chmod(path, writtenConfigFilePerm)
	}

	return nil
}

// confirmSensitiveProjectLocalWrite guards a credential write that would land
// in a project-local config file — the committable ".<tool>.yaml" at a repo
// root, which the store routes to ahead of the user's private config when one
// is present. It returns whether the write should proceed.
//
// The write is never blocked outright: a project-local secret can be
// deliberate. When it is a recognised credential, the user is warned; if the
// session is interactive they are asked to confirm, and a decline aborts.
// A non-interactive session cannot be prompted, so it proceeds after the
// warning — CI and scripts are not held hostage to a TTY.
func confirmSensitiveProjectLocalWrite(cmd *cobra.Command, props *p.Props, key, value string, change cfg.Change) (bool, error) {
	target := plannedWriteTarget(props, change)
	if !isProjectLocalConfig(target, props.Tool.Name) || !isSensitiveWrite(key, value) {
		return true, nil
	}

	w := cmd.ErrOrStderr()
	_, _ = fmt.Fprintf(w, "\nWarning: %q looks like a credential and would be written to\n  %s\n", key, target)
	_, _ = fmt.Fprintln(w, "a project-local config file that may be committed to version control.")
	_, _ = fmt.Fprintln(w, "Prefer env-var or OS-keychain storage (see the tool's `init`), or write it to")
	_, _ = fmt.Fprintln(w, "your private config with an explicit --config path.")
	_, _ = fmt.Fprintln(w)

	if !props.GetIO().Interactive() {
		_, _ = fmt.Fprintln(w, "Proceeding (non-interactive); re-run in a terminal to be asked to confirm.")

		return true, nil
	}

	var confirmed bool

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Write this credential to the project-local config file?").
				Affirmative("Yes, write it").
				Negative("No, cancel").
				Value(&confirmed),
		),
	).WithTheme(setup.FormTheme())
	if err := setup.RunForm(cmd.Context(), props, form); err != nil {
		return false, errors.Wrap(err, "confirmation cancelled")
	}

	return confirmed, nil
}

// routeAroundProjectFile pins the write of a key no project file may set to
// the highest writable layer that is not one, when routing would otherwise put
// it in a project file (spec 0231 D4). It returns the file it pinned to, or ""
// when the change is left to routing.
func routeAroundProjectFile(props *p.Props, key string, change *cfg.Change) string {
	if !props.Tool.Config.DeniesFromProject(key, change.Value) {
		return ""
	}

	if !isProjectLocalConfig(plannedWriteTarget(props, *change), props.Tool.Name) {
		return ""
	}

	targets := props.Config.WritableTargets()
	for i := len(targets) - 1; i >= 0; i-- {
		if !isProjectLocalConfig(targets[i].Name, props.Tool.Name) {
			target := targets[i]
			change.Target = &target

			return target.Name
		}
	}

	return ""
}

// plannedWriteTarget returns the file a change would be routed to, or "" when
// the store cannot plan it. Unlike resolveWritableConfigPath's new-key probe,
// this routes the actual change, so a key that already lives in a lower-
// precedence file reports that file.
func plannedWriteTarget(props *p.Props, change cfg.Change) string {
	if props.Config == nil {
		return ""
	}

	plan, err := props.Config.Plan(change)
	if err != nil || len(plan.Operations) == 0 {
		return ""
	}

	return plan.Operations[0].Target.Name
}

// isProjectLocalConfig reports whether path is a project-local config file,
// ".<tool>" in any format — the repo-root layer discovered by walking up from
// the working directory. The global config file is named config.<ext>, so the
// base name cleanly distinguishes the two regardless of directory.
func isProjectLocalConfig(path, toolName string) bool {
	return path != "" && setup.IsProjectConfigName(path, toolName)
}

// isSensitiveWrite reports whether writing value under key would place a
// credential in the file. Two independent signals: the value matches a known
// credential shape (redact rewrites it — sk-/ghp_/AIza/glpat- prefixes, JWTs,
// long opaque tokens, or it names a secret itself), or the key does: a
// literal-credential slot (the migrate catalogue) or a secret's name. The value
// signal catches secrets under a downstream tool's own keys; the key signal
// catches a short or unusual secret. Reference-mode keys (.env, .keychain) hold an env-var
// name or keychain locator, not a secret, so neither signal fires for them.
func isSensitiveWrite(key, value string) bool {
	if redact.String(value) != value || namesSecret(value) {
		return true
	}

	return isKnownCredentialKey(key) || secretname.IsKey(key)
}

// isKnownCredentialKey reports whether key is one GTB recognises as holding a
// literal credential — the catalogue config migrate scans, including the
// Bitbucket dual-credential pair whose halves live outside knownCredentials.
// It matches in any case: in an exact-mode tool GitHub.Auth.Value is not the
// key GTB reads, but a value under it is still a secret (spec 0209 D5).
func isKnownCredentialKey(key string) bool {
	_, ok := knownCredential(strings.ToLower(key))

	return ok
}

// resolveWritableConfigPath returns the file a config write would land in, or
// the user's default config path when the store has no writable layer. The
// answer comes from planning a probe Set against the store — the same routing
// Apply uses — so a declared-but-not-yet-created config file is reported
// correctly rather than falling back to whichever file happened to load.
func resolveWritableConfigPath(props *p.Props) string {
	if props.Config != nil {
		if plan, err := props.Config.Plan(cfg.Set("gtb.write-probe", true)); err == nil && len(plan.Operations) > 0 {
			return plan.Operations[0].Target.Name
		}
	}

	dir := setup.ConfigDir(props.Tool)
	if dir == "" {
		return ""
	}

	return filepath.Join(dir, props.Tool.ConfigFilename())
}

// persistError says why a write fell through to the system-wide file, which an
// ordinary user usually cannot write, when there is no per-user one.
func persistError(err error, configDir string) error {
	wrapped := errors.Wrap(err, "persisting config value")
	if configDir != "" {
		return wrapped
	}

	return errors.WithHint(wrapped, "No home directory was found, from HOME or the user's account, so there is no "+
		"per-user config file. Set HOME to an existing directory, or name a file with --config.")
}

// writableFS returns props.FS, defaulting to the real OS filesystem.
func writableFS(props *p.Props) afero.Fs {
	if props.FS != nil {
		return props.FS
	}

	return afero.NewOsFs()
}

// coerceValue attempts to parse s as bool then int64; falls back to string.
func coerceValue(s string) any {
	if b, err := strconv.ParseBool(s); err == nil {
		return b
	}

	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}

	return s
}
