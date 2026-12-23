//go:build windows

package pluginhost

// inheritedEnv are the only variables a plugin takes from the host's own
// environment. Windows needs SystemRoot to load its own libraries.
var inheritedEnv = []string{"PATH", "SystemRoot", "ComSpec"}

// homeEnv are the variables pointed at the run directory.
var homeEnv = []string{"TEMP", "TMP", "USERPROFILE"}

// userFolderEnv stops a program the plugin starts by name being found in the
// user's folder before PATH.
func userFolderEnv() []string { return []string{"NoDefaultCurrentDirectoryInExePath=1"} }
