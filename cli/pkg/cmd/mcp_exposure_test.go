package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestReportMCPExposure_WarnsOfAPathItCannotFind(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		unseen []string
		warns  bool
	}{
		"found":     {},
		"not found": {unseen: []string{"helo"}, warns: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			log := logger.NewBuffer()
			ReportMCPExposure(&props.Props{Logger: log}, generator.MCPExposureReport{
				Tool: "mytool", Listed: []string{"helo"}, Unseen: tt.unseen,
			}, true)

			assert.Equal(t, tt.warns, log.Contains("gtb cannot find helo"))
		})
	}
}
