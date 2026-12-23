package remove

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	icmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

type CommandOptions struct {
	Name   string
	Path   string
	Parent string
	Force  bool
	DryRun bool
}

func NewCmdCommand(p *props.Props) *cobra.Command {
	opts := CommandOptions{}

	cmd := &cobra.Command{
		Use:   "command",
		Short: "Remove a command from the project",
		Long: `Remove a command from the project: filesystem cleanup, manifest update,
and parent de-registration.

The run is refused, and changes nothing, when it would delete a file that a
.gtb/ignore rule covers or that is not in the last commit. --force agrees to both,
but never to deleting a sealed file.

Examples:
  # Remove a command named 'test-command'
  gtb remove command --name test-command

  # Remove a subcommand 'child' under 'parent'
  gtb remove command --name child --parent parent

  # See what would be deleted
  gtb remove command --name test-command --dry-run

  # Remove a command and its uncommitted or ignored files
  gtb remove command --name secret --force
`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.Run(cmd.Context(), p, cmd.OutOrStdout())
		},
	}

	cmd.Flags().StringVarP(&opts.Name, "name", "n", "", "Command name (kebab-case)")
	cmd.Flags().StringVarP(&opts.Path, "path", "p", ".", "Path to project root")
	cmd.Flags().StringVar(&opts.Parent, "parent", "root", "Parent command name (default: root)")
	cmd.Flags().BoolVarP(&opts.Force, "force", "f", false, "Also delete files a .gtb/ignore rule covers and files not in the last commit; never a sealed file")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Print what would be deleted, or why it would be refused, and change nothing")

	_ = cmd.MarkFlagRequired("name")

	return cmd
}

func (o *CommandOptions) Run(ctx context.Context, p *props.Props, out io.Writer) error {
	// A CLI-typed name or parent path is a hard error when invalid — the
	// removal would otherwise flow into FS.RemoveAll under pkg/cmd.
	if err := generator.ValidateCommandName(o.Name); err != nil {
		return err
	}

	if err := generator.ValidateParentPath(o.Parent); err != nil {
		return err
	}

	o.Path = icmd.ResolveProjectPath(p, o.Path)

	cfg := &generator.Config{
		Name:   o.Name,
		Path:   o.Path,
		Parent: o.Parent,
		Force:  o.Force,
	}

	gen := generator.New(p, cfg)

	if o.DryRun {
		return gen.PreviewRemove(ctx, out)
	}

	return gen.Remove(ctx)
}
