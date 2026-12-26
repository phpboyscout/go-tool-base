package generate

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestSlackTeamFlag_ExampleIsAccepted(t *testing.T) {
	t.Parallel()

	flag := NewCmdSkeleton(&props.Props{Logger: logger.NewNoop()}, &SharedFlags{}).Flags().Lookup("slack-team")
	require.NotNil(t, flag)

	example := regexp.MustCompile(`e\.g\. ([^)]+)\)`).FindStringSubmatch(flag.Usage)
	require.Len(t, example, 2)
	assert.NoError(t, generator.ValidateSlackTeam(example[1]))
}
