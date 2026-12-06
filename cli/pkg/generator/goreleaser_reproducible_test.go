package generator

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// Two builds of one tag give the same bytes only when nothing in the build
// reads the clock (go-tool-base#279).
func TestGeneratedGoreleaserBuildsAreReproducible(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	g := newSkeletonGeneratorForTest(t, fs)
	require.NoError(t, g.GenerateSkeleton(context.Background(), signingSkeletonConfig("/work", ManifestSigning{})))

	raw, err := afero.ReadFile(fs, "/work/.goreleaser.yaml")
	require.NoError(t, err)

	var doc struct {
		Builds []struct {
			Flags        []string `yaml:"flags"`
			Ldflags      []string `yaml:"ldflags"`
			ModTimestamp string   `yaml:"mod_timestamp"`
		} `yaml:"builds"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	require.NotEmpty(t, doc.Builds)

	for _, b := range doc.Builds {
		assert.Contains(t, b.Flags, "-trimpath")
		assert.Equal(t, "{{ .CommitTimestamp }}", b.ModTimestamp)

		ldflags := strings.Join(b.Ldflags, " ")
		assert.Contains(t, ldflags, "/internal/version.date={{.CommitDate}}")
		assert.NotContains(t, ldflags, ".Date}}", "the build time makes every build differ")
	}
}
