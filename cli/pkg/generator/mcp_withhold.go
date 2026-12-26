package generator

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
)

// ErrMCPPathStillWithheld is returned when a path asked to be exposed sits
// under a command that stays on the withhold list.
var ErrMCPPathStillWithheld = errors.NewSentinel("gtb.generator.mcp_path_still_withheld", "a withheld command still covers this path")

// ErrMCPWithholdCoversEnabled is returned when turning a command off would put
// it on the withhold list while a command beneath it is enabled: the list
// covers a whole subtree, so the enabled command would go off with it.
var ErrMCPWithholdCoversEnabled = errors.NewSentinel("gtb.generator.mcp_withhold_covers_enabled",
	"withholding this command would also withhold enabled commands beneath it")

// ErrMCPBuiltinFeatureOff is returned when a built-in command asked to be
// exposed belongs to a feature the project does not select.
var ErrMCPBuiltinFeatureOff = errors.NewSentinel("gtb.generator.mcp_builtin_feature_off",
	"the built-in command's feature is not selected")

// ErrMCPKeptOff is returned when a command asked to be exposed is one the
// framework keeps off MCP, such as `plugin trust` (spec 0232 D10).
var ErrMCPKeptOff = errors.NewSentinel("gtb.generator.mcp_kept_off",
	"the command is never published over MCP")

// ErrMCPCommandUnseen is returned for a built-in whose feature is off but whose
// root is one of the project's own commands, which may add the built-in itself.
// gtb cannot tell, so it neither changes the command nor calls it off.
var ErrMCPCommandUnseen = errors.NewSentinel("gtb.generator.mcp_command_unseen",
	"gtb cannot see whether the tool has this command")

// MCPExposureReport says what SetMCPExposure did with each path it was given.
type MCPExposureReport struct {
	// Tool is the project's tool name.
	Tool string
	// Commands are generated commands, changed through their own manifest
	// entry and cmd.go.
	Commands []string
	// Listed are the paths put on, or taken off, properties.mcp.enable or
	// properties.mcp.withhold.
	Listed []string
	// Unseen are the paths given that gtb finds neither in the project nor
	// among the framework's commands. Only the built tool can confirm them.
	Unseen []string
	// Unchanged are the paths already in the state asked for.
	Unchanged []string
	// Kept are the paths whose change is recorded in the manifest but not
	// applied, because the cmd.go that carries it was kept.
	Kept []string
	// Groups are paths that name a group of built-in commands. A group is
	// never served, so it takes no decision.
	Groups []string
	// StillExposed are the commands beneath a path turned off that stay on,
	// because turning a command off leaves its children as they are.
	StillExposed []string
}

// MCPExposureOptions are the choices SetMCPExposure takes beside its paths.
type MCPExposureOptions struct {
	// Subtree applies the change to every command beneath each path, as the
	// project has them now, as if each had been named.
	Subtree bool
}

// ErrMCPPathOnAndOff is returned when one run asks to turn the same command both
// on and off the MCP surface.
var ErrMCPPathOnAndOff = errors.NewSentinel("gtb.generator.mcp_path_on_and_off",
	"a command cannot be turned both on and off the MCP surface")

// CheckMCPOnAndOff refuses a path asked to be turned both on and off.
func CheckMCPOnAndOff(on, off []string) error {
	if both := slices.DeleteFunc(slices.Clone(on), func(p string) bool { return !slices.Contains(off, p) }); len(both) > 0 {
		return errors.WithHint(errors.Wrapf(ErrMCPPathOnAndOff, "%s", strings.Join(both, ", ")),
			"Name each command once, with --mcp-enable or with --mcp-withhold.")
	}

	return nil
}

// MCPListsFor works out the withhold and enable lists a new project with
// features starts with, when its author turns the commands at on onto the MCP
// surface and those at off away from it. It refuses what gtb enable mcp and gtb
// disable mcp would refuse on the generated project.
func MCPListsFor(features []ManifestFeature, on, off []string) (withhold, enable []string, err error) {
	if err := CheckMCPOnAndOff(on, off); err != nil {
		return nil, nil, err
	}

	m := &Manifest{}
	m.Properties.Features = features

	for _, step := range []struct {
		paths   []string
		exposed bool
	}{{off, false}, {on, true}} {
		if err := validateMCPWithholdPaths(step.paths); err != nil {
			return nil, nil, err
		}

		plan, err := planMCPExposure(m, &IgnoreRules{}, step.paths, step.exposed)
		if err != nil {
			return nil, nil, err
		}

		m.Properties.MCP.Withhold, m.Properties.MCP.Enable = plan.withhold, plan.enable
	}

	return nilIfEmpty(m.Properties.MCP.Withhold), nilIfEmpty(m.Properties.MCP.Enable), nil
}

