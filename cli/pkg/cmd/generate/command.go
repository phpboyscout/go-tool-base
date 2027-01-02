package generate

import (
	"context"
	"fmt"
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

// flagFieldCount is the number of colon-separated fields in a serialised flag string.
const (
	flagFieldCount     = 8
	flagTypeIdx        = 1
	flagDescriptionIdx = 2
)

type CommandOptions struct {
	// shared carries `generate`'s persistent flags, injected by the
	// constructor rather than read from package state.
	shared *SharedFlags

	Name                 string
	Short                string
	Long                 string
	Path                 string
	WithAssets           bool
	Parent               string
	Args                 string
	ArgNames             []string
	ClearArgNames        bool
	Flags                []string
	AliasesInput         string // For form input
	Aliases              []string
	ScriptPath           string
	Prompt               string
	MaxSteps             int
	NonInteractive       bool
	PersistentPreRun     bool
	PreRun               bool
	FlagsHook            bool
	Force                bool
	WithInitializer      bool
	WithConfigValidation bool
	Protected            *bool
	MCPEnabled           *bool    // tri-state MCP exposure; nil = default (off)
	ExposeToMCP          bool     // interactive-form value; true = exposed
	Options              []string // For MultiSelect
	AddFlags             bool     // Whether to show the flag entry stage
	AddPrompt            bool     // Whether to show the AI prompt stage
}

// FlagFormInput holds data for a single flag collected via the interactive form.
type FlagFormInput struct {
	Name          string
	Type          string
	Description   string
	Persistent    bool
	Shorthand     string
	Required      bool
	Default       string
	DefaultIsCode bool
	AddAnother    bool
}

// toFlagString serializes a FlagFormInput to the colon-delimited format
// expected by the generator: name:type:desc:persistent:shorthand:required:default:defaultIsCode.
func (fi *FlagFormInput) toFlagString() string {
	return strings.Join([]string{
		fi.Name,
		fi.Type,
		fi.Description,
		boolToStr(fi.Persistent),
		fi.Shorthand,
		boolToStr(fi.Required),
		fi.Default,
		boolToStr(fi.DefaultIsCode),
	}, ":")
}

func boolToStr(b bool) string {
	if b {
		return "true"
	}

	return "false"
}

func NewCmdCommand(p *props.Props, shared *SharedFlags) *cobra.Command {
	opts := CommandOptions{shared: shared}

	var (
		protectedFlag  bool
		mcpEnabledFlag bool
	)

	cmd := &cobra.Command{
		Use:   "command",
		Short: "Generate a new command or subcommand",
		Long: `Generate a new command or subcommand with boilerplate code.

--parent names the command to nest the new command under. For deep nesting,
pass the full slash-delimited path to the parent (parent/child); the new
command is created as its leaf. --path is the filesystem project root (default
"."), not a command path.

Examples:
  # Generate a command named 'login' in the current project
  gtb generate command --name login --short "Login to the system"

  # Generate a subcommand 'list' under 'login'
  gtb generate command --name list --parent login --short "List sessions"

  # Generate 'leaf' nested under the existing 'gala/mid' path
  gtb generate command --name leaf --parent gala/mid --short "Deeply nested"

  # Generate a command with flags and assets
  gtb generate command -n serve -f "port:int:Port to listen on" --assets

  # Generate a command from a script (e.g., bash)
  # A model converts the script to Go code, and an autonomous agent verifies it.
  # --script and --prompt are themselves the ask, so no --ai is needed.
  gtb generate command -n backup --script ./backup.sh

  # Write the command's docs with a model as well (spends API credit)
  gtb generate --ai command -n serve

  # Create a command and add the .gtb/ignore rule that keeps its files
  gtb generate command -n sensible --protected

  # Remove that rule and generate over the files
  gtb generate command -n sensible --protected=false --force

  # Generate a command that AI assistants can run as an MCP tool
  gtb generate command -n status --mcp-enabled
`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := opts.ValidateOrPrompt(cmd.Context(), p); err != nil {
				return usageError(err)
			}

			// Handle tri-state protected flag
			if cmd.Flags().Changed("protected") {
				opts.Protected = &protectedFlag
			}

			// Handle tri-state mcp-enabled flag (omitted = nil = default off)
			if cmd.Flags().Changed("mcp-enabled") {
				opts.MCPEnabled = &mcpEnabledFlag
			}

			return opts.Run(cmd.Context(), p)
		},
	}

	cmd.Flags().StringVarP(&opts.Name, "name", "n", "", "Command name (kebab-case)")
	cmd.Flags().StringVarP(&opts.Short, "short", "s", "", "Short description")
	cmd.Flags().StringVarP(&opts.Long, "long", "l", "", "Long description")
	cmd.Flags().StringVarP(&opts.Path, "path", "p", ".", "Filesystem project root directory (not a command path)")
	cmd.Flags().BoolVar(&opts.WithAssets, "assets", false, "Include assets directory support")
	cmd.Flags().StringVar(&opts.Parent, "parent", "root", "Parent command to nest under; use a slash path (parent/child) for deep nesting (default: root)")
	cmd.Flags().StringVar(&opts.Args, "args", "", "Positional arguments (e.g. ExactArgs(1), ArbitraryArgs)")
	cmd.Flags().StringArrayVar(&opts.ArgNames, "arg-name", nil, "Name a positional argument in the usage line; repeat it for each one, in order")
	cmd.Flags().BoolVar(&opts.ClearArgNames, "clear-arg-names", false, "Drop the command's recorded argument names")
	cmd.Flags().StringArrayVarP(&opts.Aliases, "alias", "a", []string{}, "Aliases for the command")
	cmd.Flags().StringArrayVarP(&opts.Flags, "flag", "f", []string{}, "Flags definition (name:type:description:persistent:shorthand:required:default:defaultIsCode)")
	cmd.Flags().StringVar(&opts.ScriptPath, "script", "", "Path to a script to convert to Go (bash/python/js)")
	cmd.Flags().StringVar(&opts.Prompt, "prompt", "", "Natural language description or path to a file containing the description")
	cmd.Flags().IntVar(&opts.MaxSteps, "max-steps", 0, "Max repair-agent reasoning steps (0 = default 20); raise it for complex commands")
	cmd.Flags().BoolVar(&opts.NonInteractive, "non-interactive", os.Getenv("CI") != "", "Never pause for input: disables the repair agent's query_user tool (defaults true when CI is set)")
	cmd.Flags().BoolVar(&opts.PersistentPreRun, "persistent-pre-run", false, "Generate a PersistentPreRun hook")
	cmd.Flags().BoolVar(&opts.PreRun, "pre-run", false, "Generate a PreRun hook")
	cmd.Flags().BoolVar(&opts.FlagsHook, "flags-hook", false, "Generate a Flags hook, called while the command is built, that can add flags to it")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "Overwrite existing files")
	cmd.Flags().BoolVar(&opts.WithInitializer, "with-initializer", false, "Generate an Initializer for this command")
	cmd.Flags().BoolVar(&opts.WithConfigValidation, "with-config-validation", false, "Generate a config validation stub for this command")
	cmd.Flags().BoolVar(&protectedFlag, "protected", false, "Add the .gtb/ignore rule that keeps the command's files as you write them, once it is generated. --protected=false removes that rule first, then generates")
	cmd.Flags().BoolVar(&mcpEnabledFlag, "mcp-enabled", false, "Put this command on the MCP tool surface, so AI assistants can run it. Commands are off it by default, and stay runnable on the CLI either way")

	cmd.MarkFlagsMutuallyExclusive("prompt", "script")
	cmd.MarkFlagsMutuallyExclusive("arg-name", "clear-arg-names")

	cmd.AddCommand(NewCmdProtect(p, shared))
	cmd.AddCommand(NewCmdUnprotect(p, shared))

	return cmd
}

