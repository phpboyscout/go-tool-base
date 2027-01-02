package forge

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestRegisterBundle_AForgeWithNoBundleRefusesTheStart(t *testing.T) {
	t.Parallel()

	out, code := testutil.InChild(t, func() {
		registerBundle("nosuchforge", "nosuchforge")
		fmt.Println(props.StartRefusal())
	})

	assert.Zero(t, code, out)
	assert.Contains(t, out, "forge: the embedded config bundle for nosuchforge: open bundles/nosuchforge")
}
