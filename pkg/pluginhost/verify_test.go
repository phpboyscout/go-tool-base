package pluginhost_test

import (
	"bytes"
	"encoding/hex"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/signing-openpgp/verify"

	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

type testKey struct {
	entity *openpgp.Entity
	pub    []byte
}

func (k testKey) fingerprint() string {
	return strings.ToUpper(hex.EncodeToString(k.entity.PrimaryKey.Fingerprint))
}

func (k testKey) sign(t *testing.T, data []byte) []byte {
	t.Helper()

	var b bytes.Buffer
	require.NoError(t, openpgp.ArmoredDetachSign(&b, k.entity, bytes.NewReader(data), nil))

	return b.Bytes()
}

var (
	keysOnce                        sync.Once
	pluginKey, partnerKey, strayKey testKey
	secondPluginKey                 testKey
)

func keys(t *testing.T) {
	t.Helper()

	keysOnce.Do(func() {
		pluginKey = newTestKey(t, "plugin")
		secondPluginKey = newTestKey(t, "plugin-2")
		partnerKey = newTestKey(t, "acme")
		strayKey = newTestKey(t, "stray")
	})
}

func newTestKey(t *testing.T, name string) testKey {
	t.Helper()

	e, err := openpgp.NewEntity(name, "", name+"@test.example",
		&packet.Config{Algorithm: packet.PubKeyAlgoEdDSA, Curve: packet.Curve25519})
	require.NoError(t, err)

	var b bytes.Buffer
	w, err := armor.Encode(&b, openpgp.PublicKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, e.Serialize(w))
	require.NoError(t, w.Close())

	return testKey{entity: e, pub: b.Bytes()}
}

func hostKeys(t *testing.T, partners ...props.PluginPartner) *pluginhost.Keys {
	t.Helper()

	k, err := pluginhost.LoadKeys(props.PluginHostConfig{Keys: [][]byte{pluginKey.pub}, Partners: partners})
	require.NoError(t, err)

	return k
}

func TestKeys_VerifiesAPluginSignedByThePluginKey(t *testing.T) {
	t.Parallel()
	keys(t)

	binary := []byte("plugin bytes")
	signer, err := hostKeys(t).Verify(binary, pluginKey.sign(t, binary))
	require.NoError(t, err)
	assert.Equal(t, pluginhost.Signer{Fingerprint: pluginKey.fingerprint()}, signer)
}

func TestKeys_VerifiesAnEndorsedPartner(t *testing.T) {
	t.Parallel()
	keys(t)

	acme := props.PluginPartner{
		Name: "acme", Key: partnerKey.pub,
		Endorsement: pluginKey.sign(t, []byte(partnerKey.fingerprint())),
	}
	k := hostKeys(t, acme)
	assert.Empty(t, k.Refused())

	binary := []byte("partner plugin")
	signer, err := k.Verify(binary, partnerKey.sign(t, binary))
	require.NoError(t, err)
	assert.Equal(t, pluginhost.Signer{Fingerprint: partnerKey.fingerprint(), Partner: "acme"}, signer)
}

func TestKeys_APartnerWithoutAValidEndorsementCountsForNothing(t *testing.T) {
	t.Parallel()
	keys(t)

	for name, partner := range map[string]props.PluginPartner{
		"no endorsement": {Name: "acme", Key: partnerKey.pub},
		"self-endorsed": {
			Name: "acme", Key: partnerKey.pub,
			Endorsement: partnerKey.sign(t, []byte(partnerKey.fingerprint())),
		},
		"another key's endorsement": {
			Name: "acme", Key: strayKey.pub,
			Endorsement: pluginKey.sign(t, []byte(partnerKey.fingerprint())),
		},
		"not a key": {Name: "acme", Key: []byte("junk"), Endorsement: []byte("junk")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			k := hostKeys(t, partner)
			require.Len(t, k.Refused(), 1)
			require.ErrorIs(t, k.Refused()[0], pluginhost.ErrPartnerNotEndorsed)
			assert.Contains(t, k.Refused()[0].Error(), "acme")

			binary := []byte("partner plugin")
			signer := partnerKey
			if partner.Key != nil && bytes.Equal(partner.Key, strayKey.pub) {
				signer = strayKey
			}

			_, err := k.Verify(binary, signer.sign(t, binary))
			assert.ErrorIs(t, err, pluginhost.ErrPluginSignature)
		})
	}
}

