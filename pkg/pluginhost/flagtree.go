package pluginhost

import (
	"maps"
	"unicode"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// flagScope is the flags one command of a plugin's tree may use: its own, and
// the shorthands it inherits from its ancestors' persistent flags. pflag and
// cobra panic on a flag that breaks these rules, and a trust record edited by
// hand can hold one (spec 0223 D54).
type flagScope struct {
	names      map[string]bool
	shorthands map[string]string
}

func newFlagScope(inherited map[string]string) *flagScope {
	shorthands := map[string]string{}
	maps.Copy(shorthands, inherited)

	return &flagScope{names: map[string]bool{}, shorthands: shorthands}
}

// fits says whether cobra could build f in this scope.
func (s *flagScope) fits(f *pluginv1.Flag) bool {
	name, short := f.GetName(), f.GetShorthand()

	if name == "" || s.names[name] || len(short) > 1 || (short != "" && short[0] > unicode.MaxASCII) {
		return false
	}

	owner := s.shorthands[short]

	return short == "" || owner == "" || owner == name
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
