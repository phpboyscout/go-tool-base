package pluginhost

import (
	"gitlab.com/phpboyscout/go/plugin"
)

// pluginEnv is the environment a plugin starts with: the few variables it
// inherits, and its home and temporary directory pointed at the run
// directory, so an SDK in the plugin finds no ambient credentials (spec 0223
// D64). Proxy and certificate settings travel in the launch message instead
// (D66). The token is never here: it goes on stdin (D11).
func pluginEnv(getenv func(string) string, dir, transport, address string) []string {
	var env []string

	for _, key := range inheritedEnv {
		if v := getenv(key); v != "" {
			env = append(env, key+"="+v)
		}
	}

	for _, key := range homeEnv {
		env = append(env, key+"="+dir)
	}

	env = append(env, plugin.EnvProtocols+"="+plugin.Protocols(), plugin.EnvTransport+"="+transport)

	if address != "" {
		env = append(env, plugin.EnvAddress+"="+address)
	}

	return env
}
