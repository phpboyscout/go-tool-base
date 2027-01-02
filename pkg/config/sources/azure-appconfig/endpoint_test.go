package azureappconfig

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/azuresource"
)

func TestOpenStore_AzuresOwnAddressesNeedNoSetting(t *testing.T) {
	for _, address := range []string{
		"https://acme.azconfig.io",
		"https://acme.azconfig.azure.us",
		"https://acme.azconfig.azure.cn",
	} {
		_, err := openStore(t.Context(), settings(t, "endpoint: "+address+"\n"))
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

		w.Header().Set("Sync-Token", "a=1;sn=1") // The SDK panics without one.
		w.Header().Set("Content-Type", "application/vnd.microsoft.appconfig.kvset+json")
		_, _ = w.Write([]byte(`{"items":[{"key":"mytool/log/level","value":"debug","etag":"1"}]}`))
	}))
	t.Cleanup(server.Close)

	yaml := "endpoint: " + server.URL + "\nprefix: mytool/\n"

	_, err := factoryWith(openStore)(t.Context(), settings(t, yaml), bootstrap{})
	require.ErrorIs(t, err, azuresource.ErrEndpointCredential)

	_, err = factoryWith(openStore)(t.Context(), settings(t, yaml+"endpoint_credential: azure\n"), bootstrap{})
	require.ErrorIs(t, err, azuresource.ErrEndpointUnencrypted)
	assert.Empty(t, authorization, "nothing is sent while the setting is missing or wrong")

	b := &reporting{}
	backend, err := factoryWith(openStore)(t.Context(), settings(t, yaml+"endpoint_credential: none\n"), b)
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
