//go:build !darwin

package pluginhost

// hasDownloadedMark is false where the host checks no downloaded-file mark.
// Windows' mark of the web waits on the Windows launch (spec 0223 OQ29).
func hasDownloadedMark(string) (bool, error) { return false, nil }

func clearMarkHint(string) string { return "" }
