package generator

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGoVersion_IsTheManifests pins spec 0197 D3: regenerate renders the go
// directive the manifest records, not the toolchain the author happens to
// run today; generate records what it resolved; an older manifest without
// the field gains the running toolchain once, and keeps it.
func TestGoVersion_IsTheManifests(t *testing.T) {
	t.Parallel()

	m := Manifest{Version: ManifestVersion{GoToolBase: "v1", Go: "1.26"}}
	assert.Equal(t, "1.26", buildSkeletonTemplateDataFrom(m).GoVersion, "regenerate reads version.go")

	recorded := manifestFromSkeletonConfig(SkeletonConfig{Name: "t", Repo: "o/t", Host: "github.com"}, nil, "v1")
	assert.Equal(t, goVersionNumber(runtime.Version()), recorded.Version.Go, "generate records the resolved version, not an empty override")

	older := &Manifest{Properties: ManifestProperties{Name: "t"}}
	changed, err := deriveMissingManifestFields(older)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, goVersionNumber(runtime.Version()), older.Version.Go, "an older manifest gains the field")

	changed, err = deriveMissingManifestFields(older)
	require.NoError(t, err)
	assert.False(t, changed, "and keeps it on the next run")
}

func TestGoVersionNumber(t *testing.T) {
	t.Parallel()

	for toolchain, want := range map[string]string{
		"go1.27.1":                "1.27.1",
		"go1.28rc1":               "1.28rc1",
		"go1.27.1 X:jsonv2":       "1.27.1",
		"go1.27.1-X:nogreenteagc": "1.27.1",
	} {
		assert.Equal(t, want, goVersionNumber(toolchain), toolchain)
		require.NoError(t, ValidateGoVersion(goVersionNumber(toolchain)), toolchain)
	}
}

func TestValidateGoVersion(t *testing.T) {
	t.Parallel()

	for _, version := range []string{"", "1.27", "1.27.1", "1.28rc1"} {
		require.NoError(t, ValidateGoVersion(version), version)
	}

	for _, version := range []string{"go1.27", "1", "1.27\n", "1.27 // x", "latest", "1.27\u202e", "\u0661.27"} {
		require.ErrorIs(t, ValidateGoVersion(version), ErrInvalidInput, "%q", version)
	}
}
