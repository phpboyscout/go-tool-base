package pluginhost

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// help prints the plugin's help for the command args name, from the tree its
// trust record caches, without launching it (spec 0223 D50). A plugin never
// trusted gets the command that trusts it. Only a host with verification off
// and nothing cached launches the plugin to ask.
func (h *Host) help(ctx context.Context, name string, args []string, out io.Writer) error {
	root, err := h.helpTree(ctx, name)
	if err != nil {
		return err
	}

	return h.printHelp(name, root, args, out)
}

// helpIfAsked prints help and reports true when args ask for it. It reads
// the plugin's tree only then, since on a host with verification off and
// nothing cached that launches the plugin.
func (h *Host) helpIfAsked(ctx context.Context, name string, args []string, out io.Writer) (bool, error) {
	if _, asked := helpArgs(args, defaultHelpFlags); !asked {
		return false, nil
	}

	root, err := h.helpTree(ctx, name)
	if err != nil {
		return true, err
	}

	rest, asked := helpArgs(args, h.helpFlags(name, root, args))
	if !asked {
		return false, nil
	}

	return true, h.printHelp(name, root, rest, out)
}

// helpTree is the tree help reads: the cached one, or with verification off
// and nothing cached, the one the plugin describes. Nil means neither.
func (h *Host) helpTree(ctx context.Context, name string) (*pluginv1.Command, error) {
	root, err := h.cachedTree(name)
	if err != nil || root != nil || !h.Tool.Plugins.Unverified {
		return root, err
	}

	return h.describedTree(ctx, name)
}

func (h *Host) printHelp(name string, root *pluginv1.Command, args []string, out io.Writer) error {
	if root == nil {
		_, err := fmt.Fprintf(out, "%s is a plugin that has not been trusted, so its commands are not known yet.\n\n"+
			"Trust it to see them:\n  %s plugin trust %s\n", name, h.Tool.Name, name)

		return err
	}

	target := findTarget(displayTree(h.Tool.Name, name, root), args)
	target.SetOut(out)

	return target.Help()
}

// helpFlags are the arguments that ask for help under the command args name.
// A -h or --help the command declares or inherits in root is the plugin's own
// flag, as cobra treats one.
func (h *Host) helpFlags(name string, root *pluginv1.Command, args []string) []string {
	if root == nil {
		return defaultHelpFlags
	}

	target := findTarget(displayTree(h.Tool.Name, name, root), args)
	declared := func(flag string) bool {
		if short, ok := strings.CutPrefix(flag, "-"); ok && len(short) == 1 {
			return target.LocalFlags().ShorthandLookup(short) != nil || target.InheritedFlags().ShorthandLookup(short) != nil
		}

		long := strings.TrimPrefix(flag, "--")

		return target.LocalFlags().Lookup(long) != nil || target.InheritedFlags().Lookup(long) != nil
	}

	return slices.DeleteFunc(slices.Clone(defaultHelpFlags), declared)
}

// complete offers the subcommands, valid arguments or flags of the command
// args name, from the cached tree alone: completion never launches a plugin
// (D31).
func (h *Host) complete(name string, args []string, toComplete string) []string {
	root, err := h.cachedTree(name)
	if err != nil || root == nil {
		return nil
	}

	target := findTarget(displayTree(h.Tool.Name, name, root), args)

	var offers []string

	if strings.HasPrefix(toComplete, "-") {
		offer := func(f *pflag.Flag) {
			if !f.Hidden {
				offers = append(offers, "--"+f.Name)
			}
		}
		target.LocalFlags().VisitAll(offer)
		target.InheritedFlags().VisitAll(offer)
	} else {
		for _, sub := range target.Commands() {
			if !sub.Hidden {
				offers = append(offers, sub.Name())
			}
		}

		offers = append(offers, target.ValidArgs...)
	}

	return slices.DeleteFunc(offers, func(o string) bool { return !strings.HasPrefix(o, toComplete) })
}

