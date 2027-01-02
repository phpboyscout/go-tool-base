package gcpsource_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/api/option"

	"gitlab.com/phpboyscout/go/config"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/gcpsource"
	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/gcpsource/gcpsourcetest"
)

type resolver func(context.Context, config.Reader, string) ([]option.ClientOption, error)

var resolvers = map[string]resolver{
	"http": gcpsource.ClientOptions,
	"grpc": gcpsource.GRPCClientOptions,
}

// breakCredentials makes any credential lookup fail, so a success proves
// that none happened.
func breakCredentials(t *testing.T) {
	t.Helper()
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", filepath.Join(t.TempDir(), "absent.json"))
}

func TestClientOptions_GooglesOwnAddressesNeedNoSetting(t *testing.T) {
	gcpsourcetest.Isolate(t)

	// Google's gRPC clients can't dial an address that has a scheme.
	for endpoint, dialled := range map[string]string{
		"storage.googleapis.com":                            "storage.googleapis.com",
		"secretmanager.europe-west2.rep.googleapis.com:443": "secretmanager.europe-west2.rep.googleapis.com:443",
		"https://storage.googleapis.com/storage/v1/":        "storage.googleapis.com",
		"https://storage-acme.p.googleapis.com":             "storage-acme.p.googleapis.com",
		"HTTPS://Storage.GoogleAPIs.com":                    "Storage.GoogleAPIs.com",
	} {
		for name, resolve := range resolvers {
			plain, err := resolve(t.Context(), settings(t, "project: acme\n"), gcpsource.ScopeCloudPlatform)
			require.NoError(t, err)

			got, err := resolve(t.Context(), settings(t, "endpoint: "+endpoint+"\n"), gcpsource.ScopeCloudPlatform)
			require.NoError(t, err, "%s %s", name, endpoint)
			require.Len(t, got, len(plain)+1, "%s %s: the ambient options and the endpoint", name, endpoint)

			want := endpoint
			if name == "grpc" {
				want = dialled
			}

			assert.Equal(t, option.WithEndpoint(want), got[len(got)-1], "%s %s", name, endpoint)
		}
	}
}

// Broken credentials prove that the refusal comes before any lookup.
func TestClientOptions_AnyOtherAddressNeedsTheSetting(t *testing.T) {
	gcpsourcetest.Isolate(t)
	breakCredentials(t)

	for _, endpoint := range []string{
		"localhost:8085",
		"http://localhost:4443/storage/v1/",
		"http://storage.googleapis.com",
		"https://storage.acme.internal",
		"https://storage.googleapis.com.acme.test",
		"https://notgoogleapis.com",
		"acme.test/storage.googleapis.com",
		"acme.test#.googleapis.com",
		"https://storage.googleapis.com@acme.test",
		"https://acme@storage.googleapis.com",
		"dns://acme.test/storage.googleapis.com",
		"unix:///run/storage.googleapis.com",
		"https://[::1",
	} {
		for name, resolve := range resolvers {
			_, err := resolve(t.Context(), settings(t, "endpoint: '"+endpoint+"'\n"), gcpsource.ScopeCloudPlatform)
			require.ErrorIs(t, err, gcpsource.ErrEndpointCredential, "%s %s", name, endpoint)
			assert.Contains(t, err.Error(), "endpoint_credential")
			assert.Contains(t, err.Error(), `"none"`)
			assert.Contains(t, err.Error(), `"google"`)
		}
	}
}

func TestClientOptions_NoneLooksNoCredentialUp(t *testing.T) {
	gcpsourcetest.Isolate(t)
	breakCredentials(t)

	for name, resolve := range resolvers {
		for _, endpoint := range []string{"localhost:8085", "http://localhost:8085", "storage.googleapis.com"} {
			_, err := resolve(t.Context(), settings(t, "endpoint: "+endpoint+"\nendpoint_credential: none\n"), gcpsource.ScopeCloudPlatform)
			require.NoError(t, err, "%s %s", name, endpoint)
		}
	}
}

