package gcpgcs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/gcpsource"
)

// An emulator is read without a Google login.
func TestFactory_ReadsFromAnEmulator(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/nonexistent.json")

	var (
		mu            sync.Mutex
		authorization []string
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authorization = append(authorization, r.Header.Get("Authorization"))
		mu.Unlock()

		if strings.HasPrefix(r.URL.Path, "/storage/v1/") && r.URL.Query().Get("alt") != "media" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"bucket":"acme","name":"config.yaml","size":"21","generation":"1"}`))

			return
		}

		_, _ = w.Write([]byte("log:\n  level: debug\n\n"))
	}))
	t.Cleanup(server.Close)

	yaml := "bucket: acme\nobject: config.yaml\nendpoint: " + server.URL + "/storage/v1/\n"

	_, err := factoryWith(openBucket)(t.Context(), settings(t, yaml), bootstrap{})
	require.ErrorIs(t, err, gcpsource.ErrEndpointCredential)
	assert.Empty(t, authorization, "nothing is sent before the setting is there")

	_, err = factoryWith(openBucket)(t.Context(), settings(t, yaml+"endpoint_credential: google\n"), bootstrap{})
	require.ErrorIs(t, err, gcpsource.ErrEndpointUnencrypted)
	assert.Empty(t, authorization, "the Google credential is never sent over http")

	b := &reporting{}
	backend, err := factoryWith(openBucket)(t.Context(), settings(t, yaml+"endpoint_credential: none\n"), b)
	require.NoError(t, err)
	assert.Equal(t, "debug", resolve(t, backend).GetString("log.level"))
	assert.Equal(t, "none (endpoint_credential)", b.origin)

	mu.Lock()
	defer mu.Unlock()

	assert.NotEmpty(t, authorization)
	assert.Empty(t, strings.Join(authorization, ""))
}

type reporting struct {
	bootstrap
	origin string
}

func (r *reporting) ReportCredential(origin string) { r.origin = origin }
