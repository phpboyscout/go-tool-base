package root_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd/root"
	ver "gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// gtb's releases have been signed since v0.12.2, so its own updater fails closed.
func TestNewCmdRoot_RequiresASignatureCrossCheckedOverWKD(t *testing.T) {
	t.Parallel()

	_, p, err := root.NewCmdRoot(ver.Info{})
	require.NoError(t, err)

	signing := p.Tool.Signing
	require.NotNil(t, signing.RequireChecksum)
	assert.True(t, *signing.RequireChecksum)
	require.NotNil(t, signing.RequireSignature)
	assert.True(t, *signing.RequireSignature)
	assert.Equal(t, "release-v2@phpboyscout.uk", signing.ExternalKeyEmail)
}