func nilIfEmpty(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}

	return paths
}

// SetMCPExposure puts the commands at paths on the tool's MCP surface, or
// takes them off (spec 0232 D5). A generated command keeps its own
// mcp_enabled entry. Any other path goes on properties.mcp.enable or
// properties.mcp.withhold, which the root renders into props.Tool.MCP. Every
// path is checked before anything is written. Both lists are then written
// before any generated command is re-rendered, so a render failure leaves the
// lists and the earlier commands changed. A kept cmd.go stops nothing: the rest
// are done, and the report comes back with ErrCommandFileKept.
func (g *Generator) SetMCPExposure(ctx context.Context, paths []string, exposed bool, opts MCPExposureOptions) (MCPExposureReport, error) {
	if err := validateMCPWithholdPaths(paths); err != nil {
		return MCPExposureReport{}, err
	}

	if err := g.checkFramework(leavesFramework); err != nil {
		return MCPExposureReport{}, err
	}

	m, err := g.loadManifest()
	if err != nil {
		return MCPExposureReport{}, err
	}

	if opts.Subtree {
		paths = expandSubtrees(m, paths)
	}

	plan, err := planMCPExposure(m, g.ignoreRules(), paths, exposed)
	if err != nil {
		return MCPExposureReport{}, err
	}

	report := plan.report

	if err := g.applyMCPLists(ctx, m, plan, &report, exposed); err != nil {
		return MCPExposureReport{}, err
	}

	if err := g.exposeGenerated(ctx, &report, exposed); err != nil {
		return MCPExposureReport{}, err
	}

	if len(report.Kept) > 0 {
		return report, errors.Wrap(ErrCommandFileKept, strings.Join(report.Kept, ", "))
	}

	return report, nil
}

// applyMCPLists writes both lists where they change, or where the root command
// does not carry them, and moves the paths an ignored root leaves as they were
// to report.Kept.
func (g *Generator) applyMCPLists(ctx context.Context, m *Manifest, plan mcpExposurePlan, report *MCPExposureReport, exposed bool) error {
	stale, known := g.rootDisagrees(plan, exposed)

	if len(plan.listChanges) > 0 || (known && len(stale) > 0) {
		if err := g.writeMCPLists(ctx, m, plan.withhold, plan.enable); err != nil {
			return err
		}
	}

	if g.ignoreRules().IsIgnored(rootCommandRelPath) {
		if len(stale) > 0 {
			g.warnRootKeepsMCPList(stale)
			report.keep(stale)
		}

		return nil
	}

	if known {
		report.relist(stale)
	}

	return nil
}

// rootDisagrees are the paths the root command on disk does not treat as asked,
// which the manifest alone cannot say once a root has been ignored. It reports
// false for a root it cannot read, where every path the lists decide counts.
func (g *Generator) rootDisagrees(plan mcpExposurePlan, exposed bool) ([]string, bool) {
	properties, _, err := g.extractProjectProperties(filepath.Join(g.config.Path, rootCommandRelPath))
	if err != nil {
		return plan.decided, false
	}

	withheld := pathSet(properties.MCP.Withhold)
	enabled := pathSet(properties.MCP.Enable)
	wantWithheld := pathSet(plan.withhold)
	wantEnabled := pathSet(plan.enable)

	// A root can withhold a generated command too, whatever its own entry says.
	paths := plan.decided
	if exposed {
		paths = append(slices.Clone(plan.decided), withoutPaths(plan.report.Commands, plan.decided)...)
	}

	return slices.DeleteFunc(slices.Clone(paths), func(path string) bool {
		covered := withheld[path] || len(listedAncestors(withheld, path)) > 0

		if slices.Contains(plan.report.Commands, path) && !slices.Contains(plan.decided, path) {
			return !covered
		}

		return withheld[path] == wantWithheld[path] && enabled[path] == wantEnabled[path]
	}), true
}

func (g *Generator) warnRootKeepsMCPList(changes []string) {
	g.props.Logger.Warn(fmt.Sprintf("%s is covered by .gtb/ignore, so what the tool publishes over MCP is unchanged for: %s. The manifest records the change. To apply it, take the file out of .gtb/ignore, then run gtb regenerate project.",
		rootCommandRelPath, strings.Join(changes, ", ")))
}

