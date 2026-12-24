package generator

import (
	"context"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

const keepsWorking = "internal/trustkeys/rotation/ holds a release-rotation key. gtb no longer sets this up for new projects. Yours keeps working."

type rotationLog interface {
	logCapturer
	Reset()
}

func newSignedProject(t *testing.T, cfg SkeletonConfig, prepare func(afero.Fs)) (*Generator, afero.Fs, rotationLog) {
	t.Helper()

	fs := afero.NewMemMapFs()
	prepare(fs)

	buf := logger.NewBuffer()
	g := New(&props.Props{FS: fs, Logger: buf, Config: emptyTestStore(t)}, &Config{Path: "/work", Overwrite: "allow"})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }
	require.NoError(t, g.GenerateSkeleton(context.Background(), cfg))

	return g, fs, buf
}

func rotationText(t *testing.T, fs afero.Fs) string {
	t.Helper()

	return readGenerated(t, fs, "/work/"+signingRootPath) + readGenerated(t, fs, "/work/"+signingTrustKeysPath) +
		readGenerated(t, fs, "/work/.goreleaser.yaml")
}

func TestGenerateSkeleton_ANewSignedProjectHasNoReleaseRotation(t *testing.T) {
	t.Parallel()

	static := signedGitLabConfig(ReleaseChannelStatic)
	static.ReleaseBaseURL = "https://pkg.acme.dev/acme/tool"

	for name, cfg := range map[string]SkeletonConfig{
		"github": signingSkeletonConfig("/work", releaseSigning),
		"gitlab": signedGitLabConfig(ReleaseChannelForge),
		"static": static,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs, buf := newSignedProject(t, cfg, func(afero.Fs) {})

			require.NoError(t, g.RegenerateProject(context.Background()))

			text := rotationText(t, fs)
			assert.NotContains(t, text, rotationAuthorityField)
			assert.NotContains(t, text, "rotate-keys")
			assert.NotContains(t, text, "--rotation")

			exists, _ := afero.Exists(fs, "/work/"+signingRotationDir)
			assert.False(t, exists)
			assert.False(t, buf.Contains("release-rotation key"))
		})
	}
}

func TestRegenerateProject_AProjectWithAReleaseRotationKeyKeepsIt(t *testing.T) {
	t.Parallel()

	g, fs, buf := newSignedProject(t, signingSkeletonConfig("/work", releaseSigning), func(fs afero.Fs) { holdRotationKey(t, fs) })

	for name, run := range map[string]func() error{
		"regenerate project": func() error { return g.RegenerateProject(context.Background()) },
		"enable signing":     func() error { return g.EnableSigning(context.Background(), releaseSigning) },
	} {
		buf.Reset()
		require.NoError(t, run(), name)

		text := rotationText(t, fs)
		assert.Contains(t, text, rotationAuthoritySource, name)
		assert.Contains(t, text, "func RotationAuthorityKeys()", name)
		assert.Contains(t, text, releaseRotationVerifyHook, name)
		assert.True(t, buf.Contains(keepsWorking), name)
	}
}

// An older gtb wired every signed project, key or not.
func TestRegenerateProject_DropsReleaseRotationWithNoKey(t *testing.T) {
	t.Parallel()

	key := "/work/" + signingRotationDir + "/authority.pub"
	g, fs, buf := newSignedProject(t, signingSkeletonConfig("/work", releaseSigning), func(fs afero.Fs) { holdRotationKey(t, fs) })
	require.NoError(t, fs.Remove(key))
	buf.Reset()

	require.NoError(t, g.RegenerateProject(context.Background()))

	text := rotationText(t, fs)
	assert.NotContains(t, text, rotationAuthorityField)
	assert.NotContains(t, text, releaseRotationVerifyHook)
	assert.False(t, buf.Contains("release-rotation key"))

	require.NoError(t, afero.WriteFile(fs, key, []byte("RWkey\n"), 0o600))
	require.NoError(t, g.EnableSigning(context.Background(), releaseSigning))

	assert.NotContains(t, rotationText(t, fs), rotationAuthorityField, "a key added later is not wired")
	assert.True(t, buf.Contains("a release-rotation key that the tool does not use"))
	assert.True(t, buf.Contains("add the line back to props.SigningConfig by hand"))
}

// gtb will not rewrite a root the author protects, so the accessor it calls
// has to stay or the project stops compiling.
func TestRegenerateProject_AProtectedRootKeepsTheAccessorItCalls(t *testing.T) {
	t.Parallel()

	g, fs, _ := newSignedProject(t, signingSkeletonConfig("/work", releaseSigning), func(fs afero.Fs) { holdRotationKey(t, fs) })
	require.NoError(t, fs.Remove("/work/"+signingRotationDir+"/authority.pub"))
	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(signingRootPath+"\n"), 0o600))

	g = New(g.props, &Config{Path: "/work", Overwrite: "allow"})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }

	require.NoError(t, g.RegenerateProject(context.Background()))
	assert.Contains(t, readGenerated(t, fs, "/work/"+signingTrustKeysPath), "func RotationAuthorityKeys()")
}
