package pluginhost

import (
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// ErrPluginUsage is a plugin invocation that names no runnable command or
// passes a flag the command does not declare.
var ErrPluginUsage = errors.NewSentinel("gtb.pluginhost.plugin_usage", "the plugin command was not used correctly")

// startFor splits a raw invocation into the command path, its flags and its
// arguments, against the commands the plugin described. Leading words name
// the command and the rest are read against its flags and its ancestors'
// persistent ones, as the plugin itself reads them.
func startFor(root *pluginv1.Command, args []string) (*pluginv1.Start, error) {
	cmd := root

	var (
		path  []string
		flags []*pluginv1.Flag
	)

	i := 0
	for ; i < len(args) && !strings.HasPrefix(args[i], "-"); i++ {
		sub := lookupCommand(cmd.GetCommands(), args[i])
		if sub == nil {
			break
		}

		path = append(path, sub.GetName())
		flags = append(flags, persistentFlags(sub)...)
		cmd = sub
	}

	if !cmd.GetRunnable() {
		return nil, errors.WithHint(errors.Wrapf(ErrPluginUsage, "%s needs a command", strings.Join(append([]string{root.GetName()}, path...), " ")),
			"Its commands are: "+strings.Join(commandNames(cmd), ", ")+".")
	}

	for _, f := range cmd.GetFlags() {
		if !f.GetPersistent() {
			flags = append(flags, f)
		}
	}

	positional, values, err := readFlags(args[i:], flags)
	if err != nil {
		return nil, err
	}

	return &pluginv1.Start{Command: path, Args: positional, Flags: values}, nil
}

// readFlags reads --name, --name=value, --name value and their one-letter
// forms. A bool flag takes no separate value, and everything after "--" is an
// argument.
func readFlags(args []string, flags []*pluginv1.Flag) ([]string, []*pluginv1.FlagValue, error) {
	var (
		positional []string
		values     []*pluginv1.FlagValue
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]

		if arg == "--" {
			positional = append(positional, args[i+1:]...)

			break
		}

		name, value, hasValue, isFlag := splitFlag(arg)
		if !isFlag {
			positional = append(positional, arg)

			continue
		}

		f := lookupFlag(flags, name)
		if f == nil {
			return nil, nil, errors.Wrapf(ErrPluginUsage, "unknown flag %s", arg)
		}

		switch {
		case hasValue:
		case f.GetType() == pluginv1.Flag_TYPE_BOOL:
			value = "true"
		case i+1 < len(args):
			i++
			value = args[i]
		default:
			return nil, nil, errors.Wrapf(ErrPluginUsage, "flag %s needs a value", arg)
		}

		values = addFlagValue(values, f.GetName(), value)
	}

	return positional, values, nil
}

// splitFlag reads one word as a flag: its name, and its value when the word
// carries one after "=".
func splitFlag(arg string) (name, value string, hasValue, isFlag bool) {
	var trimmed string

	switch {
	case strings.HasPrefix(arg, "--") && len(arg) > 2:
		trimmed = arg[2:]
	case strings.HasPrefix(arg, "-") && len(arg) > 1:
		trimmed = arg[1:]
	default:
		return "", "", false, false
	}

	name, value, hasValue = strings.Cut(trimmed, "=")

	return name, value, hasValue, true
}

func addFlagValue(values []*pluginv1.FlagValue, name, value string) []*pluginv1.FlagValue {
	for _, v := range values {
		if v.GetName() == name {
			v.Values = append(v.Values, value)

			return values
		}
	}

	return append(values, &pluginv1.FlagValue{Name: name, Values: []string{value}})
}

func lookupCommand(cmds []*pluginv1.Command, name string) *pluginv1.Command {
	for _, c := range cmds {
		if c.GetName() == name || slices.Contains(c.GetAliases(), name) {
			return c
		}
	}

	return nil
}

func lookupFlag(flags []*pluginv1.Flag, name string) *pluginv1.Flag {
	for _, f := range flags {
		if f.GetName() == name || (f.GetShorthand() != "" && f.GetShorthand() == name) {
			return f
		}
	}

	return nil
}

func persistentFlags(cmd *pluginv1.Command) []*pluginv1.Flag {
	var out []*pluginv1.Flag

	for _, f := range cmd.GetFlags() {
		if f.GetPersistent() {
			out = append(out, f)
		}
	}

	return out
}

func commandNames(cmd *pluginv1.Command) []string {
	var names []string

	for _, c := range cmd.GetCommands() {
		if !c.GetHidden() {
			names = append(names, c.GetName())
		}
	}

	return names
}