// exposeGenerated applies the change to each of the report's generated commands,
// leaving in report.Commands those whose cmd.go now carries it.
func (g *Generator) exposeGenerated(ctx context.Context, report *MCPExposureReport, exposed bool) error {
	planned := report.Commands
	report.Commands = nil

	for _, path := range planned {
		err := g.SetMCPEnabled(ctx, path, exposed)

		switch {
		case err != nil && !errors.Is(err, ErrCommandFileKept):
			return err
		case slices.Contains(report.Kept, path):
		case err != nil:
			report.Kept = append(report.Kept, path)
		default:
			report.Commands = append(report.Commands, path)
		}
	}

	return nil
}

func (g *Generator) writeMCPLists(ctx context.Context, m *Manifest, withhold, enable []string) error {
	if err := g.verifyProject(); err != nil {
		return err
	}

	m.Properties.MCP.Withhold = withhold
	m.Properties.MCP.Enable = enable

	if err := ValidateManifest(m); err != nil {
		return err
	}

	return g.commitSetting(ctx, m)
}

type mcpExposurePlan struct {
	report           MCPExposureReport
	withhold, enable []string
	listChanges      []string
	// named are the paths asked for, once each, and decided those of them the
	// lists decide.
	named, decided []string
}

// planMCPExposure sorts paths into a report and works out the lists the
// manifest should end up with. It changes nothing.
func planMCPExposure(m *Manifest, rules *IgnoreRules, paths []string, exposed bool) (mcpExposurePlan, error) {
	planner := mcpPlanner{
		m: m, rules: rules, exposed: exposed,
		withhold: pathSet(m.Properties.MCP.Withhold),
		enable:   pathSet(m.Properties.MCP.Enable),
		report:   MCPExposureReport{Tool: m.Properties.Name},
	}

	named := withoutRepeats(paths)

	for _, path := range named {
		if err := planner.plan(path); err != nil {
			return mcpExposurePlan{}, err
		}
	}

	after := exposedAfter{m: m, named: named, withhold: planner.withhold, enable: planner.enable}

	if exposed {
		if err := stillWithheld(planner.withhold, named); err != nil {
			return mcpExposurePlan{}, err
		}
	} else {
		if err := after.refuseCoveringWithholds(pathSet(m.Properties.MCP.Withhold)); err != nil {
			return mcpExposurePlan{}, err
		}

		planner.report.StillExposed = after.stillExposed()
	}

	return mcpExposurePlan{
		report:      planner.report,
		withhold:    sortedPaths(planner.withhold),
		enable:      sortedPaths(planner.enable),
		listChanges: planner.changes,
		named:       named,
		decided:     planner.decided,
	}, nil
}

// mcpPlanner carries planMCPExposure's working state across the paths.
type mcpPlanner struct {
	m                *Manifest
	rules            *IgnoreRules
	exposed          bool
	withhold, enable map[string]bool
	report           MCPExposureReport
	changes, decided []string
}

func (p *mcpPlanner) plan(path string) error {
	generated := walkCommandPath(p.m.Commands, strings.Split(path, "/"))
	if generated != nil {
		if err := refuseCovered(path, p.rules.covering(commandFileOf(path))); err != nil {
			return err
		}
	}

	if isKeptOffMCP(path) {
		return p.keptOff(path)
	}

	builtin, isBuiltin := builtinMCPCommandAt(path)

	switch {
	case generated != nil:
		p.report.Commands = append(p.report.Commands, path)
	case !isBuiltin && isBuiltinGroup(path):
		p.report.Groups = append(p.report.Groups, path)

		return nil
	case isBuiltin && !builtin.availableIn(p.m.Properties.Features):
		return p.unavailable(path, builtin)
	}

	p.noteUnseen(path, generated != nil || isBuiltin)

	p.record(path, generated != nil, decide(p.withhold, p.enable, path, p.exposed, builtin, generated != nil))

	return nil
}

// noteUnseen records a path that gtb does not know and nothing attaches.
func (p *mcpPlanner) noteUnseen(path string, known bool) {
	if !known && !slices.Contains(unservedCommands, path) && !p.m.attaches(path) {
		p.report.Unseen = append(p.report.Unseen, path)
	}
}

// attaches reports whether path is an attached command or lies beneath one.
func (m *Manifest) attaches(path string) bool {
	root, _, _ := strings.Cut(path, "/")

	return slices.ContainsFunc(m.Properties.ExternalCommands, func(ec ManifestExternalCommand) bool {
		return slices.ContainsFunc(ec.Attach, func(a ManifestExternalAttach) bool { return a.Name == root })
	})
}

