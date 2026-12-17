//go:build !windows

package pluginhost

// inheritedEnv are the only variables a plugin takes from the host's own
// environment.
var inheritedEnv = []string{"PATH", "LANG", "TZ"}

// homeEnv are the variables pointed at the run directory.
var homeEnv = []string{"HOME", "TMPDIR"}
