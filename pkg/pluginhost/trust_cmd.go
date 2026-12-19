package pluginhost

import (
	"fmt"
	"io"
	"slices"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// ErrReservedPluginName is a plugin named like the host's own command, which
// the root would skip (spec 0223 D53).
var ErrReservedPluginName = errors.NewSentinel("gtb.pluginhost.reserved_name",
	"that name is the plugin command's own")

// ErrSystemTrustRefused is --system used where it cannot apply.
var ErrSystemTrustRefused = errors.NewSentinel("gtb.pluginhost.system_trust_refused",
	"system plugin trust refused")

// ReservedNames are the names a plugin cannot take: the host's command and
// its alias.
var ReservedNames = []string{"plugin", "plugins"}

const listColumnGap = 2

type trustFlags struct {
	list   bool
	forget bool
	system bool
}

// Command is the host's `plugin` command (spec 0223 D53). It is kept off the
// MCP surface, so an MCP client cannot trust a plugin (D51).
func (h *Host) Command() *setup.Command {
	cmd := &cobra.Command{
		Use:     "plugin",
		Aliases: []string{"plugins"},
		Short:   "Manage the tool's plugins",
	}

	cmd.AddCommand(setup.SkipConfigCheck(newCmdTrust(h)))

	return setup.ExcludeFromMCP(setup.Wrap(Feature, cmd))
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

  <tool> plugin trust <name>                     trust it for you
  <tool> plugin trust <name> --system --forget   stop trusting it for every user (as root)
  <tool> plugin trust --list                     list trusted plugins
  <tool> plugin trust <name> --forget            stop trusting it`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTrust(cmd, h, flags, args)
		},
	}

	cmd.Flags().BoolVar(&flags.list, "list", false, "list trusted plugins")
	cmd.Flags().BoolVar(&flags.forget, "forget", false, "stop trusting the named plugin")
	cmd.Flags().BoolVar(&flags.system, "system", false, "with --forget, remove the record from the system trust file")

	return cmd
}

func runTrust(cmd *cobra.Command, host *Host, flags trustFlags, args []string) error {
	if flags.list {
		return listTrust(cmd.OutOrStdout(), host)
	}

	if len(args) == 0 {
		return errors.WithHint(errors.New("name the plugin to trust"), "Run with --list to see trusted plugins.")
	}

	name := args[0]
	if slices.Contains(ReservedNames, name) {
		return errors.Wrapf(ErrReservedPluginName, "%q", name)
	}

	scope, err := trustScope(host, flags)
	if err != nil {
		return err
	}

	if flags.forget {
		return forgetTrust(cmd.OutOrStdout(), host, name, scope)
	}

	before, err := host.readTrustFile(scope)
	if err != nil {
		return err
	}

	previous, retrust := before.Plugins[name]
	epochBefore := host.storedRevocationEpoch(cmd.Context())

	record, err := host.Trust(cmd.Context(), name, TrustOptions{Scope: scope})
	if err != nil {
		return err
	}

	revocationEpoch := host.storedRevocationEpoch(cmd.Context())
	if revocationEpoch <= epochBefore {
		revocationEpoch = 0
	}

	showTrusted(cmd.OutOrStdout(), host, name, record, previous, retrust, revocationEpoch)

	return nil
}

// showTrusted reports a trust, with the revocation epoch it applied, or zero
// when it applied none.
func showTrusted(out io.Writer, host *Host, name string, record, previous Record, retrust bool, revocationEpoch uint64) {
	_, _ = fmt.Fprintf(out, "trusted %s %s\n", name, record.Digest)
	if record.Signer != "" {
		_, _ = fmt.Fprintf(out, "  signed by %s\n", record.Signer)
	}

	if revocationEpoch > 0 {
		_, _ = fmt.Fprintf(out, "  plugin revocation list: epoch %d\n", revocationEpoch)
	}

	showApprovals(out, "may read config", "no longer reads config", previous.ApprovedKeys, record.ApprovedKeys, retrust)
	showApprovals(out, "may ask for secret", "no longer asks for secret", previous.ApprovedSecrets, record.ApprovedSecrets, retrust)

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
// cannot apply (spec 0223 D54, D55). Trusting for every user is refused
// outright: describing the plugin would run it as root, and D55's run as the
// named user is not built yet. Removing a system record runs nothing.
func trustScope(host *Host, flags trustFlags) (Scope, error) {
	if !flags.system {
		return ScopeUser, nil
	}

	if host.TrustFilePath(ScopeSystem) == "" {
		return ScopeNone, ErrSystemTrustUnsupported
	}

	if !flags.forget {
		return ScopeNone, errors.WithHint(errors.Wrap(ErrSystemTrustRefused, "trusting a plugin for every user is not available yet"),
			"Trust it as each user who runs it, with `plugin trust <name>`.")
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
