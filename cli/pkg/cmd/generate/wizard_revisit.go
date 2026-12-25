package generate

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"gitlab.com/phpboyscout/go/errors"

	icmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// WizardOptions drives `gtb wizard`: the generation wizard over an existing
// project's manifest (spec 0197 D13).
type WizardOptions struct {
	Path      string
	Overwrite string // what to do with a file edited by hand: ask when empty
	DryRun    bool

	// runForm runs the wizard for the loaded options; the default is the
	// interactive form, and tests inject an answerer.
	runForm func(*SkeletonOptions) error
}

// NewCmdWizard returns `gtb wizard [--dry-run]`.
func NewCmdWizard(p *props.Props) *setup.Command {
	opts := &WizardOptions{}

	cmd := &cobra.Command{
		Use:   "wizard",
		Short: "Revisit a generated project's settings with the generation wizard",
		Long: `Run the generation wizard again over this project's .gtb/manifest.yaml. Every
page is pre-filled from the manifest; accept a page to keep it, change an
answer to change the setting. The name is shown, not asked. Ticking a feature
shows its pages in the same run; unticking one clears that page's answers.

What the wizard writes is validated the way the flags are validated, and the
generated files are brought into line in the same run, so no regenerate is
needed afterwards. Requires an interactive terminal.`,
		Example: `  gtb wizard
  gtb wizard --dry-run     # show which settings would change, write nothing`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.Run(cmd.Context(), p, cmd.OutOrStdout())
		},
	}

	cmd.Flags().StringVarP(&opts.Path, "path", "p", ".", "Path to project root")
	icmd.AddOverwriteFlag(cmd, &opts.Overwrite)
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Show which settings would change and write nothing")

	return setup.Wrap("", cmd)
}

const needsTerminalHint = "gtb wizard needs a terminal, or --accessible for line prompts on a piped stdin; use gtb set <path> <value> in a script."

// run runs the injected answerer, or the form. A stdin that is neither a
// terminal nor accessible is refused before the form opens; a form that still cannot
// open a TTY (stdin is /dev/null, which stats as a character device) gets the
// same hint on its error.
func (o *WizardOptions) run(ctx context.Context, p *props.Props, so *SkeletonOptions) error {
	if o.runForm != nil {
		return o.runForm(so)
	}

	if !promptable(p) {
		return errors.WithHint(ErrNonInteractive, needsTerminalHint)
	}

	if err := so.runWizard(ctx, p); err != nil {
		if errors.Is(err, setup.ErrInputEnded) {
			return err // the prompts ran; the answers did not
		}

		return errors.WithHint(err, needsTerminalHint)
	}

	return nil
}

// Run loads the manifest into the wizard, runs it, and applies the answers.
func (o *WizardOptions) Run(ctx context.Context, p *props.Props, out io.Writer) error {
	o.Path = icmd.ResolveProjectPath(p, o.Path)

	g, err := icmd.NewGenerator(p, o.Path, o.Overwrite)
	if err != nil {
		return err
	}

	before, err := g.LoadManifest()
	if err != nil {
		return err
	}

	rules, err := generator.LoadIgnoreRules(p.FS, o.Path)
	if err != nil {
		return err
	}

	so := optionsFromManifest(*before, rules)
	so.Path = o.Path

	if err := o.run(ctx, p, so); err != nil {
		return err
	}

	so.Repo, so.Host = normalizeRepoHost(so.Repo, so.Host)

	if err := so.validateFields(); err != nil {
		return err
	}

	cfg := so.skeletonConfig(before.Properties.Templates)

	if o.DryRun {
		return so.printDryRun(out, before, cfg)
	}

	if err := g.ApplyAuthorSettings(ctx, cfg); err != nil {
		return err
	}

	return applyMCPSurface(ctx, g, so.mcpSurfaceChanges())
}

// applyMCPSurface turns the changed ticks off, then on, the way gtb disable mcp
// and gtb enable mcp do. A kept cmd.go costs that command its change and no
// other.
func applyMCPSurface(ctx context.Context, g *generator.Generator, changes []mcpSurfaceChange) error {
	on, off := mcpTurned(changes)

	var kept error

	for _, step := range []struct {
		paths   []string
		exposed bool
	}{{off, false}, {on, true}} {
		if len(step.paths) == 0 {
			continue
		}

		_, err := g.SetMCPExposure(ctx, step.paths, step.exposed, generator.MCPExposureOptions{})
		if err != nil && !errors.Is(err, generator.ErrCommandFileKept) {
			return err
		}

		kept = errors.Join(kept, err)
	}

	return kept
}

func (o *SkeletonOptions) printDryRun(out io.Writer, before *generator.Manifest, cfg generator.SkeletonConfig) error {
	after := *before
	if err := generator.ApplyAuthorSettingsTo(&after, cfg); err != nil {
		return err
	}

	diff := generator.DiffAuthorSettings(before, &after)
	for _, change := range o.mcpSurfaceChanges() {
		diff = append(diff, change.describe())
	}

	if len(diff) == 0 {
		_, _ = fmt.Fprintln(out, "no changes")

		return nil
	}

	_, _ = fmt.Fprintln(out, "would change:\n  "+strings.Join(diff, "\n  "))

	return nil
}
