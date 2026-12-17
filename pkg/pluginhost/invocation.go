package pluginhost

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// ErrPluginUsage is a plugin invocation that names no runnable command, or
// that breaks the flags, flag values or arguments its command declares.
var ErrPluginUsage = errors.NewSentinel("gtb.pluginhost.plugin_usage", "the plugin command was not used correctly")

// startFor reads a raw invocation against the commands the plugin described,
// with cobra, as the plugin's own help presents them: the command path, its
// flags with their types, allowed values and required ones checked, and its
// arguments within their declared bounds.
func startFor(root *pluginv1.Command, args []string) (*pluginv1.Start, error) {
	mounted := cobraTree(root, nil, newParsedValue)

	target, rest, err := mounted.Find(args)
	if err != nil {
		return nil, errors.Wrap(ErrPluginUsage, err.Error())
	}

	path := commandPath(mounted, target)

	if !target.Runnable() {
		return nil, errors.WithHint(errors.Wrapf(ErrPluginUsage, "%s needs a command", strings.Join(append([]string{root.GetName()}, path...), " ")),
			"Its commands are: "+strings.Join(commandNames(target), ", ")+".")
	}

	if err := target.ParseFlags(rest); err != nil {
		return nil, errors.Wrap(ErrPluginUsage, err.Error())
	}

	positional := target.Flags().Args()

	if err := target.ValidateRequiredFlags(); err != nil {
		return nil, errors.Wrap(ErrPluginUsage, err.Error())
	}

	if err := target.ValidateArgs(positional); err != nil {
		return nil, errors.Wrap(ErrPluginUsage, err.Error())
	}

	var values []*pluginv1.FlagValue

	target.Flags().Visit(func(f *pflag.Flag) {
		if v, ok := f.Value.(*parsedValue); ok {
			values = append(values, &pluginv1.FlagValue{Name: f.Name, Values: v.set})
		}
	})

	return &pluginv1.Start{Command: path, Args: positional, Flags: values}, nil
}

// argsRule is the bound a command declares on its arguments. go/plugin's zero
// Args takes none.
func argsRule(a *pluginv1.Args) cobra.PositionalArgs {
	bound := cobra.RangeArgs(int(a.GetMin()), int(a.GetMax()))
	if a.GetUnbounded() {
		bound = cobra.MinimumNArgs(int(a.GetMin()))
	}

	if len(a.GetValid()) == 0 {
		return bound
	}

	return cobra.MatchAll(bound, cobra.OnlyValidArgs)
}

// parsedValue is one flag of a run: each value given, checked against the
// flag's type and allowed values, and passed on as written.
type parsedValue struct {
	flag *pluginv1.Flag
	set  []string
}

func newParsedValue(f *pluginv1.Flag) pflag.Value { return &parsedValue{flag: f} }

func (v *parsedValue) String() string { return v.flag.GetDefaultValue() }

func (v *parsedValue) Type() string { return flagTypeName(v.flag.GetType()) }

func (v *parsedValue) Set(s string) error {
	if valid := v.flag.GetValid(); len(valid) > 0 && !slices.Contains(valid, s) {
		return errors.Newf("%q is not one of %s", s, strings.Join(valid, ", "))
	}

	if err := checkFlagType(v.flag.GetType(), s); err != nil {
		return err
	}

	v.set = append(v.set, s)

	return nil
}

func checkFlagType(t pluginv1.Flag_Type, s string) error {
	var err error

	switch t {
	case pluginv1.Flag_TYPE_BOOL:
		_, err = strconv.ParseBool(s)
	case pluginv1.Flag_TYPE_INT:
		_, err = strconv.ParseInt(s, 10, strconv.IntSize) // as go/plugin's Invocation.Int reads it
	case pluginv1.Flag_TYPE_FLOAT:
		_, err = strconv.ParseFloat(s, 64)
	case pluginv1.Flag_TYPE_DURATION:
		_, err = time.ParseDuration(s)
	case pluginv1.Flag_TYPE_STRING, pluginv1.Flag_TYPE_STRING_SLICE, pluginv1.Flag_TYPE_UNSPECIFIED:
	}

	if err != nil {
		return errors.Newf("%q is not a valid %s", s, flagTypeName(t))
	}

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
