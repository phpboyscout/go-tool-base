package pluginhost

import (
	"maps"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// flagScope is the flags one command of a plugin's tree may use: its own, and
// the shorthands it inherits from its ancestors' persistent flags. pflag and
// cobra panic on a flag that breaks these rules, so a tree is checked against
// them before it is trusted, and help skips a flag that breaks them.
type flagScope struct {
	names      map[string]bool
	shorthands map[string]string
}

func newFlagScope(inherited map[string]string) *flagScope {
	shorthands := map[string]string{}
	maps.Copy(shorthands, inherited)

	return &flagScope{names: map[string]bool{}, shorthands: shorthands}
}

// problem is why f cannot join the scope, or "".
func (s *flagScope) problem(f *pluginv1.Flag) string {
	name, short := f.GetName(), f.GetShorthand()

	switch {
	case name == "":
		return "a flag has no name"
	case s.names[name]:
		return "--" + name + " is declared twice"
	case len(short) > 1 || (short != "" && short[0] > 0x7f):
		return "--" + name + "'s shorthand " + short + " is not one ASCII character"
	case short != "" && s.shorthands[short] != "" && s.shorthands[short] != name:
		return "-" + short + " is the shorthand of both --" + s.shorthands[short] + " and --" + name
	}

	return ""
}

func (s *flagScope) add(f *pluginv1.Flag) {
	s.names[f.GetName()] = true

	if short := f.GetShorthand(); short != "" {
		s.shorthands[short] = f.GetName()
	}
}

// persistentFor is what c passes on to its subcommands.
func persistentFor(c *pluginv1.Command, inherited map[string]string) map[string]string {
	passed := map[string]string{}
	maps.Copy(passed, inherited)

	for _, f := range c.GetFlags() {
		if f.GetPersistent() && f.GetShorthand() != "" {
			passed[f.GetShorthand()] = f.GetName()
		}
	}

	return passed
}

// checkFlagTree refuses a command tree whose flags help and completion could
// not build (spec 0223 D2, D45).
func checkFlagTree(pluginName string, root *pluginv1.Command) error {
	return checkFlags(pluginName, root, root.GetName(), nil)
}

func checkFlags(pluginName string, c *pluginv1.Command, path string, inherited map[string]string) error {
	scope := newFlagScope(inherited)

	for _, f := range c.GetFlags() {
		if problem := scope.problem(f); problem != "" {
			return errors.WithHint(errors.Wrapf(ErrPluginRefused, "%s: %s: %s", pluginName, path, problem),
				"The plugin's command tree breaks the rules every command's flags follow. Its author must fix it.")
		}

		scope.add(f)
	}

	passed := persistentFor(c, inherited)

	for _, sub := range c.GetCommands() {
		if err := checkFlags(pluginName, sub, path+" "+sub.GetName(), passed); err != nil {
			return err
		}
	}

	return nil
}