// cachedTree is the command tree name's trust record holds, the user's record
// before the system's, or nil when neither holds one.
func (h *Host) cachedTree(name string) (*pluginv1.Command, error) {
	files, err := h.TrustFiles()
	if err != nil {
		return nil, err
	}

	for _, file := range []TrustFile{files.User, files.System} {
		if tree, err := file.Plugins[name].CachedTree(); err != nil || tree != nil {
			return tree, err
		}
	}

	return nil, nil
}

func (h *Host) describedTree(ctx context.Context, name string) (*pluginv1.Command, error) {
	prepared, err := h.Prepare(ctx, name)
	if err != nil {
		return nil, err
	}

	desc, err := h.describeFn()(ctx, prepared)
	if err != nil {
		return nil, err
	}

	return desc.GetRoot(), nil
}

// displayTree is root as cobra commands under the tool's name, for help and
// completion. None of them runs.
func displayTree(tool, name string, root *pluginv1.Command) *cobra.Command {
	mounted := cobraTree(root, nil, newDisplayValue)
	mounted.Use = name

	parent := &cobra.Command{Use: tool}
	parent.AddCommand(mounted)

	return mounted
}

// cobraTree is c as a cobra command, its flags holding the values
// newValue makes. It skips a flag cobra could not build, which a trust record
// written by hand can hold, rather than panic.
func cobraTree(c *pluginv1.Command, inherited map[string]string, newValue func(*pluginv1.Flag) pflag.Value) *cobra.Command {
	cmd := &cobra.Command{
		Use:       c.GetName(),
		Aliases:   c.GetAliases(),
		Short:     c.GetShort(),
		Long:      c.GetLong(),
		Example:   c.GetExample(),
		Hidden:    c.GetHidden(),
		ValidArgs: c.GetArgs().GetValid(),
		// go/plugin's CheckInvocation checks them.
		Args: cobra.ArbitraryArgs,
	}

	if c.GetRunnable() {
		cmd.Run = func(*cobra.Command, []string) {}
	}

	scope := newFlagScope(inherited)

	for _, f := range c.GetFlags() {
		if !scope.fits(f) {
			continue
		}

		scope.add(f)

		flags := cmd.Flags()
		if f.GetPersistent() {
			flags = cmd.PersistentFlags()
		}

		flag := flags.VarPF(newValue(f), f.GetName(), f.GetShorthand(), f.GetUsage())
		flag.Hidden = f.GetHidden()

		if f.GetRequired() {
			_ = cobra.MarkFlagRequired(flags, f.GetName())
		}

		if f.GetType() == pluginv1.Flag_TYPE_BOOL {
			flag.NoOptDefVal = "true"
		}
	}

	passed := persistentFor(c, inherited)

	for _, sub := range c.GetCommands() {
		cmd.AddCommand(cobraTree(sub, passed, newValue))
	}

	return cmd
}

// findTarget is the command args name under mounted, or mounted itself.
func findTarget(mounted *cobra.Command, args []string) *cobra.Command {
	target, _, err := mounted.Find(args)
	if err != nil || target == nil {
		return mounted
	}

	return target
}

func flagTypeName(t pluginv1.Flag_Type) string {
	switch t {
	case pluginv1.Flag_TYPE_BOOL:
		return "bool"
	case pluginv1.Flag_TYPE_INT:
		return "int"
	case pluginv1.Flag_TYPE_FLOAT:
		return "float"
	case pluginv1.Flag_TYPE_DURATION:
		return "duration"
	case pluginv1.Flag_TYPE_STRING_SLICE:
		return "strings"
	case pluginv1.Flag_TYPE_STRING, pluginv1.Flag_TYPE_UNSPECIFIED:
		return "string"
	}

	return "string"
}

// displayValue is a flag as help prints it: its type and default.
type displayValue struct {
	typ, value string
}

func newDisplayValue(f *pluginv1.Flag) pflag.Value {
	return &displayValue{typ: flagTypeName(f.GetType()), value: f.GetDefaultValue()}
}

func (v *displayValue) String() string { return v.value }

func (v *displayValue) Set(s string) error {
	v.value = s

	return nil
}

func (v *displayValue) Type() string { return v.typ }
