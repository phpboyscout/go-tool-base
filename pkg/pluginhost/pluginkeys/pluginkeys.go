// Package pluginkeys checks the keys a plugin host is built with: a partner's
// endorsement by the plugin key, and the WKD address the plugin keys share
// (go-tool-base spec 0223 D56, D57, D67). The host and gtb enable plugins both
// use it, so gtb checks a host's keys without linking the host.
package pluginkeys

import (
	"bytes"
	"encoding/hex"
	"maps"
	"slices"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

var (
	// ErrPartnerNotEndorsed is a partner key no plugin key has endorsed. It
	// counts for nothing (spec 0223 D67).
	ErrPartnerNotEndorsed = errors.NewSentinel("gtb.pluginkeys.partner_not_endorsed",
		"the partner key is not endorsed by the plugin key")
	// ErrKeyEmail is plugin keys that do not share exactly one email, so they
	// have no one WKD address to be checked at.
	ErrKeyEmail = errors.NewSentinel("gtb.pluginkeys.key_email",
		"the plugin keys do not share exactly one email")
	// ErrNotPublicKey is a key file that is not one armored public key. A
	// private key in it would ship in every copy of the tool.
	ErrNotPublicKey = errors.NewSentinel("gtb.pluginkeys.not_public_key",
		"the file is not one armored OpenPGP public key")
)

// Public is the fingerprint of the one public key the file holds. The armour
// reader stops at the first block, so a second block, which may be a private
// key, is refused before it is read.
func Public(armored []byte) (string, error) {
	if blocks := bytes.Count(armored, []byte("-----BEGIN PGP")); blocks > 1 {
		return "", errors.Wrapf(ErrNotPublicKey, "it holds %d armoured blocks", blocks)
	}

	entities, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(armored))
	if err != nil {
		return "", errors.Wrapf(ErrNotPublicKey, "%v", err)
	}

	if len(entities) != 1 {
		return "", errors.Wrapf(ErrNotPublicKey, "it holds %d keys", len(entities))
	}

	if entities[0].PrivateKey != nil {
		return "", errors.WithHint(errors.Wrap(ErrNotPublicKey, "it holds a private key"),
			"Export the public half: sigillum keys mint writes it.")
	}

	return strings.ToUpper(hex.EncodeToString(entities[0].PrimaryKey.Fingerprint)), nil
}

// Endorsed is the partner key's fingerprint, if a key in pluginKeys signed it.
// The endorsement is a detached signature over the partner key's primary
// fingerprint, so one endorsement cannot be moved to another key.
func Endorsed(pluginKeys *verify.TrustSet, p props.PluginPartner) (string, error) {
	partner, err := verify.LoadTrustSet(p.Key)
	if err != nil {
		return "", errors.Wrapf(ErrPartnerNotEndorsed, "partner %s: its key cannot be read: %v", p.Name, err)
	}

	fingerprints := partner.Fingerprints()
	if len(fingerprints) != 1 {
		return "", errors.Wrapf(ErrPartnerNotEndorsed, "partner %s: its file must hold one key, not %d", p.Name, len(fingerprints))
	}

	if _, err := pluginKeys.VerifyManifestSignatureSigner([]byte(fingerprints[0]), p.Endorsement); err != nil {
		return "", errors.Wrapf(ErrPartnerNotEndorsed, "partner %s", p.Name)
	}

	return fingerprints[0], nil
}

// Email is the one email in the user IDs of every plugin key: the plugin key's
// WKD address, where sigillum keys wkd files it. During a rotation two keys
// are embedded, and they must share it.
func Email(keys [][]byte) (string, error) {
	var shared map[string]bool

	for _, armored := range keys {
		entities, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(armored))
		if err != nil {
			return "", errors.Wrapf(ErrKeyEmail, "a plugin key cannot be read: %v", err)
		}

		for _, e := range entities {
			emails := map[string]bool{}

			for _, id := range e.Identities {
				if id.UserId != nil && id.UserId.Email != "" {
					emails[strings.ToLower(id.UserId.Email)] = true
				}
			}

			if shared == nil {
				shared = emails
			} else {
				maps.DeleteFunc(shared, func(email string, _ bool) bool { return !emails[email] })
			}
		}
	}

	found := slices.Sorted(maps.Keys(shared))
	if len(found) != 1 {
		return "", errors.Wrapf(ErrKeyEmail, "found %d shared: %s", len(found), strings.Join(found, ", "))
	}

	return found[0], nil
}
