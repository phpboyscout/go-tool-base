package azuresource

import (
	"context"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/config/sources/internal/sourceendpoint"
)

// The values of a slot's endpoint_credential setting.
const (
	credentialNone  = "none"
	credentialAzure = "azure"
)

// The messages carry the remedy themselves: the root keeps a required
// source's message and drops its hint.
var (
	// ErrEndpointCredential is an address that is not Azure's in a slot that
	// does not say which credential to use with it.
	ErrEndpointCredential = errors.NewSentinel("gtb.config.sources.azure.endpoint_credential",
		`the source's address is not one of Azure's own https addresses, so it needs endpoint_credential: "azure" to send it the Azure login, or "none" to send no login`)
	// ErrEndpointCredentialUnknown is an endpoint_credential that is neither value.
	ErrEndpointCredentialUnknown = errors.NewSentinel("gtb.config.sources.azure.endpoint_credential_unknown",
		`endpoint_credential must be "azure" or "none"`)
	// ErrEndpointUnencrypted is a slot asked to send the Azure login over http.
	ErrEndpointUnencrypted = errors.NewSentinel("gtb.config.sources.azure.endpoint_unencrypted",
		`endpoint_credential "azure" needs an address without http://`)
)

// CredentialOrigin names where the slot's credential comes from, for doctor
// (spec 0204 D10).
func CredentialOrigin(settings config.Reader) string {
	if settings.GetString("endpoint_credential") == credentialNone {
		return "none (endpoint_credential)"
	}

	return ChainName
}

// CredentialFor is Credential for a slot that reads from address. The
// credential is nil when the slot asks for none. Any address that is not under
// one of domains has to say which it wants.
func CredentialFor(ctx context.Context, settings config.Reader, address string, domains ...string) (azcore.TokenCredential, error) {
	var none azcore.TokenCredential

	switch settings.GetString("endpoint_credential") {
	case credentialNone:
		return none, nil
	case credentialAzure:
		if sourceendpoint.IsPlainHTTP(address) {
			return nil, ErrEndpointUnencrypted
		}
	case "":
		if !sourceendpoint.Under(address, domains...) {
			return nil, ErrEndpointCredential
		}
	default:
		return nil, ErrEndpointCredentialUnknown
	}

	return Credential(ctx, settings)
}
