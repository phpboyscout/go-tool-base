package pluginhost

import (
	"context"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"

	"gitlab.com/phpboyscout/go-tool-base/pkg/credentialposture"
)

// ErrSecretRefused is a plugin asking for a secret it did not list, one
// outside its own plugins.<name> subtree, or one its trust record does not
// approve (spec 0223 D35, D42, D63).
var ErrSecretRefused = errors.NewSentinel("gtb.pluginhost.secret_refused", "the plugin may not have this secret")

// secretGrant is what a run may ask for: the secrets the plugin listed in
// Describe, and those its trust record approves. A plugin never trusted has
// no record, so it approves nothing (D42).
type secretGrant struct {
	listed   []string
	approved []string
}

// answerSecret resolves a secret the plugin asked for, fresh on every ask,
// through the rungs <key>.env, <key>.keychain and <key>.value (D63). The
// answer names the key on failure and never carries a value it did not find.
func (h *Host) answerSecret(ctx context.Context, plugin string, grant secretGrant, req *pluginv1.SecretRequest) *pluginv1.SecretResponse {
	resp := &pluginv1.SecretResponse{Id: req.GetId()}

	value, err := h.resolveSecret(ctx, plugin, grant, req.GetKey())
	if err != nil {
		h.Logger.Warn("plugin secret not supplied", "plugin", plugin, "key", req.GetKey(), "error", err.Error())
		resp.Result = &pluginv1.SecretResponse_Error{Error: err.Error()}

		return resp
	}

	resp.Result = &pluginv1.SecretResponse_Value{Value: []byte(value)}

	return resp
}

func (h *Host) resolveSecret(ctx context.Context, plugin string, grant secretGrant, key string) (string, error) {
	if !strings.HasPrefix(key, pluginPrefix(plugin)+".") || !slices.Contains(grant.listed, key) {
		return "", errors.Wrapf(ErrSecretRefused, "%s", key)
	}

	if !slices.Contains(grant.approved, key) {
		return "", errors.WithHint(errors.Wrapf(ErrSecretRefused, "%s is not approved for %s", key, plugin),
			"Add it to approved_secrets in "+plugin+"'s record in the plugin trust file.")
	}

	view := h.view()
	if view == nil {
		return "", errors.Newf("%s is not set", key)
	}

	value, _, err := credentialposture.ResolveCredential(ctx, view, credentialposture.Descriptor{
		Owner:       "plugin:" + plugin,
		Label:       key,
		EnvKey:      key + ".env",
		KeychainKey: key + ".keychain",
		LiteralKey:  key + ".value",
	})
	if err != nil {
		return "", errors.Wrapf(err, "%s", key)
	}

	if value == "" {
		return "", errors.Newf("%s is not set", key)
	}

	return value, nil
}
