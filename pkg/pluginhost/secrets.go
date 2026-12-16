package pluginhost

import (
	"context"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"

	"gitlab.com/phpboyscout/go-tool-base/pkg/credentialposture"
)

// ErrSecretRefused is a plugin asking for a secret it did not list, or one
// outside its own plugins.<name> subtree (spec 0223 D63).
var ErrSecretRefused = errors.NewSentinel("gtb.pluginhost.secret_refused", "the plugin may not have this secret")

// answerSecret resolves a secret the plugin asked for, fresh on every ask,
// through the rungs <key>.env, <key>.keychain and <key>.value (D63). The
// answer names the key on failure and never carries a value it did not find.
func (h *Host) answerSecret(ctx context.Context, plugin string, listed []string, req *pluginv1.SecretRequest) *pluginv1.SecretResponse {
	resp := &pluginv1.SecretResponse{Id: req.GetId()}

	value, err := h.resolveSecret(ctx, plugin, listed, req.GetKey())
	if err != nil {
		h.Logger.Warn("plugin secret not supplied", "plugin", plugin, "key", req.GetKey(), "error", err.Error())
		resp.Result = &pluginv1.SecretResponse_Error{Error: err.Error()}

		return resp
	}

	resp.Result = &pluginv1.SecretResponse_Value{Value: []byte(value)}

	return resp
}

func (h *Host) resolveSecret(ctx context.Context, plugin string, listed []string, key string) (string, error) {
	if !strings.HasPrefix(key, "plugins."+plugin+".") || !slices.Contains(listed, key) {
		return "", errors.Wrapf(ErrSecretRefused, "%s", key)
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