func TestClientOptions_GoogleUsesTheCredential(t *testing.T) {
	gcpsourcetest.Isolate(t)

	yaml := "endpoint: secrets.acme.internal\nendpoint_credential: google\n"

	for name, resolve := range resolvers {
		_, err := resolve(t.Context(), settings(t, yaml), gcpsource.ScopeCloudPlatform)
		require.NoError(t, err, name)
	}

	breakCredentials(t)

	for name, resolve := range resolvers {
		_, err := resolve(t.Context(), settings(t, yaml), gcpsource.ScopeCloudPlatform)
		require.Error(t, err, "%s: the credential is looked up", name)
	}
}

func TestClientOptions_RefusesAnUnknownValue(t *testing.T) {
	gcpsourcetest.Isolate(t)

	for name, resolve := range resolvers {
		for _, endpoint := range []string{"localhost:8085", "storage.googleapis.com"} {
			_, err := resolve(t.Context(), settings(t, "endpoint: "+endpoint+"\nendpoint_credential: nope\n"), gcpsource.ScopeCloudPlatform)
			require.ErrorIs(t, err, gcpsource.ErrEndpointCredentialUnknown, "%s %s", name, endpoint)
		}
	}
}

// Without an endpoint the setting has nothing to say.
func TestClientOptions_TheSettingAloneChangesNothing(t *testing.T) {
	gcpsourcetest.Isolate(t)

	plain, err := gcpsource.ClientOptions(t.Context(), settings(t, "project: acme\n"), gcpsource.ScopeCloudPlatform)
	require.NoError(t, err)

	got, err := gcpsource.ClientOptions(t.Context(), settings(t, "endpoint_credential: none\n"), gcpsource.ScopeCloudPlatform)
	require.NoError(t, err)
	assert.Len(t, got, len(plain))
	assert.Equal(t, "Application Default Credentials", gcpsource.CredentialOrigin(settings(t, "endpoint_credential: none\n")))
}

func TestTheGoogleCredentialIsRefusedOverHTTP(t *testing.T) {
	gcpsourcetest.Isolate(t)

	for _, endpoint := range []string{"http://acme.internal/", "HTTP://acme.internal/", "http://storage.googleapis.com"} {
		slot := settings(t, "endpoint: "+endpoint+"\nendpoint_credential: google\n")

		_, err := gcpsource.ClientOptions(t.Context(), slot, gcpsource.ScopeCloudPlatform)
		require.ErrorIs(t, err, gcpsource.ErrEndpointUnencrypted, endpoint)

		_, err = gcpsource.GRPCClientOptions(t.Context(), slot, gcpsource.ScopeCloudPlatform)
		require.ErrorIs(t, err, gcpsource.ErrEndpointUnencrypted, endpoint)
	}
}

func TestCredentialOrigin(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Application Default Credentials", gcpsource.CredentialOrigin(settings(t, "project: acme\n")))
	assert.Equal(t, "Application Default Credentials",
		gcpsource.CredentialOrigin(settings(t, "endpoint: a.internal\nendpoint_credential: google\n")))
	assert.Equal(t, "none (endpoint_credential)",
		gcpsource.CredentialOrigin(settings(t, "endpoint: localhost:1\nendpoint_credential: none\n")))
}

// gRPC has schemes of its own, which its client reads itself.
func TestGRPCClientOptions_LeavesAnotherSchemeAsItIs(t *testing.T) {
	const endpoint = "dns:///emulator.internal:8085"

	opts, err := gcpsource.GRPCClientOptions(t.Context(), settings(t, "endpoint: "+endpoint+"\nendpoint_credential: none\n"), "https://example.test/scope")
	require.NoError(t, err)
	assert.Equal(t, []option.ClientOption{option.WithoutAuthentication(), option.WithEndpoint(endpoint)}, opts)
}
