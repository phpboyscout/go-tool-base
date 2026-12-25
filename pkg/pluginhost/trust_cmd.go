package pluginhost

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// ErrReservedPluginName is a plugin with one of the ReservedNames, which the
// root would skip (spec 0223 D26, D53).
var ErrReservedPluginName = errors.NewSentinel("gtb.pluginhost.reserved_name",
	"that name is taken by one of the tool's own commands")

// ErrSystemTrustRefused is --system used where it cannot apply.
var ErrSystemTrustRefused = errors.NewSentinel("gtb.pluginhost.system_trust_refused",
	"system plugin trust refused")

// ReservedNames are the names a plugin can take in no tool: the host's command
// and its alias, and the commands cobra adds when the tree runs.
var ReservedNames = []string{
	"plugin", "plugins",
	"help", "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd,
}

const listColumnGap = 2

type trustFlags struct {
	list   bool
	forget bool
	system bool
	as     string
	yes    bool
}

// Command is the host's `plugin` command (spec 0223 D53). It is kept off the
// MCP surface, whatever the tool's enable list says, so an MCP client cannot
// trust a plugin (D51, spec 0232 D10).
func (h *Host) Command() *setup.Command {
	cmd := &cobra.Command{
		Use:     "plugin",
		Aliases: []string{"plugins"},
		Short:   "Manage the tool's plugins",
	}

	cmd.AddCommand(setup.SkipConfigCheck(newCmdTrust(h)))

	return setup.Wrap(Feature, setup.KeepOffMCP(cmd))
}

