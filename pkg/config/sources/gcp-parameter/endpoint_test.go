package gcpparameter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/gcpsource"
)

func TestFactory_AnEmulatorNeedsTheCredentialSetting(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/nonexistent.json")

	yaml := "project: acme\nparameter: app\nendpoint: http://localhost:8085\n"

	_, err := factoryWith(openParameters)(t.Context(), settings(t, yaml), bootstrap{})
	require.ErrorIs(t, err, gcpsource.ErrEndpointCredential)

	b := &reporting{}
	_, err = factoryWith(openParameters)(t.Context(), settings(t, yaml+"endpoint_credential: none\n"), b)
	require.NoError(t, err)
	assert.Equal(t, "none (endpoint_credential)", b.origin)
}

type reporting struct {
	bootstrap
	origin string
}

func (r *reporting) ReportCredential(origin string) { r.origin = origin }
