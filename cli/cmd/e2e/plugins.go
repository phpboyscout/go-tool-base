package main

import (
	"os"

	_ "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// The variables a plugin scenario hands the binary its plugin trust in: the
// armored public plugin key and the minisign rotation authority that signs
// plugin revocation lists. The steps hold the private halves, so no private
// key is committed.
const (
	pluginKeyEnv       = "GTB_E2E_PLUGIN_KEY"
	pluginAuthorityEnv = "GTB_E2E_PLUGIN_AUTHORITY"
)

// applyPluginTrust gives the binary the plugin key a scenario signs with, or,
// outside a plugin scenario, a key nobody holds: a host linked without any
// plugin key is a build mistake that doctor reports (spec 0223 D60, D68).
func applyPluginTrust(p *props.Props) {
	key := []byte(os.Getenv(pluginKeyEnv))
	if len(key) == 0 {
		key = armoredPublicKey(mustStubEntity())
	}

	p.Tool.Plugins.Keys = [][]byte{key}
	p.Tool.Plugins.Unverified = pluginsUnverified

	if authority := os.Getenv(pluginAuthorityEnv); authority != "" {
		p.Tool.Signing.RotationAuthorityKeys = append(p.Tool.Signing.RotationAuthorityKeys, authority)
	}
}
