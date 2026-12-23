package generate

import (
	"context"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"

	icmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/internal/formpage"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

type AddFlagOptions struct {
	CommandName string
	FlagName    string
	FlagType    string
	Description string
	Persistent  bool
	Shorthand   string
	Path        string
	Overwrite   generator.OverwriteMode

	shared *SharedFlags
}

func NewCmdAddFlag(p *props.Props, shared *SharedFlags) *cobra.Command {
	opts := AddFlagOptions{shared: shared}

	var overwrite string

	cmd := &cobra.Command{
		Use:   "add-flag",
		Short: "Add a new flag to an existing command",
		Long: `Add a new flag to an existing command in the current project.

The target command is addressed by -c/--command. To target a nested
subcommand, pass the full slash-delimited command path (parent/child/leaf) —
NOT just the leaf name, and NOT a space- or dot-separated form:

  parent/child/leaf    a deep subcommand
  leaf                 only when it is a top-level command
  "reel create now"    rejected (space-joined)
  reel.now             rejected (dotted)

-p/--path is the filesystem project root (default "."), NOT a command path; it
tells gtb which project's .gtb/manifest.yaml to edit.

A cmd.go you keep (edited by hand, or covered by .gtb/ignore) records the flag
without adding it, and the run fails: --overwrite allow replaces an edited one.
A protected command is refused: unprotect it first.

Examples:
  # Add --verbose to the top-level 'deploy' command
  gtb generate add-flag -c deploy -n verbose -t bool -d "Verbose output"

  # Add --force to the 'now' command nested under 'reel/create'
  gtb generate add-flag -c reel/create/now -n force -t bool -d "Skip confirmation"

  # Add --output with a -o shorthand
  gtb generate add-flag -c deploy -n output -t string -d "Output path" -s o
`,
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := generator.ParseOverwriteMode(overwrite)
			if err != nil {
				return usageError(err)
			}

			opts.Overwrite = mode

			if err := opts.ValidateOrPrompt(cmd.Context(), p); err != nil {
				return usageError(err)
			}

			return opts.Run(cmd.Context(), p)
		},
	}

	cmd.Flags().StringVarP(&opts.CommandName, "command", "c", "", "Command to add the flag to; use a slash path (parent/child/leaf) for nested subcommands")
	cmd.Flags().StringVarP(&opts.FlagName, "name", "n", "", "Flag name")
	cmd.Flags().StringVarP(&opts.FlagType, "type", "t", "string", "Flag type (string, bool, int, float64, stringSlice, intSlice)")
	cmd.Flags().StringVarP(&opts.Description, "description", "d", "", "Flag description")
	cmd.Flags().BoolVar(&opts.Persistent, "persistent", false, "Make the flag persistent")
	cmd.Flags().StringVarP(&opts.Shorthand, "shorthand", "s", "", "Single-letter shorthand for the flag (e.g. v for -v)")
	cmd.Flags().StringVarP(&opts.Path, "path", "p", ".", "Filesystem project root directory (not a command path)")

	cmd.Flags().StringVar(&overwrite, "overwrite", "ask", icmd.OverwriteUsage)

	return cmd
}

func (o *AddFlagOptions) ValidateOrPrompt(ctx context.Context, p *props.Props) error {
	if o.CommandName != "" && o.FlagName != "" {
		return o.validateNonInteractive()
	}

	if !promptable(p) {
		return ErrNonInteractive
	}

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Command Name (e.g. kube/login)").
				Value(&o.CommandName).
				Validate(formpage.ValidateAnswer(&o.CommandName, func(s string) error {
					if s == "" {
						return ErrCommandNameRequired
					}

					return nil
				})),
			huh.NewInput().
				Title("Flag Name").
				Value(&o.FlagName).
				Validate(formpage.ValidateAnswer(&o.FlagName, func(s string) error {
					if s == "" {
						return ErrFlagNameRequired
					}

					return nil
				})),
			huh.NewSelect[string]().
				Title("Flag Type").
				Options(
					huh.NewOption("string", "string"),
					huh.NewOption("bool", "bool"),
					huh.NewOption("int", "int"),
					huh.NewOption("float64", "float64"),
					huh.NewOption("stringSlice", "stringSlice"),
					huh.NewOption("intSlice", "intSlice"),
				).
				Value(&o.FlagType),
			huh.NewInput().
				Title("Flag Description").
				Value(&o.Description),
			huh.NewInput().
				Title("Shorthand (single letter, optional)").
				Value(&o.Shorthand).
				Validate(formpage.ValidateAnswer(&o.Shorthand, generator.ValidateFlagShorthand)),
			huh.NewConfirm().
				Title("Persistent?").
				Value(&o.Persistent),
			huh.NewInput().
				Title("Path to project root").
				Value(&o.Path),
		),
	)

	return runForm(ctx, p, form)
}

// validateNonInteractive applies the same field rules the interactive
// wizard enforces (and more) when both --command and --name arrive from
// the command line. Without this gate a bad --type or --name flowed
// straight into the manifest and the generated Go identifiers; the
// command path is validated segment-by-segment the same way --parent is.
func (o *AddFlagOptions) validateNonInteractive() error {
	for _, seg := range strings.Split(strings.Trim(o.CommandName, "/"), "/") {
		if err := generator.ValidateCommandName(seg); err != nil {
			return err
		}
	}

	if err := generator.ValidateFlagName(o.FlagName); err != nil {
		return err
	}

	if err := generator.ValidateFlagType(o.FlagType); err != nil {
		return err
	}

	return generator.ValidateFlagShorthand(o.Shorthand)
}

