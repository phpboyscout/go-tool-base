//go:build !windows

package pluginhost

import "os"

// inheritedEnv are the only variables a plugin takes from the host's own
// environment.
var inheritedEnv = []string{"PATH", "LANG", "TZ"}

// homeEnv are the variables pointed at the run directory.
var homeEnv = []string{"HOME", "TMPDIR"}

// userFolderEnv names the user's folder as their shell does, or nothing when
// the folder has been deleted or cannot be read.
func userFolderEnv() []string {
	wd, err := os.Getwd()
	if err != nil {
		return nil
	}

	return []string{"PWD=" + wd}
}
