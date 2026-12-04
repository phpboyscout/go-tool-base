package doctor

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	minisign "gitlab.com/phpboyscout/go/signing-minisign"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// TestCheckKeyRotation pins spec 0101 D18: doctor warns while a tool with
// rotation authority keys has update.rotation.enabled set false.
func TestCheckKeyRotation(t *testing.T) {
	t.Parallel()

	testutil.EachConfigDir(t, testCheckKeyRotation)
}

func testCheckKeyRotation(t *testing.T, style p.ConfigDir) {
	t.Parallel()

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	authority, err := minisign.NewPublicKey(pub)
	require.NoError(t, err)

	releaseKey := armoredReleaseKey(t)

	withAuthority := func(yaml string) *p.Props {
		return &p.Props{
			Config: testutil.StoreFromYAML(t, yaml),
			Tool: p.Tool{Name: "t", Config: p.ConfigSpec{Dir: style}, Signing: p.SigningConfig{
				EmbeddedKeys:          [][]byte{releaseKey},
				RotationAuthorityKeys: []string{authority.Encode()},
			}},
		}
	}

	t.Run("a tool without authority keys is skipped", func(t *testing.T) {
		t.Parallel()

		res := checkKeyRotation(context.Background(), &p.Props{Tool: p.Tool{Name: "t"}})
		assert.Equal(t, CheckSkip, res.Status)
	})

	t.Run("update disabled is skipped", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("{}\n")
		props.Tool.Features = p.SetFeatures(p.Disable(p.UpdateCmd))
		assert.Equal(t, CheckSkip, checkKeyRotation(context.Background(), props).Status)
	})

	t.Run("on by default passes", func(t *testing.T) {
		t.Parallel()

		res := checkKeyRotation(context.Background(), withAuthority("{}\n"))
		assert.Equal(t, CheckPass, res.Status, res.Message)
	})

	t.Run("a malformed authority key fails", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("{}\n")
		props.Tool.Signing.RotationAuthorityKeys = []string{"RWkey"}
		assert.Equal(t, CheckFail, checkKeyRotation(context.Background(), props).Status)
	})

	// Update never parses the authority keys in these two cases, so it does
	// not refuse, and doctor must not say it does (go-tool-base#270).
	t.Run("a malformed authority key with no release key only warns", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("{}\n")
		props.Tool.Signing.EmbeddedKeys = nil
		props.Tool.Signing.RotationAuthorityKeys = []string{"RWkey"}
		res := checkKeyRotation(context.Background(), props)
		require.Equal(t, CheckWarn, res.Status, res.Message)
		assert.Contains(t, res.Message, "nothing to rotate")
	})

	// The tool's own Signing.ExternalKeyEmail is a release key to update, as
	// the config key is, so update parses the authority keys and refuses.
	t.Run("a malformed authority key with only the tool's external key email fails", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("{}\n")
		props.Tool.Signing.EmbeddedKeys = nil
		props.Tool.Signing.ExternalKeyEmail = "release@example.org"
		props.Tool.Signing.RotationAuthorityKeys = []string{"RWkey"}
		res := checkKeyRotation(context.Background(), props)
		assert.Equal(t, CheckFail, res.Status, res.Message)
	})

	t.Run("the tool's external key email counts as a release key", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("{}\n")
		props.Tool.Signing.EmbeddedKeys = nil
		props.Tool.Signing.ExternalKeyEmail = "release@example.org"
		res := checkKeyRotation(context.Background(), props)
		assert.NotContains(t, res.Message, "nothing to rotate")
	})

	t.Run("a malformed authority key with rotation off only warns", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("update:\n  rotation:\n    enabled: false\n")
		props.Tool.Signing.RotationAuthorityKeys = []string{"RWkey"}
		res := checkKeyRotation(context.Background(), props)
		require.Equal(t, CheckWarn, res.Status, res.Message)
		assert.Contains(t, res.Message, setup.ConfigKeyUpdateRotationEnabled)
	})

	t.Run("authority keys with no release key warn", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("{}\n")
		props.Tool.Signing.EmbeddedKeys = nil
		res := checkKeyRotation(context.Background(), props)
		require.Equal(t, CheckWarn, res.Status, res.Message)
		assert.Contains(t, res.Message, "nothing to rotate")
	})

	// Under key_source external, update applies the record to the keys it
	// fetches from WKD; doctor stays offline and checks the embedded ones.
	t.Run("an external key source says which keys the record was checked against", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("update:\n  key_source: external\n")
		props.FS = afero.NewMemMapFs()
		res := checkKeyRotation(context.Background(), props)
		require.Equal(t, CheckPass, res.Status, res.Message)
		assert.Contains(t, res.Message, "checked against the embedded keys")
	})

	// Applying the record is the step that depends on the key set, so only its
	// failure carries the note; a record that cannot be read fails either way.
	t.Run("an external key source names the key set when applying the record fails", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("update:\n  key_source: external\n")
		props.FS = afero.NewMemMapFs()
		writeRotationRecord(t, props, fmt.Sprintf(`{"epoch":1,"revoked":[%q]}`, fingerprint(t, releaseKey)))

		res := checkKeyRotation(context.Background(), props)
		require.Equal(t, CheckFail, res.Status, res.Message)
		assert.Contains(t, res.Message, "checked against the embedded keys")
	})

	t.Run("an external key source does not name the key set when the record cannot be read", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("update:\n  key_source: external\n")
		props.FS = afero.NewMemMapFs()
		writeRotationRecord(t, props, "{")

		res := checkKeyRotation(context.Background(), props)
		require.Equal(t, CheckFail, res.Status, res.Message)
		assert.NotContains(t, res.Message, "checked against")
	})

	t.Run("the default key source does not mention it", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("{}\n")
		props.FS = afero.NewMemMapFs()
		assert.NotContains(t, checkKeyRotation(context.Background(), props).Message, "checked against")
	})

	t.Run("turned off warns and names the key", func(t *testing.T) {
		t.Parallel()

		res := checkKeyRotation(context.Background(), withAuthority("update:\n  rotation:\n    enabled: false\n"))
		require.Equal(t, CheckWarn, res.Status, res.Message)
		assert.Contains(t, res.Message, setup.ConfigKeyUpdateRotationEnabled)
	})

	// doctor loads the record update loads, so a corrupt one fails here
	// rather than passing while update refuses (go-tool-base#205).
	t.Run("a corrupt rotation record fails, as update would", func(t *testing.T) {
		t.Parallel()

		for name, record := range map[string]string{
			"not JSON":                  "{",
			"a key that does not parse": `{"epoch":1,"added":["not a key"]}`,
		} {
			props := withAuthority("{}\n")
			props.FS = afero.NewMemMapFs()
			dir := setup.ConfigDir(props.Tool)
			require.NotEmpty(t, dir)
			require.NoError(t, afero.WriteFile(props.FS, filepath.Join(dir, "rotation.json"), []byte(record), 0o600))

			res := checkKeyRotation(context.Background(), props)
			require.Equal(t, CheckFail, res.Status, name)
			assert.Contains(t, res.Message, "update refuses to run", name)
			assert.Contains(t, res.Message, "rotation.json", name)
			assert.Contains(t, res.Details, "ask the tool's maintainers first", name)
		}
	})

	t.Run("a config directory in a git checkout warns that a revoke is forgotten", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("{}\n")
		props.FS = afero.NewMemMapFs()
		dir := setup.ConfigDir(props.Tool)
		require.NoError(t, props.FS.MkdirAll(filepath.Join(filepath.Dir(dir), ".git"), 0o700))

		res := checkKeyRotation(context.Background(), props)
		require.Equal(t, CheckWarn, res.Status, res.Message)
		assert.Contains(t, res.Message, "trusted again")
		assert.Contains(t, res.Message, dir+" is inside a git checkout")
		assert.Contains(t, res.Details, "outside any git checkout")
	})

	t.Run("no rotation record yet passes", func(t *testing.T) {
		t.Parallel()

		props := withAuthority("{}\n")
		props.FS = afero.NewMemMapFs()
		res := checkKeyRotation(context.Background(), props)
		assert.Equal(t, CheckPass, res.Status, res.Message)
	})

	t.Run("it is in the default check set", func(t *testing.T) {
		t.Parallel()

		want := reflect.ValueOf(checkKeyRotation).Pointer()
		found := false

		for _, check := range DefaultChecks(&p.Props{}) {
			if reflect.ValueOf(check).Pointer() == want {
				found = true
			}
		}

		assert.True(t, found, "checkKeyRotation must be a default check")
	})
}

func writeRotationRecord(t *testing.T, props *p.Props, record string) {
	t.Helper()

	dir := setup.ConfigDir(props.Tool)
	require.NotEmpty(t, dir)
	require.NoError(t, afero.WriteFile(props.FS, filepath.Join(dir, "rotation.json"), []byte(record), 0o600))
}

func fingerprint(t *testing.T, armored []byte) string {
	t.Helper()

	ring, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(armored))
	require.NoError(t, err)

	return fmt.Sprintf("%X", ring[0].PrimaryKey.Fingerprint)
}

func armoredReleaseKey(t *testing.T) []byte {
	t.Helper()

	ent, err := openpgp.NewEntity("Release Key", "", "release@example.test", &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	require.NoError(t, err)

	var buf bytes.Buffer

	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, ent.Serialize(w))
	require.NoError(t, w.Close())

	return buf.Bytes()
}
