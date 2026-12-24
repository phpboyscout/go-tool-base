package root_test

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/changelog"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/doctor"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/version"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func TestBuiltIns_AreOnMCPOnlyByDefault(t *testing.T) {
	t.Parallel()

	for name, build := range map[string]func(*props.Props) *setup.Command{
		"changelog": changelog.NewCmdChangelog,
		"doctor":    doctor.NewCmdDoctor,
		"version":   version.NewCmdVersion,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := &props.Props{Tool: props.Tool{Name: "tool"}, Logger: logger.NewNoop()}

			group := func() *setup.Command {
				return setup.Wrap("", &cobra.Command{Use: "group"})
			}

			open, excluded := build(p).Command, build(p).Command
			group().AddCommand(open)
			setup.ExcludeFromMCP(group()).AddCommand(excluded)

			assert.True(t, setup.IsExposedToMCP(open))
			assert.False(t, setup.IsExposedToMCP(excluded), "a parent's exclusion covers a framework default")
		})
	}
}
