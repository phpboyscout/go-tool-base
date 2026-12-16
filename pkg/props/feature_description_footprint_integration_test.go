package props_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
)

// A feature's description package is what the generator imports to offer the
// feature without linking it (spec 0227 D3), so it may reach nothing that props
// and pkg/scaffold do not already reach. One import of the feature itself, or
// of its backend, and gtb links the feature again.
func TestFeatureDescriptionsReachNothingButPropsAndScaffold(t *testing.T) {
	testutil.SkipIfNotIntegration(t, "deps")

	t.Parallel()

	const module = "gitlab.com/phpboyscout/go-tool-base"

	allowed := deps(t, module+"/pkg/props", module+"/pkg/scaffold")

	for _, description := range []string{
		module + "/pkg/mcp/feature",
		module + "/pkg/setup/keychain/feature",
		module + "/pkg/pluginhost/feature",
	} {
		var extra []string

		for _, d := range deps(t, description) {
			if d != description && !slices.Contains(allowed, d) {
				extra = append(extra, d)
			}
		}

		assert.Emptyf(t, extra, "%s reaches packages beyond props and pkg/scaffold", description)
	}
}

// The generator offers mcp, keychain and the plugin host through their descriptions, so it must
// not reach any of them (spec 0227 Destination). gtb's own binary links mcp
// and keychain from cli/cmd/gtb, because it uses them itself.
func TestTheGeneratorDoesNotLinkTheFeaturesItOffers(t *testing.T) {
	testutil.SkipIfNotIntegration(t, "deps")

	t.Parallel()

	const module = "gitlab.com/phpboyscout/go-tool-base"

	generatorDeps := deps(t, module+"/cli/pkg/generator/...")
	for _, feature := range []string{module + "/pkg/mcp", module + "/pkg/setup/keychain", module + "/pkg/pluginhost"} {
		assert.NotContainsf(t, generatorDeps, feature, "the generator links %s; it should import %s/feature", feature, feature)
	}
}
