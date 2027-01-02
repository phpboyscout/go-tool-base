package trustkeys

import (
	"fmt"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// An unreadable trust anchor must stop the tool, never yield an empty set that
// would let verification fall open.
func TestUnreadableKeys_RefuseTheStart(t *testing.T) {
	t.Parallel()

	out, code := testutil.InChild(t, func() {
		keys := orRefuse([][]byte{[]byte("partial")}, fs.ErrPermission)
		fmt.Println("nil:", keys == nil, props.StartRefusal())
	})

	assert.Zero(t, code, out)
	assert.Contains(t, out, "nil: true this tool was built with a mistake in its start-up code: permission denied")
}