func NewCmdProtect(p *props.Props, shared *SharedFlags) *cobra.Command {
	var path string

	cmd := &cobra.Command{
		Use:   "protect [command-path]",
		Short: "Protect a command from being overwritten",
		Long: `Add the .gtb/ignore rule that keeps a command's files as you wrote them.

The rule is pkg/cmd/<command-path>/*. It covers the files in the command's own
folder and not its subcommands. gtb still registers a new subcommand in a
protected command's cmd.go; to stop that too, use gtb ignore seal.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rule, err := setProtection(cmd.Context(), p, shared, path, args[0], true)
			if err != nil || shared.dryRun() {
				return err
			}

			p.Logger.Info("command is protected", "command", args[0], "rule", rule)

			return nil
		},
	}
	cmd.Flags().StringVarP(&path, "path", "p", ".", "Path to project root")

	return cmd
}

func NewCmdUnprotect(p *props.Props, shared *SharedFlags) *cobra.Command {
	var path string

	cmd := &cobra.Command{
		Use:   "unprotect [command-path]",
		Short: "Unprotect a command to allow overwriting",
		Long: `Remove the .gtb/ignore rule that "protect" adds, and no other rule.

If another rule still covers the command, the run names it and the command is
still kept. Once no rule does, "gtb regenerate project" updates its files again,
and asks before replacing one you edited.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rule, err := setProtection(cmd.Context(), p, shared, path, args[0], false)
			if err != nil || shared.dryRun() {
				return err
			}

			if rule != "" {
				p.Logger.Warn("command is still kept, because another .gtb/ignore rule covers it", "command", args[0], "rule", rule)

				return nil
			}

			p.Logger.Warn("command is now unprotected", "command", args[0])

			return nil
		},
	}
	cmd.Flags().StringVarP(&path, "path", "p", ".", "Path to project root")

	return cmd
}

