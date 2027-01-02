package azuresource_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/azuresource"
)

func TestCredentialFor(t *testing.T) {
	const azures, other = "https://acme.azure.test", "https://config.acme.test"

	for name, tt := range map[string]struct {
		address, credential string
		sent                bool
		err                 error
		origin              string
	}{
		"Azure's own needs no setting":       {address: azures, sent: true, origin: azuresource.ChainName},
		"Azure's own can send nothing":       {address: azures, credential: "none", origin: "none (endpoint_credential)"},
		"another address needs the setting":  {address: other, err: azuresource.ErrEndpointCredential, origin: azuresource.ChainName},
		"another address is sent the login":  {address: other, credential: "azure", sent: true, origin: azuresource.ChainName},
		"another address is sent nothing":    {address: other, credential: "none", origin: "none (endpoint_credential)"},
		"http needs the setting":             {address: "http://acme.azure.test", err: azuresource.ErrEndpointCredential, origin: azuresource.ChainName},
		"http is never sent the login":       {address: "HTTP://localhost:8483", credential: "azure", err: azuresource.ErrEndpointUnencrypted, origin: azuresource.ChainName},
		"http can be read without the login": {address: "http://localhost:8483", credential: "none", origin: "none (endpoint_credential)"},
		"an unknown value is refused":        {address: azures, credential: "google", err: azuresource.ErrEndpointCredentialUnknown, origin: azuresource.ChainName},
	} {
		t.Run(name, func(t *testing.T) {
			store, err := config.NewStore(t.Context(), config.WithReaders(
				config.NamedSource{Name: "s", Content: []byte(`endpoint_credential: "` + tt.credential + "\"\n")}))
			require.NoError(t, err)

			cred, err := azuresource.CredentialFor(t.Context(), store.View(), tt.address, "azure.test")
			require.ErrorIs(t, err, tt.err)
			assert.Equal(t, tt.sent, cred != nil)
			assert.Equal(t, tt.origin, azuresource.CredentialOrigin(store.View()))
		})
	}
}
