//go:build !darwin && !windows

package pluginhost

// hasDownloadedMark is false where the host checks no downloaded-file mark.
// Only macOS and Windows mark a downloaded file.
func hasDownloadedMark(string) (bool, error) { return false, nil }

func clearMarkHint(string) string { return "" }