func setProtection(ctx context.Context, p *props.Props, shared *SharedFlags, path, command string, protected bool) (string, error) {
	gen := generator.New(p, &generator.Config{Path: path, DryRun: shared.dryRun()})

	var rule string

	write := func() (err error) {
		rule, err = gen.SetProtection(ctx, command, protected)

		return err
	}

	if shared.dryRun() {
		return "", gen.Preview(ctx, write)
	}

	err := write()

	return rule, err
}

func (o *CommandOptions) ValidateOrPrompt(ctx context.Context, p *props.Props) error {
	if o.Name != "" {
		return o.validateNonInteractive()
	}

	if !promptable(p) {
		return ErrNonInteractive
	}

	return o.runInteractivePrompt(ctx, p)
}

func (o *CommandOptions) validateNonInteractive() error {
	// A CLI-typed command name is a hard error when invalid — the user
	// can correct and re-run. The same gate also covers the manifest path
	// via generator.ValidateManifest.
	if err := generator.ValidateCommandName(o.Name); err != nil {
		return err
	}

	if err := generator.ValidateParentPath(o.Parent); err != nil {
		return err
	}

	if err := generator.ValidateDescription(o.Short); err != nil {
		return err
	}

	if err := generator.ValidateLongDescription(o.Long); err != nil {
		return err
	}

	if err := generator.ValidateArgs(o.Args); err != nil {
		return err
	}

	for _, fs := range o.Flags {
		if err := validateFlagString(fs); err != nil {
			return err
		}
	}

	return o.syncFlagsToOptions()
}

// validateFlagString applies the generator field validators to one
// colon-delimited --flag definition
// (name:type:description:persistent:shorthand:required:default:defaultIsCode)
// so a hostile name, type, shorthand, description, or code default is
// rejected at the CLI boundary — the same gate ValidateManifest applies on
// the manifest path.
func validateFlagString(fs string) error {
	const (
		maxFlagParts       = 8
		typeIndex          = 1
		descriptionIndex   = 2
		shorthandIndex     = 4
		defaultIndex       = 6
		defaultIsCodeIndex = 7
	)

	parts := strings.SplitN(fs, ":", maxFlagParts)

	if err := generator.ValidateFlagName(parts[0]); err != nil {
		return err
	}

	if len(parts) > typeIndex {
		if err := generator.ValidateFlagType(parts[typeIndex]); err != nil {
			return err
		}
	}

	if len(parts) > descriptionIndex {
		if err := generator.ValidateDescription(parts[descriptionIndex]); err != nil {
			return err
		}
	}

	if len(parts) > shorthandIndex {
		if err := generator.ValidateFlagShorthand(parts[shorthandIndex]); err != nil {
			return err
		}
	}

	if len(parts) > defaultIsCodeIndex && parts[defaultIsCodeIndex] == "true" {
		return generator.ValidateFlagDefaultCode(parts[defaultIndex])
	}

	return nil
}

