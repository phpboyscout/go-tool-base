package templates

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"

	_ "gitlab.com/phpboyscout/go-tool-base/pkg/mcp"
	_ "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
	_ "gitlab.com/phpboyscout/go-tool-base/pkg/setup/keychain"
)

// TestDescriptions_EqualWhatTheLinksRegister: each link package registers its
// description's descriptor, so the runtime and the generator read one value
// (spec 0227 D3). The test binary links them all, which gtb's generator does not.
func TestDescriptions_EqualWhatTheLinksRegister(t *testing.T) {
	t.Parallel()

	snapshot := features.Default().Snapshot()

	for _, f := range Descriptions {
		want := f.Descriptor()

		got, ok := snapshot.Lookup(want.ID)
		if assert.Truef(t, ok, "%q is not registered by its link package", want.ID) {
			assert.Equalf(t, want, got.(props.FeatureDescriptor), "%q: the link registers a different descriptor", want.ID)
		}
	}
}
