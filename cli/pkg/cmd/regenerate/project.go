package regenerate

import (
	"context"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"

	icmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

type ProjectOptions struct {
	// shared carries `regenerate`'s persistent flags, injected by the
	// constructor rather than read from package state.
	shared *SharedFlags

	Path       string
	Force      bool
	Overwrite  string
	UpdateDocs bool
	NoVerify   bool
	// MCPEnable and MCPWithhold are command paths to turn on and off the MCP
	// surface before regenerating, as gtb enable mcp and gtb disable mcp do.
	MCPEnable, MCPWithhold []string
}

func NewCmdProject(p *props.Props, shared *SharedFlags) *cobra.Command {
	opts := ProjectOptions{shared: shared}

	cmd := &cobra.Command{
		Use:   "project",
		Short: "Regenerate project from manifest",
		Long: `Regenerate all command registration files (cmd.go) based on the manifest.yaml.
Does not overwrite implementation files (main.go) unless --force is provided.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.Run(cmd.Context(), p)
		},
	}

	cmd.Flags().StringVarP(&opts.Path, "path", "p", ".", "Path to project root")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "Overwrite existing main.go implementation files")
	cmd.Flags().StringVar(&opts.Overwrite, "overwrite", "ask", "How to handle file conflicts: allow, deny, or ask")
	cmd.Flags().BoolVar(&opts.UpdateDocs, "update-docs", false, "Rewrite existing documentation with a model (spends API credit; implies --ai for the docs step)")
	cmd.Flags().StringArrayVar(&opts.MCPEnable, "mcp-enable", nil, "Put the command at this slash path on the MCP tool surface before regenerating (repeatable)")
	cmd.Flags().StringArrayVar(&opts.MCPWithhold, "mcp-withhold", nil, "Take the command at this slash path off the MCP tool surface before regenerating (repeatable)")
	cmd.Flags().BoolVar(&opts.NoVerify, "no-verify", false, "Skip go mod tidy and golangci-lint after regeneration (the run exits 0 unverified; without it a failed step exits 3)")

	return cmd
}

func (o *ProjectOptions) Run(ctx context.Context, p *props.Props) error {
	o.Path = icmd.ResolveProjectPath(p, o.Path)

	mode, err := generator.ParseOverwriteMode(o.Overwrite)
	if err != nil {
		return errors.Wrapf(ErrInvalidOverwriteValue, "%q", o.Overwrite)
	}

	o.Overwrite = string(mode)

	cfg := &generator.Config{
		Path:       o.Path,
		DryRun:     o.shared.dryRun(),
		Force:      o.Force,
		Overwrite:  generator.OverwriteMode(o.Overwrite),
		UpdateDocs: o.UpdateDocs,
		NoVerify:   o.NoVerify,
	}

	o.shared.apply(cfg)

	if err := generator.CheckAIFlags(cfg); err != nil {
		return err
	}

	gen := generator.New(p, cfg).EnableRealTemplateClone()

	if err := confirmTemplates(ctx, p, gen); err != nil {
		return err
	}

	kept := o.applyMCPFlags(ctx, p, gen, cfg.DryRun)
	if kept != nil && !errors.Is(kept, generator.ErrCommandFileKept) {
		return kept
	}

	if err := gen.RegenerateProject(ctx); err != nil {
		return err
	}

	return kept
}

// confirmTemplates asks about each remote source that a regenerate would fetch
// for the first time.
func confirmTemplates(ctx context.Context, p *props.Props, gen *generator.Generator) error {
	sources, err := gen.UnpinnedTemplateSources()
	if err != nil {
		return err
	}

	cfg := p.GetConfig()
	ci := cfg != nil && cfg.View().GetBool("ci")

	for _, ts := range sources {
		if err := icmd.ConfirmRemoteTemplate(ctx, p, ci, ts); err != nil {
			return err
		}
	}

	return nil
}

// applyMCPFlags turns the --mcp-withhold paths off, then the --mcp-enable paths
// on. A kept cmd.go fails the run as it fails gtb enable mcp, once the
// regeneration has done the rest.
func (o *ProjectOptions) applyMCPFlags(ctx context.Context, p *props.Props, gen *generator.Generator, dryRun bool) error {
	if len(o.MCPEnable) == 0 && len(o.MCPWithhold) == 0 {
		return nil
	}

	if dryRun {
		return errors.WithHint(ErrMCPFlagsWithDryRun, "Run gtb enable mcp or gtb disable mcp first, then regenerate with --dry-run.")
	}

	if err := generator.CheckMCPOnAndOff(o.MCPEnable, o.MCPWithhold); err != nil {
		return err
	}

	var kept error

	for _, step := range []struct {
		paths   []string
		exposed bool
	}{{o.MCPWithhold, false}, {o.MCPEnable, true}} {
		if len(step.paths) == 0 {
			continue
		}

		report, err := gen.SetMCPExposure(ctx, step.paths, step.exposed, generator.MCPExposureOptions{})
		if err != nil && !errors.Is(err, generator.ErrCommandFileKept) {
			return err
		}

		icmd.ReportMCPExposure(p, report, step.exposed)

		kept = errors.Join(kept, err)
	}

	return kept
}