// hintedValidation rewrites a generator validation error so its hint —
// which names the field and the rule — is the message a form displays
// instead of the bare sentinel text.
func hintedValidation(err error) error {
	if err == nil {
		return nil
	}

	if hint := errors.FlattenHints(err); hint != "" {
		return errors.Newf("%s", hint)
	}

	return err
}

func (o *CommandOptions) runInteractivePrompt(ctx context.Context, p *props.Props) error {
	if len(o.Aliases) > 0 {
		o.AliasesInput = strings.Join(o.Aliases, ", ")
	}

	// The core fields and the (conditionally shown) AI-prompt group are one
	// wizard: the prompt page shows when the "Set AI Prompt" confirm is
	// checked. The flag stage stays an imperative loop below because huh has
	// no repeat-group primitive.
	if err := runPages(ctx, p, []formpage.Page{
		formpage.Deferred(o.buildMainGroup),
		formpage.Deferred(o.buildPromptGroup).HiddenWhen(o.promptHidden),
	}); err != nil {
		return err
	}

	o.processAliasesInput()

	if o.AddFlags {
		if err := o.runFlagLoop(ctx, p); err != nil {
			return err
		}
	}

	o.syncOptionsToFlags()
	o.applyMCPExposureChoice()

	return nil
}

// buildMainGroup returns the primary form group containing core command fields
// plus toggles to opt in to flag and AI prompt stages.
func (o *CommandOptions) buildMainGroup() *huh.Group {
	return huh.NewGroup(
		huh.NewInput().
			Title("Command Name").
			Description("Kebab-case name (e.g. create-user)").
			Value(&o.Name).
			Validate(formpage.ValidateAnswer(&o.Name, func(s string) error {
				return hintedValidation(generator.ValidateCommandName(s))
			})),
		huh.NewInput().
			Title("Short Description").
			Value(&o.Short).
			Validate(formpage.ValidateAnswer(&o.Short, func(s string) error {
				if s == "" {
					return errors.Newf("description is required")
				}

				return hintedValidation(generator.ValidateDescription(s))
			})),
		huh.NewText().
			Title("Long Description").
			Description("Optional. Blank keeps a recorded one, or uses the short description").
			Value(&o.Long).
			Validate(formpage.ValidateAnswer(&o.Long, func(s string) error {
				return hintedValidation(generator.ValidateLongDescription(s))
			})),
		huh.NewInput().
			Title("Aliases").
			Description("Comma-separated aliases (e.g. ls, list)").
			Value(&o.AliasesInput),
		huh.NewInput().
			Title("Parent Command").
			Description("Parent command name or path (e.g. root, or kube/ctx)").
			Value(&o.Parent).
			Validate(formpage.ValidateAnswer(&o.Parent, func(s string) error {
				return hintedValidation(generator.ValidateParentPath(s))
			})),
		huh.NewInput().
			Title("Positional Arguments").
			Description("Cobra argument validation (e.g. ExactArgs(1), ArbitraryArgs)").
			Value(&o.Args).
			Validate(formpage.ValidateAnswer(&o.Args, func(s string) error {
				return hintedValidation(generator.ValidateArgs(s))
			})),
		huh.NewMultiSelect[string]().
			Title("Options").
			Options(
				huh.NewOption("Include Assets", "assets"),
				huh.NewOption("PersistentPreRun Hook", "persistent-pre-run"),
				huh.NewOption("PreRun Hook", "pre-run"),
				huh.NewOption("Flags Hook", "flags-hook"),
				huh.NewOption("Config Initialiser", "initializer"),
				huh.NewOption("Config Validation", "config-validation"),
			).
			Value(&o.Options),
		huh.NewConfirm().
			Title("Expose to MCP?").
			Description("If exposed, AI assistants can run this command as an MCP tool.\n"+
				"Commands are off the MCP surface unless you expose them. Leave off\n"+
				"anything that publishes, spends or reveals a secret. It stays runnable on the CLI.").
			Affirmative("Expose").
			Negative("Leave off").
			Value(&o.ExposeToMCP),
		huh.NewConfirm().
			Title("Add Flags").
			Description("Define flags for this command in the next step?").
			Affirmative("Yes").
			Negative("No").
			Value(&o.AddFlags),
		huh.NewConfirm().
			Title("Set AI Prompt").
			Description("Provide an AI prompt to generate the command logic in the next step?").
			Affirmative("Yes").
			Negative("No").
			Value(&o.AddPrompt),
	).Title("New Command").
		Description("Configure your new CLI command.\n")
}

