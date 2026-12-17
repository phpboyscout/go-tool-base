package props

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The cases go/config's TestMatchPattern pins (v0.22.1), so the restatement
// cannot drift from the store's own matching unnoticed.
func TestFileOnlyPatternMatches_AgreesWithGoConfig(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		pattern, key string
		want         bool
	}{
		{"db.host", "db.host", true},
		{"db.host", "db.port", false},
		{"db.host", "db", false},
		{"db.host", "db.host.name", false},
		{"db.*", "db.host", true},
		{"db.*", "db.primary.host", false},
		{"db.*", "db", false},
		{"db.*.host", "db.primary.host", true},
		{"db.*.host", "db.a.b.host", false},
		{"*.host", "db.host", true},
		{"db.**", "db.primary.host", true},
		{"db.**", "db.host", true},
		{"db.**", "db", false},
		{"db.**", "cache.host", false},
		{"**", "anything.at.all", true},
		{"db", "database.host", false},
		{"**", "db", true},
		{"DB.Host", "db.host", true},
	} {
		assert.Equal(t, c.want, fileOnlyPatternMatches(c.pattern, c.key), "%s against %s", c.pattern, c.key)
	}
}