func TestKeys_RefusesABadSignature(t *testing.T) {
	t.Parallel()
	keys(t)

	binary := []byte("plugin bytes")

	for name, sig := range map[string][]byte{
		"missing":         nil,
		"unknown signer":  strayKey.sign(t, binary),
		"tampered binary": pluginKey.sign(t, []byte("other bytes")),
		"not a signature": []byte("-----BEGIN PGP SIGNATURE-----\njunk\n"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := hostKeys(t).Verify(binary, sig)
			assert.ErrorIs(t, err, pluginhost.ErrPluginSignature)
		})
	}
}

func TestKeys_RevokedKeyIsRefusedByName(t *testing.T) {
	t.Parallel()
	keys(t)

	k, err := pluginhost.LoadKeys(props.PluginHostConfig{Keys: [][]byte{pluginKey.pub, secondPluginKey.pub}})
	require.NoError(t, err)

	k, err = k.Revoke([]string{pluginKey.fingerprint()})
	require.NoError(t, err)

	binary := []byte("plugin bytes")
	_, err = k.Verify(binary, pluginKey.sign(t, binary))
	require.ErrorIs(t, err, pluginhost.ErrPluginSignature)
	require.ErrorIs(t, err, verify.ErrSignerRevoked)

	var revoked *verify.RevokedSignerError
	require.ErrorAs(t, err, &revoked)
	assert.Equal(t, pluginKey.fingerprint(), revoked.Fingerprint)

	_, err = k.Verify(binary, secondPluginKey.sign(t, binary))
	assert.NoError(t, err, "the key that was not revoked still verifies")
}

// A key revoked again, or beside another, keeps the revoke date it was
// revoked with (#296).
func TestKeys_RevokingAgainKeepsTheRevokeDates(t *testing.T) {
	t.Parallel()
	keys(t)

	k, err := pluginhost.LoadKeys(props.PluginHostConfig{Keys: [][]byte{pluginKey.pub, secondPluginKey.pub}})
	require.NoError(t, err)

	revokedOn := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	spelt := strings.ToLower(pluginKey.fingerprint())
	k, err = pluginhost.RevokeSince(k, []string{spelt}, map[string]time.Time{spelt: revokedOn})
	require.NoError(t, err)

	k, err = k.Revoke([]string{secondPluginKey.fingerprint()})
	require.NoError(t, err)

	k, err = pluginhost.RevokeSince(k, []string{pluginKey.fingerprint()}, map[string]time.Time{pluginKey.fingerprint(): revokedOn.AddDate(0, 1, 0)})
	require.NoError(t, err, "a later list naming a later date does not move the revoke date")

	binary := []byte("plugin bytes")
	_, err = k.Verify(binary, pluginKey.sign(t, binary))
	require.ErrorIs(t, err, verify.ErrSignerRevoked)
	assert.Contains(t, err.Error(), "revoked on 2026-03-04")
}

func TestLoadKeys_NoPluginKey(t *testing.T) {
	t.Parallel()

	_, err := pluginhost.LoadKeys(props.PluginHostConfig{})
	assert.ErrorIs(t, err, pluginhost.ErrNoPluginKey)
}

func TestLoadKeys_RefusesAPluginKeyThatDoesNotParse(t *testing.T) {
	t.Parallel()

	_, err := pluginhost.LoadKeys(props.PluginHostConfig{Keys: [][]byte{[]byte("junk")}})
	assert.Error(t, err)
}

func TestDigest(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
		pluginhost.Digest([]byte("hello")))
}