// buildFlagGroup returns a form group for capturing a single flag's definition.
// existing is the list of flag strings already collected in this session; when
// non-empty they are displayed in the group description so the user can see
// what has been defined so far.
func (o *CommandOptions) buildFlagGroup(fi *FlagFormInput, existing []string) *huh.Group {
	fi.Type = "string" // sensible default

	desc := "Define a flag for this command.\n"
	if len(existing) > 0 {
		desc = flagsSummary(existing)
	}

	return huh.NewGroup(
		huh.NewInput().
			Title("Flag Name").
			Description("Kebab-case name (e.g. output-format)").
			Value(&fi.Name).
			Validate(formpage.ValidateAnswer(&fi.Name, func(s string) error {
				if s == "" {
					return errors.Newf("flag name is required")
				}

				return hintedValidation(generator.ValidateFlagName(s))
			})),
		huh.NewSelect[string]().
			Title("Type").
			Options(
				huh.NewOption("string", "string"),
				huh.NewOption("bool", "bool"),
				huh.NewOption("int", "int"),
				huh.NewOption("float64", "float64"),
				huh.NewOption("[]string (stringSlice)", "stringSlice"),
				huh.NewOption("[]int (intSlice)", "intSlice"),
				huh.NewOption("duration", "duration"),
			).
			Value(&fi.Type),
		huh.NewInput().
			Title("Description").
			Value(&fi.Description).
			Validate(formpage.ValidateAnswer(&fi.Description, func(s string) error {
				return hintedValidation(generator.ValidateDescription(s))
			})),
		huh.NewInput().
			Title("Shorthand").
			Description("Single character (leave blank for none)").
			Value(&fi.Shorthand).
			Validate(formpage.ValidateAnswer(&fi.Shorthand, func(s string) error {
				return hintedValidation(generator.ValidateFlagShorthand(s))
			})),
		huh.NewInput().
			Title("Default Value").
			Description("Leave blank for zero value").
			Value(&fi.Default),
		huh.NewConfirm().
			Title("Persistent").
			Description("Inherit this flag in all subcommands?").
			Value(&fi.Persistent),
		huh.NewConfirm().
			Title("Required").
			Description("Is this flag required?").
			Value(&fi.Required),
		huh.NewConfirm().
			Title("Add Another Flag").
			Description("Define another flag after this one?").
			Affirmative("Yes").
			Negative("No, done").
			Value(&fi.AddAnother),
	).Title("Flag Definition").
		Description(desc)
}

// flagsSummary builds a human-readable description listing the flags already
// collected, shown on subsequent flag forms as context for the user.
// Each entry is rendered as "  • name (type) — description".
func flagsSummary(flags []string) string {
	var sb strings.Builder

	fmt.Fprintf(&sb, "Flags added so far (%d):\n", len(flags))

	for _, f := range flags {
		parts := strings.SplitN(f, ":", flagFieldCount)
		name := parts[0]
		flagType := "string"
		desc := ""

		if len(parts) > flagTypeIdx {
			flagType = parts[flagTypeIdx]
		}

		if len(parts) > flagDescriptionIdx {
			desc = parts[flagDescriptionIdx]
		}

		if desc != "" {
			fmt.Fprintf(&sb, "  • %s (%s) — %s\n", name, flagType, desc)
		} else {
			fmt.Fprintf(&sb, "  • %s (%s)\n", name, flagType)
		}
	}

	return sb.String()
}

// buildPromptGroup returns the AI-prompt form group, shown only when the
// "Set AI Prompt" confirm on the main group is checked (promptHidden).
func (o *CommandOptions) buildPromptGroup() *huh.Group {
	return huh.NewGroup(
		huh.NewText().
			Title("AI Prompt").
			Description("Describe what this command should do, or paste a script to convert to Go.").
			Value(&o.Prompt),
	).Title("AI Generation").
		Description("Provide a prompt or script for AI-assisted command logic generation.\n")
}

