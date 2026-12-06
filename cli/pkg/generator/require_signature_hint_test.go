package generator

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/forge"
)

func countRequireSignatureHints(log interface{ Messages() []string }) int {
	n := 0

	for _, msg := range log.Messages() {
		if strings.Contains(msg, "gtb enable signing --require-signature") {
			n++
		}
	}

	return n
}

func generateSigningSkeletonWithLog(t *testing.T, signing ManifestSigning) (*Generator, interface{ Messages() []string }) {
	t.Helper()

	log := logger.NewBuffer()
	g := New(&props.Props{FS: afero.NewMemMapFs(), Logger: log, Config: emptyTestStore(t)}, &Config{})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }

	require.NoError(t, g.GenerateSkeleton(context.Background(), signingCIConfig(forge.GitlabFeature, "/work", signing)))
	g.config.Path = "/work"

	return g, log
}

// Signing on without require_signature installs unsigned updates; the
// generator reminds the author once per run (go-tool-base#278).
func TestRequireSignatureHint(t *testing.T) {
	t.Parallel()

	t.Run("generate prints it once", func(t *testing.T) {
		t.Parallel()

		_, log := generateSigningSkeletonWithLog(t, ManifestSigning{Enabled: true})
		assert.Equal(t, 1, countRequireSignatureHints(log))
	})

	t.Run("regenerate prints it once and succeeds", func(t *testing.T) {
		t.Parallel()

		g, log := generateSigningSkeletonWithLog(t, ManifestSigning{Enabled: true})
		before := countRequireSignatureHints(log)

		require.NoError(t, g.RegenerateProject(context.Background()))
		assert.Equal(t, 1, countRequireSignatureHints(log)-before)
	})

	t.Run("a tool that requires signatures is not told", func(t *testing.T) {
		t.Parallel()

		g, log := generateSigningSkeletonWithLog(t, ManifestSigning{Enabled: true, RequireSignature: true})
		require.NoError(t, g.RegenerateProject(context.Background()))
		assert.Zero(t, countRequireSignatureHints(log))
	})

	t.Run("a tool without signing is not told", func(t *testing.T) {
		t.Parallel()

		g, log := generateSigningSkeletonWithLog(t, ManifestSigning{})
		require.NoError(t, g.RegenerateProject(context.Background()))
		assert.Zero(t, countRequireSignatureHints(log))
	})
}
