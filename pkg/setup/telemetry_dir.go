package setup

import (
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// TelemetryDir is where the tool keeps its telemetry files: its own config
// directory, which may not exist yet. It is empty, meaning write nothing, when
// that directory cannot be resolved or is inside a git checkout.
func TelemetryDir(fs afero.Fs, tool props.Tool) string {
	dir := ConfigDir(tool)
	if DirInCheckout(fs, dir) {
		return ""
	}

	return dir
}