func (o *CommandOptions) promptHidden() bool {
	return !o.AddPrompt
}

// applyMCPExposureChoice records the interactive ExposeToMCP confirm in the
// tri-state MCPEnabled pointer. Only expose is recorded, since off is the
// default (spec 0232).
func (o *CommandOptions) applyMCPExposureChoice() {
	if o.ExposeToMCP {
		exposed := true
		o.MCPEnabled = &exposed
	}
}

// runFlagLoop presents the flag form repeatedly until the user chooses not to
// add another. Each iteration is its own native form because huh has no
// repeat-group primitive; the "Add Another Flag" confirm is how the user ends
// the loop. Aborting a flag form (ctrl+c) propagates as a cancel.
func (o *CommandOptions) runFlagLoop(ctx context.Context, p *props.Props) error {
	for {
		fi := FlagFormInput{}

		if err := runForm(ctx, p, newForm(o.buildFlagGroup(&fi, o.Flags))); err != nil {
			return err
		}

		o.Flags = append(o.Flags, fi.toFlagString())

		if !fi.AddAnother {
			return nil
		}
	}
}

func (o *CommandOptions) processAliasesInput() {
	if o.AliasesInput == "" {
		return
	}

	o.Aliases = []string{}

	for a := range strings.SplitSeq(o.AliasesInput, ",") {
		if trimmed := strings.TrimSpace(a); trimmed != "" {
			o.Aliases = append(o.Aliases, trimmed)
		}
	}
}

func (o *CommandOptions) syncFlagsToOptions() error {
	if o.WithAssets {
		o.Options = append(o.Options, "assets")
	}

	if o.PersistentPreRun {
		o.Options = append(o.Options, "persistent-pre-run")
	}

	if o.PreRun {
		o.Options = append(o.Options, "pre-run")
	}

	if o.FlagsHook {
		o.Options = append(o.Options, "flags-hook")
	}

	if o.WithInitializer {
		o.Options = append(o.Options, "initializer")
	}

	if o.WithConfigValidation {
		o.Options = append(o.Options, "config-validation")
	}

	return nil
}

func (o *CommandOptions) syncOptionsToFlags() {
	for _, opt := range o.Options {
		switch opt {
		case "assets":
			o.WithAssets = true
		case "persistent-pre-run":
			o.PersistentPreRun = true
		case "pre-run":
			o.PreRun = true
		case "flags-hook":
			o.FlagsHook = true
		case "initializer":
			o.WithInitializer = true
		case "config-validation":
			o.WithConfigValidation = true
		}
	}
}

func (o *CommandOptions) Run(ctx context.Context, p *props.Props) error {
	o.Path = icmd.ResolveProjectPath(p, o.Path)

	cfg := &generator.Config{
		Name:                 o.Name,
		Short:                o.Short,
		Long:                 o.Long,
		Aliases:              o.Aliases,
		Path:                 o.Path,
		WithAssets:           o.WithAssets,
		Parent:               o.Parent,
		Args:                 o.Args,
		ArgNames:             o.ArgNames,
		ClearArgNames:        o.ClearArgNames,
		DryRun:               o.shared.dryRun(),
		Flags:                o.Flags,
		ScriptPath:           o.ScriptPath,
		Prompt:               o.Prompt,
		AIProvider:           o.shared.aiProvider(),
		AIModel:              o.shared.aiModel(),
		MaxSteps:             o.MaxSteps,
		NonInteractive:       o.NonInteractive || !p.GetIO().Interactive(),
		PersistentPreRun:     o.PersistentPreRun,
		PreRun:               o.PreRun,
		FlagsHook:            o.FlagsHook,
		Force:                o.Force,
		WithInitializer:      o.WithInitializer,
		WithConfigValidation: o.WithConfigValidation,
		Protected:            o.Protected,
		MCPEnabled:           o.MCPEnabled,
	}

	cfg.AI, cfg.NoAI = o.shared.ai()

	if err := generator.CheckAIFlags(cfg); err != nil {
		return err
	}

	return generator.New(p, cfg).Generate(ctx)
}
