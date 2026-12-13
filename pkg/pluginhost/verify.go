package pluginhost

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"time"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

var (
	// ErrNoPluginKey is a host built with verification on and no plugin key,
	// which runs no plugin (spec 0223 D34).
	ErrNoPluginKey = errors.NewSentinel("gtb.pluginhost.no_plugin_key",
		"this tool has no plugin key, so it runs no plugins")
	// ErrPluginSignature is a plugin whose signature does not verify against
	// the plugin key or an endorsed partner's key.
	ErrPluginSignature = errors.NewSentinel("gtb.pluginhost.plugin_signature",
		"the plugin's signature does not verify")
	// ErrPartnerNotEndorsed is an embedded partner key the plugin key has not
	// endorsed. It counts for nothing (spec 0223 D67).
	ErrPartnerNotEndorsed = errors.NewSentinel("gtb.pluginhost.partner_not_endorsed",
		"the partner key is not endorsed by the plugin key")
)

// Signer is who signed a plugin that verified.
type Signer struct {
	Fingerprint string
	// Partner names the partner whose key signed, or is empty for the tool's
	// own plugin key.
	Partner string
}

// Keys is the set of keys a plugin may be signed by: the tool's plugin keys
// and every embedded partner key a plugin key endorses (spec 0223 D56, D67).
type Keys struct {
	set          *verify.TrustSet
	partners     map[string]string
	refused      []error
	revoked      map[string]bool
	revokedSince map[string]time.Time
}

// LoadKeys builds the host's plugin keys from what the tool was built with.
// A partner whose endorsement does not verify is left out and reported by
// Refused.
func LoadKeys(cfg props.PluginHostConfig) (*Keys, error) {
	if len(cfg.Keys) == 0 {
		return nil, errors.WithHint(ErrNoPluginKey,
			"The tool's author adds one with gtb enable plugins.")
	}

	pluginKeys, err := verify.LoadTrustSet(cfg.Keys...)
	if err != nil {
		return nil, errors.Wrap(err, "loading the embedded plugin key")
	}

	k := &Keys{partners: map[string]string{}}
	armored := slices.Clone(cfg.Keys)

	for _, p := range cfg.Partners {
		fingerprint, err := endorsedFingerprint(pluginKeys, p)
		if err != nil {
			k.refused = append(k.refused, err)

			continue
		}

		k.partners[fingerprint] = p.Name
		armored = append(armored, p.Key)
	}

	if k.set, err = verify.LoadTrustSet(armored...); err != nil {
		return nil, errors.Wrap(err, "loading the embedded plugin keys")
	}

	return k, nil
}

// endorsedFingerprint is the partner key's fingerprint, if a plugin key signed
// it.
func endorsedFingerprint(pluginKeys *verify.TrustSet, p props.PluginPartner) (string, error) {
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

// Refused reports each embedded partner key left out for want of a valid
// endorsement.
func (k *Keys) Refused() []error {
	return k.refused
}

// Revoke returns k without the revoked keys. A revoked key that signs a plugin
// is still named when the plugin is refused.
func (k *Keys) Revoke(fingerprints []string) (*Keys, error) {
	return k.revoke(fingerprints, nil)
}

func (k *Keys) revoke(fingerprints []string, since map[string]time.Time) (*Keys, error) {
	if len(fingerprints) == 0 {
		return k, nil
	}

	revoked := maps.Clone(k.revoked)
	if revoked == nil {
		revoked = map[string]bool{}
	}

	for _, fp := range fingerprints {
		revoked[fingerprintKey(fp)] = true
	}

	return &Keys{set: k.set, partners: k.partners, refused: k.refused, revoked: revoked, revokedSince: since}, nil
}

// fingerprintKey compares fingerprints however a list wrote them.
func fingerprintKey(fp string) string {
	return strings.ToUpper(strings.ReplaceAll(fp, " ", ""))
}

// Verify checks sig, an armored detached signature, over binary, the bytes
// that will run (spec 0223 D33, D48).
func (k *Keys) Verify(binary, sig []byte) (Signer, error) {
	fingerprint, err := k.set.VerifyManifestSignatureSigner(binary, sig)
	if err == nil && k.revoked[fingerprintKey(fingerprint)] {
		err = &verify.RevokedSignerError{Fingerprint: fingerprint}
	}

	if err != nil {
		return Signer{}, k.signatureError(err)
	}

	return Signer{Fingerprint: fingerprint, Partner: k.partners[fingerprint]}, nil
}

func (k *Keys) signatureError(err error) error {
	err = errors.Errorf("%w: %w", ErrPluginSignature, err)

	revoked, ok := errors.AsType[*verify.RevokedSignerError](err)
	if !ok {
		return err
	}

	if since, dated := k.revokedSince[revoked.Fingerprint]; dated {
		return errors.Wrapf(err, "its signing key %s was revoked on %s", revoked.Fingerprint, since.Format(time.DateOnly))
	}

	return errors.Wrapf(err, "its signing key %s was revoked", revoked.Fingerprint)
}

// Digest is the pin a trust record holds for binary.
func Digest(binary []byte) string {
	sum := sha256.Sum256(binary)

	return "sha256:" + hex.EncodeToString(sum[:])
}
