package doctor

import (
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// Spec 0231 D5: doctor lists the patterns and names any key the project file
// set that was dropped on this run.
func TestCheckNotFromProjectKeys(t *testing.T) {
	t.Parallel()

	declared := p.Tool{Name: "t", Config: p.ConfigSpec{NotFromProject: []string{"accounts.**"}}}

	t.Run("nothing declared skips", func(t *testing.T) {
		t.Parallel()

		res := checkNotFromProjectKeys(t.Context(), &p.Props{Tool: p.Tool{Name: "t"}})

		assert.Equal(t, "Project-denied config keys", res.Name)
		assert.Equal(t, CheckSkip, res.Status)
	})

	t.Run("nothing dropped passes", func(t *testing.T) {
		t.Parallel()

		res := checkNotFromProjectKeys(t.Context(), &p.Props{Tool: declared})

		assert.Equal(t, CheckPass, res.Status)
		assert.Equal(t, "no project-local config file sets accounts.**", res.Message)
	})

	t.Run("a dropped key warns by name", func(t *testing.T) {
		t.Parallel()

		res := checkNotFromProjectKeys(t.Context(), &p.Props{
			Tool:               declared,
			DroppedProjectKeys: []string{"accounts.github.token"},
		})

		assert.Equal(t, CheckWarn, res.Status)
		assert.Contains(t, res.Message, "accounts.**")
		assert.Equal(t, "accounts.github.token", res.Details)
	})
}

func TestDefaultChecks_IncludeNotFromProjectKeys(t *testing.T) {
	t.Parallel()

	want := reflect.ValueOf(checkNotFromProjectKeys).Pointer()

	assert.True(t, slices.ContainsFunc(DefaultChecks(nil), func(c CheckFunc) bool {
		return reflect.ValueOf(c).Pointer() == want
	}))
}