func (o *AddFlagOptions) Run(ctx context.Context, p *props.Props) error {
	o.Path = icmd.ResolveProjectPath(p, o.Path)

	m, err := o.loadManifest(p)
	if err != nil {
		return err
	}

	pathParts := strings.Split(strings.Trim(o.CommandName, "/"), "/")

	cmd, parentPath, err := findCommand(m.Commands, pathParts, []string{})
	if err != nil {
		return err
	}

	if cmd.Protected != nil && *cmd.Protected {
		return errors.Wrap(generator.ErrCommandProtected, o.CommandName)
	}

	if err := generator.ValidateArgs(cmd.Args); err != nil {
		return err
	}

	o.updateCommandFlag(cmd)

	gen := generator.New(p, &generator.Config{Path: o.Path, Overwrite: o.Overwrite, DryRun: o.shared.dryRun()})

	write := func() error {
		if err := o.saveManifest(p, m, pathParts, *cmd); err != nil {
			return err
		}

		return o.regenerateCommand(ctx, gen, cmd, parentPath)
	}

	if o.shared.dryRun() {
		return gen.Preview(ctx, write)
	}

	if err := write(); err != nil {
		return err
	}

	p.Logger.Info("added flag to command", "flag", o.FlagName, "command", o.CommandName)

	return nil
}

func (o *AddFlagOptions) loadManifest(p *props.Props) (*generator.Manifest, error) {
	manifestPath := generator.ManifestPathFor(o.Path)

	if _, err := p.FS.Stat(manifestPath); os.IsNotExist(err) {
		return nil, errors.Wrapf(generator.ErrNotGoToolBaseProject, "at %q", o.Path)
	}

	return generator.DecodeManifestFile(p.FS, manifestPath)
}

func (o *AddFlagOptions) updateCommandFlag(cmd *generator.ManifestCommand) {
	found := false

	for i, f := range cmd.Flags {
		if f.Name == o.FlagName {
			cmd.Flags[i].Type = o.FlagType
			cmd.Flags[i].Description = generator.MultilineString(o.Description)
			cmd.Flags[i].Persistent = o.Persistent
			cmd.Flags[i].Shorthand = o.Shorthand
			found = true

			break
		}
	}

	if !found {
		cmd.Flags = append(cmd.Flags, generator.ManifestFlag{
			Name:        o.FlagName,
			Type:        o.FlagType,
			Description: generator.MultilineString(o.Description),
			Persistent:  o.Persistent,
			Shorthand:   o.Shorthand,
		})
	}
}

func (o *AddFlagOptions) saveManifest(p *props.Props, m *generator.Manifest, pathParts []string, cmd generator.ManifestCommand) error {
	if !updateCommandMetadataRecursive(&m.Commands, pathParts, cmd) {
		return errors.Newf("%w for command %s", ErrUpdateManifestFailed, o.CommandName)
	}

	if err := generator.CheckFlagsHooks(m); err != nil {
		return err
	}

	return generator.EncodeManifestFile(p.FS, generator.ManifestPathFor(o.Path), m)
}

// regenerateCommand renders from the full manifest record, because a partial one
// drops the command's aliases, other flags and hooks.
func (o *AddFlagOptions) regenerateCommand(ctx context.Context, gen *generator.Generator, cmd *generator.ManifestCommand, parentPath []string) error {
	edit := generator.CommandEdit{
		Unchanged: "its flag " + o.FlagName,
		Apply:     "the same gtb generate add-flag with --overwrite allow",
	}

	err := gen.RegenerateEditedCommand(ctx, *cmd, parentPath, edit)
	if err == nil || errors.Is(err, generator.ErrCommandFileKept) {
		return err
	}

	return errors.Newf("failed to regenerate command files: %w", err)
}

func findCommand(commands []generator.ManifestCommand, path []string, currentPath []string) (*generator.ManifestCommand, []string, error) {
	head, tail, ok := splitHead(path)
	if !ok {
		return nil, nil, ErrEmptyCommandPath
	}

	for _, cmd := range commands {
		if cmd.Name == head {
			if len(tail) == 0 {
				return &cmd, currentPath, nil
			}

			return findCommand(cmd.Commands, tail, append(currentPath, cmd.Name))
		}
	}

	return nil, nil, errors.WithHintf(
		errors.Newf("%w: %s", ErrCommandNotFound, strings.Join(path, "/")),
		"Target nested subcommands with the full slash-delimited path, e.g. -c parent/%s. "+
			"A leaf name alone only resolves a top-level command (not a space- or dot-separated form).",
		head,
	)
}

func updateCommandMetadataRecursive(commands *[]generator.ManifestCommand, path []string, updatedCmd generator.ManifestCommand) bool {
	head, tail, ok := splitHead(path)
	if !ok {
		return false
	}

	for i := range *commands {
		if (*commands)[i].Name == head {
			if len(tail) == 0 {
				(*commands)[i] = updatedCmd

				return true
			}

			return updateCommandMetadataRecursive(&(*commands)[i].Commands, tail, updatedCmd)
		}
	}

	return false
}

// splitHead returns a command path's first segment and the rest, and false
// for an empty path.
func splitHead(path []string) (string, []string, bool) {
	for i, seg := range path {
		return seg, path[i+1:], true
	}

	return "", nil, false
}