func newCmdTrust(h *Host) *cobra.Command {
	var flags trustFlags

	cmd := &cobra.Command{
		Use:   "trust [name]",
		Short: "Trust a plugin's current build",
		Long: `Trust the plugin's current build, so the tool will run it.

The plugin's signature is checked against the plugin keys the tool was built
with, and its digest and signer are recorded. A new build of the plugin is
refused until it is trusted again.

  <tool> plugin trust <name>                      trust it for you
  <tool> plugin trust <name> --system --as <user> trust it for every user (as root),
                                                  describing it as <user>
  <tool> plugin trust <name> --system --forget    stop trusting it for every user (as root)
  <tool> plugin trust --list                      list trusted plugins
  <tool> plugin trust <name> --forget             stop trusting it

A system trust shows what the plugin asks for and writes the system trust file
only once you agree. With no terminal attached, --yes agrees.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			h.toolFlags = cmd.Root().PersistentFlags()

			return runTrust(cmd, h, flags, args)
		},
	}

	cmd.Flags().BoolVar(&flags.list, "list", false, "list trusted plugins")
	cmd.Flags().BoolVar(&flags.forget, "forget", false, "stop trusting the named plugin")
	cmd.Flags().BoolVar(&flags.system, "system", false, "trust the plugin for every user, or with --forget remove the system record")
	cmd.Flags().StringVar(&flags.as, "as", "", "with --system, the user the plugin is described as")
	cmd.Flags().BoolVar(&flags.yes, "yes", false, "with --system, record the trust without asking")

	return cmd
}

// takenByTool reports whether one of the tool's own commands answers to name,
// so the root leaves a plugin of that name off.
func takenByTool(root *cobra.Command, name string) bool {
	return slices.ContainsFunc(root.Commands(), func(c *cobra.Command) bool {
		_, isPlugin := c.Annotations[pluginAnnotation]

		return !isPlugin && (c.Name() == name || c.HasAlias(name))
	})
}

func runTrust(cmd *cobra.Command, host *Host, flags trustFlags, args []string) error {
	if flags.list {
		return listTrust(cmd.OutOrStdout(), host)
	}

	if len(args) == 0 {
		return errors.WithHint(errors.New("name the plugin to trust"), "Run with --list to see trusted plugins.")
	}

	name := args[0]
	if slices.Contains(ReservedNames, name) || (!flags.forget && takenByTool(cmd.Root(), name)) {
		return errors.Wrapf(ErrReservedPluginName, "%q", name)
	}

	scope, err := trustScope(host, flags)
	if err != nil {
		return err
	}

	if flags.forget {
		return forgetTrust(cmd.OutOrStdout(), host, name, scope)
	}

	return trustPlugin(cmd, host, name, scope, flags)
}

// trusting is a plugin examined for a trust command, with how many revokes
// the examination learned.
type trusting struct {
	examined Examined
	learned  int
}

// trustPlugin examines the plugin, then for a system trust shows what it
// would record and waits for agreement before recording it (spec 0223 D55).
func trustPlugin(cmd *cobra.Command, host *Host, name string, scope Scope, flags trustFlags) error {
	opts, err := trustOptions(scope, flags.as)
	if err != nil {
		return err
	}

	t, err := host.examineForTrust(cmd.Context(), name, opts)
	if err != nil {
		return err
	}

	out := cmd.OutOrStdout()

	if scope == ScopeSystem {
		_, _ = fmt.Fprintf(out, "%s %s, described as %s, for every user:\n", name, t.examined.Record.Digest, opts.As.Name)
		showRecord(out, host, t.examined.Record, t)

		if err := host.agreeToSystemTrust(cmd.Context(), name, flags.yes); err != nil {
			return err
		}
	}

	record, err := host.Record(t.examined)
	if err != nil {
		return err
	}

	_, _ = fmt.Fprintf(out, "trusted %s %s\n", name, record.Digest)

	if scope == ScopeUser {
		showRecord(out, host, record, t)
	}

	return nil
}

// trustOptions names the user a system trust describes the plugin as.
func trustOptions(scope Scope, as string) (TrustOptions, error) {
	opts := TrustOptions{Scope: scope}
	if scope != ScopeSystem {
		return opts, nil
	}

	user, err := LookupRunAs(as)
	if err != nil {
		return TrustOptions{}, errors.WithHint(errors.Wrapf(ErrSystemTrustRefused, "%v", err),
			"Name an account on this machine with --as.")
	}

	opts.As = &user

	return opts, nil
}

// examineForTrust examines the plugin, counting the revokes the examination
// learned.
func (h *Host) examineForTrust(ctx context.Context, name string, opts TrustOptions) (trusting, error) {
	before := h.knownRevokes(ctx)

	examined, err := h.Examine(ctx, name, opts)
	if err != nil {
		return trusting{}, err
	}

	return trusting{examined: examined, learned: h.knownRevokes(ctx) - before}, nil
}

// showRecord lists what a trust records, against what the plugin's record
// held before.
func showRecord(out io.Writer, host *Host, record Record, t trusting) {
	if record.Signer != "" {
		_, _ = fmt.Fprintf(out, "  signed by %s\n", record.Signer)
	}

	if t.learned > 0 {
		_, _ = fmt.Fprintf(out, "  revokes learned from plugin revocation lists: %d\n", t.learned)
	}

	if names := recordedCommands(record); len(names) > 0 {
		_, _ = fmt.Fprintf(out, "  commands: %s\n", strings.Join(names, ", "))
	}

	var previous Record
	if t.examined.Previous != nil {
		previous = *t.examined.Previous
	}

	retrust := t.examined.Previous != nil
	showApprovals(out, "may read config", "no longer reads config", previous.ApprovedKeys, record.ApprovedKeys, retrust)
	showApprovals(out, "may ask for secret", "no longer asks for secret", previous.ApprovedSecrets, record.ApprovedSecrets, retrust)

	_, _ = fmt.Fprintln(out, "  its commands run in the folder you are in, and files there can affect them")

	if host.proxyHasPassword() {
		_, _ = fmt.Fprintln(out, "  your proxy password reaches the plugin, and any process it starts (spec 0223 D66)")
	}
}

// showApprovals lists what the plugin may now have, marking on a re-trust
// what it did not have before and what it has given up, so a new build
// cannot widen its reach unnoticed.
func showApprovals(out io.Writer, granted, dropped string, before, now []string, retrust bool) {
	for _, key := range now {
		mark := ""
		if retrust && !slices.Contains(before, key) {
			mark = " (new)"
		}

		_, _ = fmt.Fprintf(out, "  %s %s%s\n", granted, key, mark)
	}

	for _, key := range before {
		if !slices.Contains(now, key) {
			_, _ = fmt.Fprintf(out, "  %s %s\n", dropped, key)
		}
	}
}

// trustScope is the file a trust command writes, refusing --system where it
// cannot apply (spec 0223 D54, D55). A system trust names the user the plugin
// is described as, so root never runs it; removing a system record runs
// nothing and names none.
func trustScope(host *Host, flags trustFlags) (Scope, error) {
	if !flags.system {
		if flags.as != "" || flags.yes {
			return ScopeNone, errors.Wrap(ErrSystemTrustRefused, "--as and --yes go with --system")
		}

		return ScopeUser, nil
	}

	if host.TrustFilePath(ScopeSystem) == "" {
		return ScopeNone, ErrSystemTrustUnsupported
	}

	if err := checkAs(flags); err != nil {
		return ScopeNone, err
	}

	if host.Tool.Plugins.Unverified {
		return ScopeNone, errors.Wrap(ErrSystemTrustRefused, "this tool was built with plugin verification off")
	}

	if host.euid() != 0 {
		return ScopeNone, errors.WithHint(errors.Wrap(ErrSystemTrustRefused, "--system writes the system trust file"),
			"Run it as root.")
	}

	return ScopeSystem, nil
}

// checkAs requires --as on a system trust, and refuses it on a removal, which
// runs nothing.
func checkAs(flags trustFlags) error {
	switch {
	case flags.forget && flags.as != "":
		return errors.Wrap(ErrSystemTrustRefused, "--forget runs nothing, so there is no user to name with --as")
	case !flags.forget && flags.as == "":
		return errors.WithHint(errors.Wrap(ErrSystemTrustRefused, "a system trust names the user the plugin is described as"),
			"Name the user who will run it: --as <user>.")
	default:
		return nil
	}
}

func forgetTrust(out io.Writer, host *Host, name string, scope Scope) error {
	forgot, err := host.Forget(name, scope)
	if err != nil {
		return err
	}

	if !forgot {
		_, _ = fmt.Fprintf(out, "%s was not trusted there\n", name)

		return nil
	}

	_, _ = fmt.Fprintf(out, "no longer trusting %s\n", name)

	return nil
}

func listTrust(out io.Writer, host *Host) error {
	files, err := host.TrustFiles()
	if err != nil {
		return err
	}

	if len(files.User.Plugins)+len(files.System.Plugins) == 0 {
		_, _ = fmt.Fprintln(out, "no trusted plugins")

		return nil
	}

	w := tabwriter.NewWriter(out, 0, 0, listColumnGap, ' ', 0)
	_, _ = fmt.Fprintln(w, "NAME\tFILE\tDIGEST\tSIGNER")

	for _, scoped := range []struct {
		label string
		file  TrustFile
	}{{"system", files.System}, {"user", files.User}} {
		for _, name := range sortedNames(scoped.file) {
			r := scoped.file.Plugins[name]
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", name, scoped.label, r.Digest, r.Signer)
		}
	}

	return w.Flush()
}

func sortedNames(f TrustFile) []string {
	names := make([]string, 0, len(f.Plugins))
	for name := range f.Plugins {
		names = append(names, name)
	}

	slices.Sort(names)

	return names
}

// recordedCommands are the plugin's top-level commands, from the record's tree.
func recordedCommands(record Record) []string {
	tree, err := record.CachedTree()
	if err != nil || tree == nil {
		return nil
	}

	names := make([]string, 0, len(tree.GetCommands()))
	for _, c := range tree.GetCommands() {
		names = append(names, c.GetName())
	}

	return names
}

// agreeToSystemTrust asks the administrator to agree to a system trust, or
// takes --yes as agreement. With nobody at a terminal and no --yes, it refuses
// (spec 0223 D55, 2026-12-20).
func (h *Host) agreeToSystemTrust(ctx context.Context, name string, yes bool) error {
	if yes {
		return nil
	}

	if !setup.Attended(h.io(), h.view(), h.getenv) {
		return errors.WithHint(errors.Wrap(ErrSystemTrustRefused, "nobody is at a terminal to agree to it"),
			"Re-run with --yes to record it without asking.")
	}

	agreed := false
	form := huh.NewForm(huh.NewGroup(huh.NewConfirm().
		Title(fmt.Sprintf("Trust %s for every user on this machine?", name)).
		Affirmative("Yes, trust it").Negative("No").Value(&agreed)))

	if err := setup.RunFormOn(ctx, h.io(), form); err != nil {
		return errors.Wrap(err, "asking to trust the plugin")
	}

	if !agreed {
		return errors.Wrapf(ErrSystemTrustRefused, "trusting %s for every user was declined", name)
	}

	return nil
}

func (h *Host) io() props.IO {
	if h.IO == nil {
		return props.StdIO{}
	}

	return h.IO
}
