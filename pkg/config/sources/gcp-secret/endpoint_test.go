package gcpsecret

import (
	"context"
	"net"
	"testing"

	"cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/gcpsource"
)

type emulator struct {
	secretmanagerpb.UnimplementedSecretManagerServiceServer
	authorization []string
}

func (e *emulator) AccessSecretVersion(ctx context.Context, r *secretmanagerpb.AccessSecretVersionRequest) (*secretmanagerpb.AccessSecretVersionResponse, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	e.authorization = append(e.authorization, md.Get("authorization")...)

	return &secretmanagerpb.AccessSecretVersionResponse{
		Name:    r.GetName(),
		Payload: &secretmanagerpb.SecretPayload{Data: []byte(`{"log":{"level":"debug"}}`)},
	}, nil
}

// An unencrypted emulator is read without a Google login.
func TestFactory_ReadsFromAnEmulator(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/nonexistent.json")

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	fake := &emulator{}
	server := grpc.NewServer()
	secretmanagerpb.RegisterSecretManagerServiceServer(server, fake)

	go func() { _ = server.Serve(listener) }()

	t.Cleanup(server.Stop)

	for _, scheme := range []string{"http", "HTTP"} {
		yaml := "project: acme\nsecret: app\nendpoint: " + scheme + "://" + listener.Addr().String() + "\n"

		_, err = factoryWith(openSecrets)(t.Context(), settings(t, yaml), withJSON)
		require.ErrorIs(t, err, gcpsource.ErrEndpointCredential, scheme)

		b := &reporting{bootstrap: withJSON}
		backend, err := factoryWith(openSecrets)(t.Context(), settings(t, yaml+"endpoint_credential: none\n"), b)
		require.NoError(t, err, scheme)
		assert.Equal(t, "debug", resolve(t, backend).GetString("log.level"), scheme)
		assert.Empty(t, fake.authorization, scheme)
		assert.Equal(t, "none (endpoint_credential)", b.origin, scheme)
	}
}

type reporting struct {
	bootstrap
	origin string
}

func (r *reporting) ReportCredential(origin string) { r.origin = origin }
