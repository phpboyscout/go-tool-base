package doctor

import (
	"context"
	"fmt"
	"strings"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// checkNotFromProjectKeys lists the keys no project-local config file may set
// and names any the root dropped on this run (spec 0231 D5). Advisory: the
// keys are already ignored, so it never fails the run.
func checkNotFromProjectKeys(_ context.Context, props *p.Props) CheckResult {
	const name = "Project-denied config keys"

	patterns := props.Tool.Config.NotFromProject
	if len(patterns) == 0 {
		return CheckResult{Name: name, Status: CheckSkip, Message: "none declared"}
	}

	listed := "no project-local config file sets " + strings.Join(patterns, ", ")

	if len(props.DroppedProjectKeys) == 0 {
		return CheckResult{Name: name, Status: CheckPass, Message: listed}
	}

	return CheckResult{
		Name:    name,
		Status:  CheckWarn,
		Message: fmt.Sprintf("%s; %d key(s) the project file sets were ignored, so move them to your own config", listed, len(props.DroppedProjectKeys)),
		Details: strings.Join(props.DroppedProjectKeys, "; "),
	}
}