// unavailable refuses to expose a built-in whose feature is off, and reports
// one asked to go off as already off, unless something gtb cannot see inside
// could be serving it.
func (p *mcpPlanner) unavailable(path string, builtin BuiltinMCPCommand) error {
	root, _, _ := strings.Cut(path, "/")

	if walkCommandPath(p.m.Commands, []string{root}) != nil {
		return errors.WithHintf(errors.Wrapf(ErrMCPCommandUnseen, "%s", path),
			"This project has its own %[1]s command, which may add the framework's. Decide it in %[2]s: setup.ExcludeFromMCP on %[1]s keeps the framework's commands beneath it off, "+
				"and setup.IncludeInMCP turns one on. Then rebuild and check with `%[3]s mcp tools`.",
			root, commandFileOf(root), p.m.Properties.Name)
	}

	if !p.exposed && !isDormantMCPPath(*p.m, path, true) {
		p.record(path, false, decide(p.withhold, p.enable, path, false, BuiltinMCPCommand{}, false))

		return nil
	}

	if p.exposed {
		feature := builtin.missingFeature(p.m.Properties.Features)

		return errors.WithHintf(errors.Wrapf(ErrMCPBuiltinFeatureOff, "%s needs the %s feature", path, feature),
			"Turn the feature on with `gtb enable %s` first.", feature)
	}

	p.report.Unchanged = append(p.report.Unchanged, path)

	return nil
}

// keptOff refuses to expose a command the framework never publishes, and
// reports one asked to go off as already off.
func (p *mcpPlanner) keptOff(path string) error {
	if p.exposed {
		return errors.WithHint(errors.Wrapf(ErrMCPKeptOff, "%s", path),
			"The plugin host keeps its commands and every plugin off MCP, because no author can vouch for what a plugin's build will offer.")
	}

	p.report.Unchanged = append(p.report.Unchanged, path)

	return nil
}

func (p *mcpPlanner) record(path string, generated, changed bool) {
	switch {
	case !generated && changed:
		p.report.Listed = append(p.report.Listed, path)
	case !generated:
		p.report.Unchanged = append(p.report.Unchanged, path)
	case !changed:
		return
	}

	p.decided = append(p.decided, path)

	if changed {
		p.changes = append(p.changes, path)
	}
}

// decide applies one path's change to the lists and reports whether either
// moved. A generated command is only taken off a list a hand edit put it on:
// its own decision lives in its manifest entry.
func decide(withhold, enable map[string]bool, path string, exposed bool, builtin BuiltinMCPCommand, generated bool) bool {
	wasWithheld, wasEnabled := withhold[path], enable[path]

	switch {
	case exposed:
		delete(withhold, path)

		if !generated && !builtin.Default {
			enable[path] = true
		}
	default:
		delete(enable, path)

		// A command gtb cannot see may carry its own IncludeInMCP, so turning
		// it off withholds it unless the enable list was what put it on.
		if !generated && (builtin.Default || (builtin.Path == "" && !wasEnabled)) {
			withhold[path] = true
		}
	}

	return withhold[path] != wasWithheld || enable[path] != wasEnabled
}

// keep moves paths to Kept from wherever they were.
func (r *MCPExposureReport) keep(paths []string) {
	r.Kept = append(r.Kept, paths...)
	r.Listed = withoutPaths(r.Listed, paths)
	r.Unchanged = withoutPaths(r.Unchanged, paths)
}

// relist moves paths the list already had, and the root did not, to Listed.
func (r *MCPExposureReport) relist(paths []string) {
	for _, path := range paths {
		if slices.Contains(r.Unchanged, path) {
			r.Listed = append(r.Listed, path)
		}
	}

	r.Unchanged = withoutPaths(r.Unchanged, paths)
}

func withoutPaths(paths, removed []string) []string {
	var kept []string

	for _, path := range paths {
		if !slices.Contains(removed, path) {
			kept = append(kept, path)
		}
	}

	return kept
}

func withoutRepeats(paths []string) []string {
	unique := make([]string, 0, len(paths))

	for _, path := range paths {
		if !slices.Contains(unique, path) {
			unique = append(unique, path)
		}
	}

	return unique
}

// stillWithheld refuses the first path that a listed ancestor covers: the list
// withholds a whole subtree, and one member cannot be exposed out of it.
func stillWithheld(listed map[string]bool, paths []string) error {
	for _, path := range paths {
		if covering := listedAncestors(listed, path); len(covering) > 0 {
			return errors.WithHint(
				errors.Wrapf(ErrMCPPathStillWithheld, "%s is under %s", path, strings.Join(covering, " and ")),
				fmt.Sprintf("A withheld command covers everything beneath it. Stop withholding it with `gtb enable mcp %s`.", strings.Join(covering, " ")),
			)
		}
	}

	return nil
}

