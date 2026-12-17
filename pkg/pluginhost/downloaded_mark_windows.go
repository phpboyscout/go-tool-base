//go:build windows

package pluginhost

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
)

// zoneInternet is the first zone Windows treats as downloaded: 3 is the
// internet, 4 the restricted sites.
const zoneInternet = 3

// hasDownloadedMark reports whether path carries the mark of the web: a
// Zone.Identifier stream naming the internet or restricted zone. A stream it
// cannot read a zone from counts as marked.
func hasDownloadedMark(path string) (bool, error) {
	data, err := os.ReadFile(path + ":Zone.Identifier")
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, err
	}

	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		if v, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "ZoneId="); ok {
			return marksDownload(v), nil
		}
	}

	return true, nil
}

// marksDownload reports whether a ZoneId value is the internet or restricted
// zone. A value it cannot read counts as one.
func marksDownload(zoneID string) bool {
	zone, err := strconv.Atoi(strings.TrimSpace(zoneID))

	return err != nil || zone >= zoneInternet
}

// clearMarkHint is how to clear the mark, once the plugin's origin is trusted.
func clearMarkHint(path string) string {
	return "If you trust where it came from, clear the mark in PowerShell with `Unblock-File -Path '" + path + "'`."
}
