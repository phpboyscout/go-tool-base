package doctor

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// A tool with release keys that does not require signatures installs an
// unsigned or unverifiable update, so doctor warns (go-tool-base#278).
func TestCheckRequireSignature(t *testing.T) {
	t.Parallel()

	required := true
	notRequired := false

	withKeys := func(yaml string, baseline *bool) *p.Props {
		return &p.Props{
			Config: testutil.StoreFromYAML(t, yaml),
			Tool: p.Tool{Name: "t", Signing: p.SigningConfig{
				EmbeddedKeys:     [][]byte{[]byte("a release key")},
				RequireSignature: baseline,
			}},
		}
	}

	t.Run("a tool with no release key is skipped", func(t *testing.T) {
		t.Parallel()

		res := checkRequireSignature(context.Background(), &p.Props{Config: testutil.StoreFromYAML(t, "{}\n"), Tool: p.Tool{Name: "t"}})
		assert.Equal(t, CheckSkip, res.Status, res.Message)
	})

	t.Run("update disabled is skipped", func(t *testing.T) {
		t.Parallel()

		props := withKeys("{}\n", nil)
		props.Tool.Features = p.SetFeatures(p.Disable(p.UpdateCmd))
		assert.Equal(t, CheckSkip, checkRequireSignature(context.Background(), props).Status)
	})

	t.Run("release keys without require_signature warn and name the fix", func(t *testing.T) {
		t.Parallel()

		res := checkRequireSignature(context.Background(), withKeys("{}\n", nil))
		require.Equal(t, CheckWarn, res.Status, res.Message)
		assert.Contains(t, res.Message, setup.ConfigKeyUpdateRequireSignature)
		assert.Contains(t, res.Details, "gtb enable signing --require-signature")
	})

	t.Run("an external key email without require_signature warns", func(t *testing.T) {
		t.Parallel()

		props := withKeys("{}\n", &notRequired)
		props.Tool.Signing.EmbeddedKeys = nil
		props.Tool.Signing.ExternalKeyEmail = "release@example.org"
		assert.Equal(t, CheckWarn, checkRequireSignature(context.Background(), props).Status)
	})

	t.Run("an external key email set only in config warns", func(t *testing.T) {
		t.Parallel()

		props := withKeys("update:\n  external_key_email: release@example.org\n", nil)
		props.Tool.Signing.EmbeddedKeys = nil
		assert.Equal(t, CheckWarn, checkRequireSignature(context.Background(), props).Status)
	})

	t.Run("a tool that requires signatures passes", func(t *testing.T) {
		t.Parallel()

		res := checkRequireSignature(context.Background(), withKeys("{}\n", &required))
		assert.Equal(t, CheckPass, res.Status, res.Message)
	})

	t.Run("a user who turns it on passes", func(t *testing.T) {
		t.Parallel()

		res := checkRequireSignature(context.Background(), withKeys("update:\n  require_signature: true\n", &notRequired))
		assert.Equal(t, CheckPass, res.Status, res.Message)
	})

	t.Run("a user who turns it off warns", func(t *testing.T) {
		t.Parallel()

		res := checkRequireSignature(context.Background(), withKeys("update:\n  require_signature: false\n", &required))
		assert.Equal(t, CheckWarn, res.Status, res.Message)
	})

	t.Run("it is in the default check set", func(t *testing.T) {
		t.Parallel()

		want := reflect.ValueOf(checkRequireSignature).Pointer()
		found := false

		for _, check := range DefaultChecks(&p.Props{}) {
			if reflect.ValueOf(check).Pointer() == want {
				found = true
			}
		}

		assert.True(t, found, "checkRequireSignature must be a default check")
	})
}