func listedAncestors(listed map[string]bool, path string) []string {
	var ancestors []string

	for i, r := range path {
		if r == '/' && listed[path[:i]] {
			ancestors = append(ancestors, path[:i])
		}
	}

	return ancestors
}

func pathSet(paths []string) map[string]bool {
	set := make(map[string]bool, len(paths))
	for _, path := range paths {
		set[path] = true
	}

	return set
}

// isBuiltinGroup reports whether path names a group of built-in commands,
// such as config, which has commands beneath it but none of its own to run.
func isBuiltinGroup(path string) bool {
	if _, ok := builtinMCPCommandAt(path); ok {
		return false
	}

	return slices.ContainsFunc(builtinMCPCommands, func(b BuiltinMCPCommand) bool { return isUnder(b.Path, path) })
}

// expandSubtrees adds to paths every command the project has beneath each of
// them: its generated commands, the built-ins of its selected features and the
// paths already on either list. Groups of built-ins are left out, since they
// take no decision.
func expandSubtrees(m *Manifest, paths []string) []string {
	listed := append(slices.Clone(m.Properties.MCP.Withhold), m.Properties.MCP.Enable...)

	var out []string

	for _, path := range paths {
		if !isBuiltinGroup(path) {
			out = append(out, path)
		}

		if generated := walkCommandPath(m.Commands, strings.Split(path, "/")); generated != nil {
			out = appendGeneratedPaths(out, path, generated.Commands)
		}

		for _, b := range BuiltinMCPCommands(m.Properties.Features) {
			if isUnder(b.Path, path) {
				out = append(out, b.Path)
			}
		}

		for _, l := range listed {
			if isUnder(l, path) {
				out = append(out, l)
			}
		}
	}

	return withoutRepeats(out)
}

func appendGeneratedPaths(out []string, parent string, commands []ManifestCommand) []string {
	for _, c := range commands {
		path := parent + "/" + c.Name
		out = appendGeneratedPaths(append(out, path), path, c.Commands)
	}

	return out
}

// exposedAfter answers which commands are on once a plan's lists apply.
type exposedAfter struct {
	m                *Manifest
	named            []string
	withhold, enable map[string]bool
}

// beneath lists the commands under parent that are on.
func (e exposedAfter) beneath(parent string) []string {
	return append(append(e.enabledBeneath(parent), e.generatedBeneath(parent)...), e.defaultsBeneath(parent)...)
}

func (e exposedAfter) enabledBeneath(parent string) []string {
	var on []string

	for path := range e.enable {
		if isUnder(path, parent) {
			on = append(on, path)
		}
	}

	return on
}

// generatedBeneath leaves out a command named in this run, whose own entry is
// about to change to off.
func (e exposedAfter) generatedBeneath(parent string) []string {
	generated := walkCommandPath(e.m.Commands, strings.Split(parent, "/"))
	if generated == nil {
		return nil
	}

	var on []string

	for _, path := range appendGeneratedPaths(nil, parent, generated.Commands) {
		c := walkCommandPath(e.m.Commands, strings.Split(path, "/"))
		if c.MCPEnabled != nil && *c.MCPEnabled && !slices.Contains(e.named, path) {
			on = append(on, path)
		}
	}

	return on
}

func (e exposedAfter) defaultsBeneath(parent string) []string {
	var on []string

	for _, b := range BuiltinMCPCommands(e.m.Properties.Features) {
		if b.Default && isUnder(b.Path, parent) && !e.withhold[b.Path] {
			on = append(on, b.Path)
		}
	}

	return on
}

// refuseCoveringWithholds refuses a path newly put on the withhold list while a
// command beneath it stays on, because the list would take that command off
// as well.
func (e exposedAfter) refuseCoveringWithholds(original map[string]bool) error {
	for _, path := range e.named {
		if !e.withhold[path] || original[path] {
			continue
		}

		if on := e.beneath(path); len(on) > 0 {
			slices.Sort(on)

			return errors.WithHintf(
				errors.Wrapf(ErrMCPWithholdCoversEnabled, "%s covers %s", path, strings.Join(on, ", ")),
				"A built-in is turned off by withholding it, which covers everything beneath it. Turn them all off with `gtb disable mcp --subtree %s`, or leave %s on.", path, path,
			)
		}
	}

	return nil
}

// stillExposed lists the commands beneath each path turned off that stay on,
// since turning a command off leaves its children as they are.
func (e exposedAfter) stillExposed() []string {
	var on []string

	for _, path := range e.named {
		on = append(on, e.beneath(path)...)
	}

	if len(on) == 0 {
		return nil
	}

	on = withoutRepeats(on)
	slices.Sort(on)

	return on
}
