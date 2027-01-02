package gcpsource

import (
	"context"
	"net/url"
	"strings"

	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/gcpclient"
)

// The values of a slot's endpoint_credential setting.
const (
	credentialNone   = "none"
	credentialGoogle = "google"
)

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
	googleHost  = "googleapis.com"
)

// The messages carry the remedy themselves: the root keeps a required
// source's message and drops its hint.
var (
	// ErrEndpointCredential is an endpoint that is not Google's in a slot
	// that does not say which credential to use with it.
	ErrEndpointCredential = errors.NewSentinel("gtb.config.sources.gcp.endpoint_credential",
		`endpoint is not an https address under googleapis.com, so the source needs endpoint_credential: "none" for an emulator, or "google" for a private host name that leads to Google`)
	// ErrEndpointCredentialUnknown is an endpoint_credential that is neither value.
	ErrEndpointCredentialUnknown = errors.NewSentinel("gtb.config.sources.gcp.endpoint_credential_unknown",
		`endpoint_credential must be "none" or "google"`)
	// ErrEndpointUnencrypted is a slot asked to use the Google credential
	// over http.
	ErrEndpointUnencrypted = errors.NewSentinel("gtb.config.sources.gcp.endpoint_unencrypted",
		`endpoint_credential "google" needs an endpoint without http://`)
)

// chainName names where the credential comes from when one is used.
const chainName = "Application Default Credentials"

// CredentialOrigin names where the slot's credential comes from, for doctor
// (spec 0204 D10).
func CredentialOrigin(settings config.Reader) string {
	if settings.GetString("endpoint") != "" && settings.GetString("endpoint_credential") == credentialNone {
		return "none (endpoint_credential)"
	}

	return chainName
}

// ClientOptions resolves the client options for a slot of an HTTP service,
// for the service the scope names.
func ClientOptions(ctx context.Context, settings config.Reader, scope string) ([]option.ClientOption, error) {
	endpoint := settings.GetString("endpoint")

	opts, err := credentialOptions(ctx, settings, endpoint, scope)
	if err != nil || endpoint == "" {
		return opts, err
	}

	return append(opts, option.WithEndpoint(endpoint)), nil
}

// GRPCClientOptions is ClientOptions for a gRPC service. Google's gRPC
// clients take a bare host and port, so a scheme is turned into one.
func GRPCClientOptions(ctx context.Context, settings config.Reader, scope string) ([]option.ClientOption, error) {
	endpoint := settings.GetString("endpoint")

	opts, err := credentialOptions(ctx, settings, endpoint, scope)
	if err != nil || endpoint == "" {
		return opts, err
	}

	// A bare host:port does not parse as a URL.
	if !strings.Contains(endpoint, "://") {
		return append(opts, option.WithEndpoint(endpoint)), nil
	}

	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, errors.Wrap(err, "reading the endpoint")
	}

	switch u.Scheme {
	case schemeHTTP:
		opts = append(opts, option.WithGRPCDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())))
	case schemeHTTPS:
	default:
		return append(opts, option.WithEndpoint(endpoint)), nil
	}

	return append(opts, option.WithEndpoint(u.Host)), nil
}

// credentialOptions decides whether the endpoint is used with the ambient
// credential. The credential is looked up only when it is used, so an emulator
// needs no Google login.
func credentialOptions(ctx context.Context, settings config.Reader, endpoint, scope string) ([]option.ClientOption, error) {
	if endpoint != "" {
		switch settings.GetString("endpoint_credential") {
		case credentialNone:
			return []option.ClientOption{option.WithoutAuthentication()}, nil
		case credentialGoogle:
			if isPlainHTTP(endpoint) {
				return nil, ErrEndpointUnencrypted
			}
		case "":
			if !isGoogles(endpoint) {
				return nil, ErrEndpointCredential
			}
		default:
			return nil, ErrEndpointCredentialUnknown
		}
	}

	return gcpclient.Ambient(gcpclient.WithScopes(scope)).GCPClientOptions(ctx)
}

func isPlainHTTP(endpoint string) bool {
	return strings.HasPrefix(strings.ToLower(endpoint), schemeHTTP+"://")
}

// isGoogles reports whether an endpoint is an https address, or a bare host,
// at or under googleapis.com. Anything it cannot read is not.
func isGoogles(endpoint string) bool {
	if !strings.Contains(endpoint, "://") {
		endpoint = schemeHTTPS + "://" + endpoint
	}

	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != schemeHTTPS || u.User != nil {
		return false
	}

	host := strings.ToLower(u.Hostname())

	return host == googleHost || strings.HasSuffix(host, "."+googleHost)
}
