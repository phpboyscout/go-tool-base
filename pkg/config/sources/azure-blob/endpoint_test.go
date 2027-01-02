package azureblob

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/azuresource"
)

func TestOpenContainer_AzuresOwnAddressesNeedNoSetting(t *testing.T) {
	for _, address := range []string{
		"https://acme.blob.core.windows.net",
		"https://acme.z01.blob.storage.azure.net/",
		"https://acme.blob.core.usgovcloudapi.net",
		"https://acme.blob.core.chinacloudapi.cn",
	} {
		_, err := openContainer(t.Context(), settings(t, "service_url: "+address+"\ncontainer: config\n"))
		require.NoError(t, err, address)
	}
}

func TestFactory_ReadsFromAnotherAddressWithoutTheLogin(t *testing.T) {
	var (
		mu            sync.Mutex
		authorization []string
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authorization = append(authorization, r.Header.Get("Authorization"))
		mu.Unlock()

		_, _ = w.Write([]byte("log:\n  level: debug\n"))
	}))
	t.Cleanup(server.Close)

	yaml := "service_url: " + server.URL + "\ncontainer: config\nblob: c.yaml\n"

	_, err := factoryWith(openContainer)(t.Context(), settings(t, yaml), bootstrap{})
	require.ErrorIs(t, err, azuresource.ErrEndpointCredential)

	_, err = factoryWith(openContainer)(t.Context(), settings(t, yaml+"endpoint_credential: azure\n"), bootstrap{})
	require.ErrorIs(t, err, azuresource.ErrEndpointUnencrypted)
	assert.Empty(t, authorization, "nothing is sent while the setting is missing or wrong")

	b := &reporting{}
	backend, err := factoryWith(openContainer)(t.Context(), settings(t, yaml+"endpoint_credential: none\n"), b)
	require.NoError(t, err)
	assert.Equal(t, "debug", resolve(t, backend).GetString("log.level"))
	assert.Equal(t, "none (endpoint_credential)", b.origin)

	mu.Lock()
	defer mu.Unlock()

	require.NotEmpty(t, authorization)

	for _, sent := range authorization {
		assert.Empty(t, sent)
	}
}

type reporting struct {
	bootstrap
	origin string
}

func (r *reporting) ReportCredential(origin string) { r.origin = origin }
