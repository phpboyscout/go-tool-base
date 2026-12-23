package config_test

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/config"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func TestNewCmdConfig_ExcludingItTakesItsDefaultsOffMCP(t *testing.T) {
	t.Parallel()

	exposed := func(cmd *cobra.Command) []string {
		var names []string

		for _, sub := range cmd.Commands() {
			if setup.IsExposedToMCP(sub) {
				names = append(names, sub.Name())
			}
		}

		return names
	}

	p := &props.Props{Tool: props.Tool{Name: "tool"}, Logger: logger.NewNoop()}

	assert.ElementsMatch(t, []string{"get", "list", "validate"}, exposed(config.NewCmdConfig(p).Command))
	assert.Empty(t, exposed(setup.ExcludeFromMCP(config.NewCmdConfig(p)).Command))
}
