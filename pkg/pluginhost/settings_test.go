package pluginhost

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"
)

func TestLaunchRequest_CarriesTheHostsProxyAndCertificates(t *testing.T) {
	t.Parallel()

	env := map[string]string{
		"https_proxy":   "http://lower.internal:3128",
		"HTTP_PROXY":    "http://upper.internal:3128",
		"NO_PROXY":      "localhost",
		"SSL_CERT_FILE": "/etc/ssl/corp.pem",
		"SSL_CERT_DIR":  "/etc/ssl/certs",
	}

	h := &Host{Version: "1.2.3", Getenv: func(k string) string { return env[k] }}

	req := h.launchRequest()

	assert.Equal(t, "1.2.3", req.GetHostVersion())
	assert.Empty(t, req.GetHostSigners(), "a host built without release keys declares no signer")
	assert.Equal(t, "http://lower.internal:3128", req.GetHttpsProxy(), "the lower-case name counts, as Go's own lookup does")
	assert.Equal(t, "http://upper.internal:3128", req.GetHttpProxy())
	assert.Equal(t, "localhost", req.GetNoProxy())
	assert.Equal(t, "/etc/ssl/corp.pem", req.GetSslCertFile())
	assert.Equal(t, "/etc/ssl/certs", req.GetSslCertDir())
}

func TestLaunchRequest_PluginHostSettingsWinOverTheEnvironment(t *testing.T) {
	t.Parallel()

	store, err := config.NewStore(t.Context(), config.WithReaders(config.NamedSource{Name: "settings", Content: []byte(
		"plugin_host:\n  proxy: http://configured.internal:8080\n  ca_file: /etc/tool/ca.pem\n")}))
	require.NoError(t, err)

	env := map[string]string{"HTTPS_PROXY": "http://env.internal:3128", "SSL_CERT_FILE": "/etc/ssl/env.pem", "SSL_CERT_DIR": "/etc/ssl/certs"}

	h := &Host{
		Getenv: func(k string) string { return env[k] },
		Config: func() config.Reader { return store.View() },
	}

	req := h.launchRequest()

	assert.Equal(t, "http://configured.internal:8080", req.GetHttpsProxy(), "spec 0223 D66")
	assert.Equal(t, "http://configured.internal:8080", req.GetHttpProxy())
	assert.Equal(t, "/etc/tool/ca.pem", req.GetSslCertFile())
	assert.Equal(t, "/etc/ssl/certs", req.GetSslCertDir(), "a setting replaces only what it names")
}

// releaseKey is a new release key's armoured public half, and its fingerprint.
func releaseKey(t *testing.T) ([]byte, string) {
	t.Helper()

	entity, err := openpgp.NewEntity("release", "", "release@example.invalid",
		&packet.Config{Algorithm: packet.PubKeyAlgoEdDSA, Curve: packet.Curve25519})
	require.NoError(t, err)

	var pub bytes.Buffer

	w, err := armor.Encode(&pub, openpgp.PublicKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, entity.Serialize(w))
	require.NoError(t, w.Close())

	return pub.Bytes(), strings.ToUpper(hex.EncodeToString(entity.PrimaryKey.Fingerprint))
}

func TestLaunchRequest_DeclaresEveryReleaseKeyTheHostWasBuiltWith(t *testing.T) {
	t.Parallel()

	first, firstPrint := releaseKey(t)
	second, secondPrint := releaseKey(t)

	h := &Host{Getenv: func(string) string { return "" }}

	h.Tool.Signing.EmbeddedKeys = [][]byte{first}
	assert.Equal(t, []string{firstPrint}, h.launchRequest().GetHostSigners(), "spec 0223 D78")

	h.Tool.Signing.EmbeddedKeys = [][]byte{first, second}
	assert.ElementsMatch(t, []string{firstPrint, secondPrint}, h.launchRequest().GetHostSigners(), "spec 0223 D78")

	h.Tool.Signing.EmbeddedKeys = [][]byte{[]byte("not a key")}
	assert.Empty(t, h.launchRequest().GetHostSigners(), "keys that do not load declare no signer")
}

func TestHost_DefaultsToTheProcesssEnvironment(t *testing.T) {
	t.Setenv("GTB_PLUGINHOST_TEST", "set")

	h := &Host{}

	assert.Equal(t, "set", h.getenv("GTB_PLUGINHOST_TEST"))
	assert.Nil(t, h.view())
}

func TestPipeConn_NamesItsTransport(t *testing.T) {
	t.Parallel()

	c := pipeConn{}

	assert.Equal(t, "stdio", c.LocalAddr().Network())
	assert.Equal(t, "stdio", c.RemoteAddr().String())
	assert.NoError(t, c.SetDeadline(time.Time{}))
}
