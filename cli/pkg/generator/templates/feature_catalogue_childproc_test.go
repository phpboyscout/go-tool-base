package templates

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

func TestCatalogueOf_LeavesOutAndRecordsARefusedEntry(t *testing.T) {
	t.Parallel()

	out, code := testutil.InChild(t, func() {
		twice := append([]scaffold.Feature{Descriptions[0]}, Descriptions...)
		got := CatalogueOf(features.NewRegistry().Snapshot(), twice)
		fmt.Println("same length:", len(got) == len(Descriptions))
		fmt.Println(props.StartRefusal())
	})

	assert.Zero(t, code, out)
	assert.Contains(t, out, "same length: true")
	assert.Contains(t, out, "feature is already declared")
}
