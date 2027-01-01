package config

import (
	"fmt"
	"io"
	"slices"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// trustWatch holds the trusted project files a command could write to.
type trustWatch []string

func watchTrust(props *p.Props) trustWatch {
	var w trustWatch

	for _, target := range props.Config.WritableTargets() {
		if isProjectLocalConfig(target.Name, props.Tool.Name) && trustedNow(props, target.Name) && !slices.Contains(w, target.Name) {
			w = append(w, target.Name)
		}
	}

	return w
}

// report names each file whose trust the command's write withdrew. It never
// renews it: a tool may offer "config set" to an agent and keep "config trust"
// for the user (spec 0236 D4).
func (w trustWatch) report(out io.Writer, props *p.Props) {
	for _, path := range w {
		if trustedNow(props, path) {
			continue
		}

		_, _ = fmt.Fprintf(out, "%s has changed, so it is no longer trusted and its security-sensitive keys are ignored. "+
			"If you meant this change, run \"%s config trust\" to trust it again.\n", path, props.Tool.Name)
	}
}

func trustedNow(props *p.Props, path string) bool {
	trusted, err := setup.IsProjectConfigTrusted(writableFS(props), props.Tool, path)

	return err == nil && trusted
}
