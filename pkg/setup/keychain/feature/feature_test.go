package feature_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/keychain/feature"
)

func TestFeature_IsAnOptionlessLink(t *testing.T) {
	t.Parallel()

	f := feature.Feature{}

	d := f.Descriptor()
	assert.Equal(t, feature.ID, d.ID)
	assert.Equal(t, props.KindLink, d.Kind)
	assert.Equal(t, feature.PackagePath, d.ConstPackage)
	assert.False(t, d.Default, "the manifest entry turns it on, not a default")
	assert.Empty(t, f.Options())

	spec, err := f.Spec(nil)
	require.NoError(t, err)
	require.NoError(t, spec.Validate())
	assert.Empty(t, spec.Files)
}
