package pluginhost

import (
	"strings"

	"github.com/spf13/pflag"
)

// splitHostFlags separates the tool's own flags from a plugin invocation. A
// word naming one of hostFlags, and its value, is the tool's wherever it
// appears, as cobra treats an inherited flag; everything after "--" is the
// plugin's.
func splitHostFlags(hostFlags *pflag.FlagSet, args []string) (host, plugin []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]

		if arg == "--" {
			return host, append(plugin, args[i:]...)
		}

		f := hostFlag(hostFlags, arg)
		if f == nil {
			plugin = append(plugin, arg)

			continue
		}

		host = append(host, arg)

		if f.NoOptDefVal == "" && !strings.Contains(arg, "=") && i+1 < len(args) {
			i++
			host = append(host, args[i])
		}
	}

	return host, plugin
}

func hostFlag(hostFlags *pflag.FlagSet, arg string) *pflag.Flag {
	name, _, _, isFlag := splitFlag(arg)

	switch {
	case !isFlag:
		return nil
	case strings.HasPrefix(arg, "--"):
		return hostFlags.Lookup(name)
	case len(name) == 1:
		return hostFlags.ShorthandLookup(name)
	}

	return nil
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
