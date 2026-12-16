package pluginkeys_test

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/signing-openpgp/verify"

	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/pluginkeys"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

var edConfig = &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA, Curve: packet.Curve25519}

func newEntity(t *testing.T, email string) *openpgp.Entity {
	t.Helper()

	e, err := openpgp.NewEntity("key", "", email, edConfig)
	require.NoError(t, err)

	return e
}

func armored(t *testing.T, e *openpgp.Entity) []byte {
	t.Helper()

	var b bytes.Buffer
	w, err := armor.Encode(&b, openpgp.PublicKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, e.Serialize(w))
	require.NoError(t, w.Close())

	return b.Bytes()
}

func fingerprint(e *openpgp.Entity) string {
	return strings.ToUpper(hex.EncodeToString(e.PrimaryKey.Fingerprint))
}

func endorse(t *testing.T, signer *openpgp.Entity, fp string) []byte {
	t.Helper()

	var b bytes.Buffer
	require.NoError(t, openpgp.ArmoredDetachSign(&b, signer, strings.NewReader(fp), nil))

	return b.Bytes()
}

func TestEmail_IsTheOneEmailTheKeysShare(t *testing.T) {
	t.Parallel()

	current := newEntity(t, "plugins@example.test")
	next := newEntity(t, "Plugins@Example.test")

	email, err := pluginkeys.Email([][]byte{armored(t, current), armored(t, next)})
	require.NoError(t, err)
	assert.Equal(t, "plugins@example.test", email, "a rotation embeds two keys at one address")
}

func TestEmail_RefusesKeysWithoutExactlyOneSharedEmail(t *testing.T) {
	t.Parallel()

	twoAddresses := newEntity(t, "plugins@example.test")
	require.NoError(t, twoAddresses.AddUserId("key", "", "other@example.test", edConfig))

	for name, keys := range map[string][][]byte{
		"no keys":          nil,
		"different emails": {armored(t, newEntity(t, "a@example.test")), armored(t, newEntity(t, "b@example.test"))},
		"two emails":       {armored(t, twoAddresses)},
		"no email":         {armored(t, newEntity(t, ""))},
		"not a key":        {[]byte("not armored")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := pluginkeys.Email(keys)
			assert.ErrorIs(t, err, pluginkeys.ErrKeyEmail)
		})
	}
}

func TestEndorsed(t *testing.T) {
	t.Parallel()

	plugin := newEntity(t, "plugins@example.test")
	partner := newEntity(t, "partner@example.test")
	other := newEntity(t, "other@example.test")

	trusted, err := verify.LoadTrustSet(armored(t, plugin))
	require.NoError(t, err)

	t.Run("endorsed by the plugin key", func(t *testing.T) {
		t.Parallel()

		fp, err := pluginkeys.Endorsed(trusted, props.PluginPartner{
			Name: "acme", Key: armored(t, partner), Endorsement: endorse(t, plugin, fingerprint(partner)),
		})
		require.NoError(t, err)
		assert.Equal(t, fingerprint(partner), fp)
	})

	for name, p := range map[string]props.PluginPartner{
		"no endorsement":     {Name: "acme", Key: armored(t, partner)},
		"self-endorsed":      {Name: "acme", Key: armored(t, partner), Endorsement: endorse(t, partner, fingerprint(partner))},
		"another key's":      {Name: "acme", Key: armored(t, partner), Endorsement: endorse(t, plugin, fingerprint(other))},
		"unreadable key":     {Name: "acme", Key: []byte("not armored"), Endorsement: endorse(t, plugin, fingerprint(partner))},
		"two keys in a file": {Name: "acme", Key: append(armored(t, partner), armored(t, other)...)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := pluginkeys.Endorsed(trusted, p)
			assert.ErrorIs(t, err, pluginkeys.ErrPartnerNotEndorsed)
		})
	}
}

func TestPublic_AcceptsOneArmoredPublicKey(t *testing.T) {
	t.Parallel()

	fp, err := pluginkeys.Public(armored(t, newEntity(t, "plugins@example.test")))
	require.NoError(t, err)
	assert.Len(t, fp, 40)
}

func TestPublic_RefusesAnythingElse(t *testing.T) {
	t.Parallel()

	e := newEntity(t, "plugins@example.test")

	var private bytes.Buffer
	w, err := armor.Encode(&private, openpgp.PrivateKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, e.SerializePrivate(w, nil))
	require.NoError(t, w.Close())

	for name, key := range map[string][]byte{
		"a private key": private.Bytes(),
		"two keys":      append(armored(t, e), armored(t, newEntity(t, "plugins@example.test"))...),
		"not a key":     []byte("not armored"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := pluginkeys.Public(key)
			assert.ErrorIs(t, err, pluginkeys.ErrNotPublicKey)
		})
	}
}

func TestPublic_RefusesAPrivateKeyAfterThePublicOne(t *testing.T) {
	t.Parallel()

	e := newEntity(t, "plugins@example.test")

	var private bytes.Buffer
	w, err := armor.Encode(&private, openpgp.PrivateKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, e.SerializePrivate(w, nil))
	require.NoError(t, w.Close())

	_, err = pluginkeys.Public(append(armored(t, e), private.Bytes()...))
	assert.ErrorIs(t, err, pluginkeys.ErrNotPublicKey)
}
