package generate

import (
	"slices"
	"strings"
	"sync"

	"charm.land/huh/v2"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// mcpCommandChoice is one command on the wizard's MCP page: its slash path and
// whether it is on the MCP surface today (spec 0232 D1, D2).
type mcpCommandChoice struct {
	Path string
	On   bool
	// Builtin is a framework command from the catalogue, ReadOnly one whose
	// hints say it changes nothing.
	Builtin, ReadOnly bool
	// Protected is a generated command gtb never rewrites, which its author
	// enables in code (spec 0232 D9).
	Protected bool
}

// mcpSurfaceChange is one command whose tick differs from its recorded state.
type mcpSurfaceChange struct {
	Path    string
	Exposed bool
}

// mcpCommandChoices lists a manifest's generated commands for the page. A
// command is on only when its own entry enables it and no withheld path
// covers it, since nothing is inherited.
func mcpCommandChoices(commands []generator.ManifestCommand, rules *generator.IgnoreRules, withhold []string) []mcpCommandChoice {
	return collectMCPChoices(nil, commands, "", rules, withhold)
}

func collectMCPChoices(out []mcpCommandChoice, commands []generator.ManifestCommand, parent string, rules *generator.IgnoreRules, withhold []string) []mcpCommandChoice {
	for _, c := range commands {
		path := c.Name
		if parent != "" {
			path = parent + "/" + c.Name
		}

		out = append(out, mcpCommandChoice{
			Path:      path,
			On:        c.MCPEnabled != nil && *c.MCPEnabled && !withheldPath(withhold, path),
			Protected: rules.IsIgnored("pkg/cmd/" + path + "/cmd.go"),
		})

		out = collectMCPChoices(out, c.Commands, path, rules, withhold)
	}

	return out
}

// withheldPath reports whether path, or a path above it, is on withhold.
func withheldPath(withhold []string, path string) bool {
	return slices.ContainsFunc(withhold, func(w string) bool { return path == w || strings.HasPrefix(path, w+"/") })
}

// mcpChoices are the project's generated commands and the built-ins of the
// features selected so far.
func (o *SkeletonOptions) mcpChoices() []mcpCommandChoice {
	out := slices.Clone(o.mcpCommands)

	for _, b := range generator.BuiltinMCPCommands(o.resolveFeatures()) {
		on := slices.Contains(o.MCPEnable, b.Path) || (b.Default && !withheldPath(o.MCPWithhold, b.Path))

		out = append(out, mcpCommandChoice{Path: b.Path, On: on, Builtin: true, ReadOnly: b.ReadOnly})
	}

	return out
}

// mcpOffered are the choices the page can tick.
func (o *SkeletonOptions) mcpOffered() []mcpCommandChoice {
	return slices.DeleteFunc(o.mcpChoices(), func(c mcpCommandChoice) bool { return c.Protected })
}

func (o *SkeletonOptions) mcpSelected() bool {
	return slices.Contains(o.Features, string(props.McpCmd))
}

// mcpGroup asks which commands an MCP client sees (spec 0232 D6). The
// publication mode is the feature's option, asked on the feature options page.
// Hints stay with gtb annotate: five booleans per command are knobs, not a
// decision.
func (o *SkeletonOptions) mcpGroup() *huh.Group {
	o.mcpBuiltFor = &mcpOptionsBuiltFor{}

	fields := []huh.Field{
		huh.NewMultiSelect[string]().Key("mcp-surface").Title("Commands on the MCP surface").
			Description("A command is off the surface unless it is ticked. An unticked command stays runnable on the CLI.").
			Options(o.mcpOptions()...).OptionsFunc(o.mcpOptions, &o.Features).
			Value(&o.MCPExposed).Validate(o.mcpOptionsCurrent),
	}

	if protected := o.mcpProtectedNote(); protected != "" {
		fields = append(fields, huh.NewNote().Description(protected))
	}

	return huh.NewGroup(fields...).
		Title("MCP").
		Description("Which commands AI assistants can run as MCP tools. Read-only commands are on by default.\n")
}

// mcpOptionsBuiltFor records the features the page's options were last built
// from. huh builds them in a command off the update loop, hence the lock.
type mcpOptionsBuiltFor struct {
	mu       sync.Mutex
	features []string
}

func (o *SkeletonOptions) mcpOptions() []huh.Option[string] {
	if o.mcpBuiltFor != nil {
		o.mcpBuiltFor.mu.Lock()
		o.mcpBuiltFor.features = slices.Clone(o.Features)
		o.mcpBuiltFor.mu.Unlock()
	}

	offered := o.mcpOffered()
	options := make([]huh.Option[string], 0, len(offered))

	for _, c := range offered {
		options = append(options, huh.NewOption(c.label(), c.Path).Selected(c.On))
	}

	return options
}

// mcpOptionsCurrent refuses an answer given before the page's options caught
// up with the features. huh refreshes them only once the page shows, so an
// Enter typed ahead would answer from the old list and leave a newly offered
// default unticked. Refused, the page stays, and the refresh ticks it.
func (o *SkeletonOptions) mcpOptionsCurrent([]string) error {
	if o.mcpBuiltFor == nil {
		return nil
	}

	o.mcpBuiltFor.mu.Lock()
	defer o.mcpBuiltFor.mu.Unlock()

	if !slices.Equal(o.mcpBuiltFor.features, o.Features) {
		return ErrMCPPageLoading
	}

	return nil
}

func (c mcpCommandChoice) label() string {
	switch {
	case c.Builtin && c.ReadOnly:
		return c.Path + " (built-in, read-only)"
	case c.Builtin:
		return c.Path + " (built-in)"
	default:
		return c.Path
	}
}

// mcpProtectedNote names the protected commands the page cannot tick, and why.
func (o *SkeletonOptions) mcpProtectedNote() string {
	var protected []string

	for _, c := range o.mcpCommands {
		if c.Protected {
			state := "off"
			if c.On {
				state = "on"
			}

			protected = append(protected, c.Path+" ("+state+")")
		}
	}

	if len(protected) == 0 {
		return ""
	}

	return "Kept by .gtb/ignore, so not listed: " + strings.Join(protected, ", ") +
		". gtb does not rewrite these. Add or remove setup.IncludeInMCP in the command's cmd.go by hand."
}

func (o *SkeletonOptions) mcpHidden() bool {
	return !o.mcpSelected()
}

// mcpSurfaceChanges are the commands whose tick on the page differs from their
// state today, each turned on or off the way gtb enable mcp and gtb disable mcp
// would.
func (o *SkeletonOptions) mcpSurfaceChanges() []mcpSurfaceChange {
	if !o.mcpSelected() {
		return nil
	}

	var out []mcpSurfaceChange

	for _, c := range o.mcpOffered() {
		if ticked := slices.Contains(o.MCPExposed, c.Path); ticked != c.On {
			out = append(out, mcpSurfaceChange{Path: c.Path, Exposed: ticked})
		}
	}

	return out
}

// mcpTurned splits changes into the paths turned on and those turned off.
func mcpTurned(changes []mcpSurfaceChange) (on, off []string) {
	for _, c := range changes {
		if c.Exposed {
			on = append(on, c.Path)
		} else {
			off = append(off, c.Path)
		}
	}

	return on, off
}

// settleMCPLists works out a new project's withhold and enable lists from the
// page's ticks and the --mcp-enable and --mcp-withhold flags. A path the page
// offered is decided by its tick; a flag decides the rest.
func (o *SkeletonOptions) settleMCPLists() error {
	on, off := slices.Clone(o.MCPEnable), slices.Clone(o.MCPWithhold)

	if o.mcpAsked {
		offered := o.mcpOffered()
		isOffered := func(path string) bool {
			return slices.ContainsFunc(offered, func(c mcpCommandChoice) bool { return c.Path == path })
		}

		on = slices.DeleteFunc(on, isOffered)
		off = slices.DeleteFunc(off, isOffered)

		for _, c := range offered {
			if slices.Contains(o.MCPExposed, c.Path) {
				on = append(on, c.Path)
			} else {
				off = append(off, c.Path)
			}
		}
	}

	withhold, enable, err := generator.MCPListsFor(o.resolveFeatures(), on, off)
	if err != nil {
		return err
	}

	o.mcpWithholdList, o.mcpEnableList = withhold, enable

	return nil
}

// describe renders the change for a dry run, beside the author-settings diff.
func (c mcpSurfaceChange) describe() string {
	if c.Exposed {
		return "mcp surface: " + c.Path + " exposed"
	}

	return "mcp surface: " + c.Path + " withheld"
}
