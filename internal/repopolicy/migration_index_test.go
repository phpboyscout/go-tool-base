package repopolicy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrationIndex_ListsEveryNote(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(repoRoot(t), "docs", "reference", "migration")

	index, err := os.ReadFile(filepath.Join(dir, "index.md"))
	require.NoError(t, err)

	notes, err := filepath.Glob(filepath.Join(dir, "v*.md"))
	require.NoError(t, err)
	require.NotEmpty(t, notes)

	for _, note := range notes {
		assert.Contains(t, string(index), "]("+filepath.Base(note)+")", "add a row for it to docs/reference/migration/index.md")
	}
}
