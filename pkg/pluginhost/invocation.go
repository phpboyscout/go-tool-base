package pluginhost

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// ErrPluginUsage is a plugin invocation that names no runnable command, or
// that breaks the flags, flag values or arguments its command declares.
var ErrPluginUsage = errors.NewSentinel("gtb.pluginhost.plugin_usage", "the plugin command was not used correctly")

// startFor reads a raw invocation against the commands the plugin described,
// with cobra, as the plugin's own help presents them, then checks the call by
// go/plugin's rules (spec 0223 D80).
func startFor(root *pluginv1.Command, args []string) (*pluginv1.Start, error) {
	mounted := cobraTree(root, nil, newParsedValue)

	target, rest, err := mounted.Find(args)
	if err != nil {
		return nil, errors.Wrap(ErrPluginUsage, err.Error())
	}

	path := commandPath(mounted, target)

	if err := target.ParseFlags(rest); err != nil {
		return nil, errors.Wrap(ErrPluginUsage, err.Error())
	}

	if !target.Runnable() {
		return nil, noSuchCommand(strings.Join(append([]string{root.GetName()}, path...), " "), target)
	}

	var values []*pluginv1.FlagValue

	target.Flags().Visit(func(f *pflag.Flag) {
		if v, ok := f.Value.(*parsedValue); ok {
			values = append(values, &pluginv1.FlagValue{Name: f.Name, Values: v.set})
		}
	})

	start := &pluginv1.Start{Command: path, Args: target.Flags().Args(), Flags: values}

	if err := plugin.CheckInvocation(&pluginv1.DescribeResponse{Root: root}, start); err != nil {
		return nil, errors.Wrap(ErrPluginUsage, trimKind(err, plugin.ErrInvalidCall))
	}

	return start, nil
}

// noSuchCommand is the error for a run that stopped at group, whose flags are
// parsed.
func noSuchCommand(name string, group *cobra.Command) error {
	err := errors.Wrapf(ErrPluginUsage, "%s needs a command", name)
	if given := group.Flags().Args(); len(given) > 0 {
		err = errors.Wrapf(ErrPluginUsage, "%s has no command %q", name, given[0])
	}

	return errors.WithHint(err, "Its commands are: "+strings.Join(commandNames(group), ", ")+".")
}

// parsedValue is one flag of a run: each value given, passed on as written.
type parsedValue struct {
	flag *pluginv1.Flag
	set  []string
}

func newParsedValue(f *pluginv1.Flag) pflag.Value { return &parsedValue{flag: f} }

func (v *parsedValue) String() string { return v.flag.GetDefaultValue() }

func (v *parsedValue) Type() string { return flagTypeName(v.flag.GetType()) }

func (v *parsedValue) Set(s string) error {
	v.set = append(v.set, s)

	return nil
}

// commandPath is the declared names from mounted down to target, without
// mounted's own.
func commandPath(mounted, target *cobra.Command) []string {
	var path []string

	for c := target; c != nil && c != mounted; c = c.Parent() {
		path = append([]string{c.Name()}, path...)
	}

	return path
}

func commandNames(cmd *cobra.Command) []string {
	var names []string

	for _, c := range cmd.Commands() {
		if !c.Hidden {
			names = append(names, c.Name())
		}
	}

	return names
}
