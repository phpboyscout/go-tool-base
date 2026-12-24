package pluginhost

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
	trust "gitlab.com/phpboyscout/go/signing-trust"
)

// RevocationList is a signed plugin revocation list as one carrier delivered
// it: embedded in the host, beside a plugin, or from the keys site (spec 0223
// D65).
type RevocationList struct {
	// From names the carrier, for the log.
	From      string
	Manifest  []byte
	Signature []byte
}

// RevocationFiles are the paths of the list carried beside the plugin at
// target, next to its .sig.
func RevocationFiles(target string) (manifest, signature string) {
	return target + "." + trust.RotationManifestFile, target + "." + trust.RotationSignatureFile
}

// Revocations applies the plugin revocation list. It is a gtb.rotate-keys/v1
// manifest signed by the tool's rotation authority and issued with epochs of
// its own, kept apart from the release record.
type Revocations struct {
	// AuthorityKeys are the minisign keys that may sign a list. With none, no
	// carried list applies and only the stored one does.
	AuthorityKeys []string
	Store         trust.RotationStore
	Logger        *slog.Logger
	Now           func() time.Time
}

// Apply returns keys less every key the newest valid list revokes. Each
// carried list newer than the stored one is applied, and the result stored.
// A carried list that is older, expired, badly signed or adds a key is logged
// and ignored, never fatal: the launch goes ahead on the stored record. A list
// may only revoke, because only a host release adds a signer (D67).
func (r Revocations) Apply(ctx context.Context, keys *Keys, carried ...RevocationList) (*Keys, error) {
	stored, err := r.Store.Load(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "reading the stored plugin revocation list")
	}

	if next, changed := r.applyCarried(keys, stored, carried); changed {
		if err := r.Store.Save(ctx, next); err != nil {
			r.Logger.Warn("the plugin revocation list was applied for this run but not stored",
				slog.Uint64("epoch", next.Epoch), slog.String("error", err.Error()))
		}

		stored = next
	}

	return keys.revoke(stored.Revoked, stored.RevokedSince)
}

// Refresh applies carried lists to the stored record and stores it, without
// reading any plugin key, as the update check does (spec 0223 D76). It returns
// the epoch it stored, or zero when nothing newer was stored. Losing the save
// to another process of the tool is not a failure: that process stored a list
// at least as new.
func (r Revocations) Refresh(ctx context.Context, carried ...RevocationList) (uint64, error) {
	stored, err := r.Store.Load(ctx)
	if err != nil {
		return 0, errors.Wrap(err, "reading the stored plugin revocation list")
	}

	next, changed := r.applyCarried(&Keys{}, stored, carried)
	if !changed {
		return 0, nil
	}

	if err := r.Store.Save(ctx, next); err != nil {
		if errors.Is(err, trust.ErrRotationReplayed) {
			r.Logger.Debug("another run stored a newer plugin revocation list first", slog.Uint64("epoch", next.Epoch))

			return 0, nil
		}

		return 0, errors.Wrap(err, "storing the plugin revocation list")
	}

	return next.Epoch, nil
}

func (r Revocations) applyCarried(keys *Keys, stored trust.RotationRecord, carried []RevocationList) (trust.RotationRecord, bool) {
	if len(carried) == 0 {
		return stored, false
	}

	if len(r.AuthorityKeys) == 0 {
		r.Logger.Debug("this tool has no rotation authority, so carried plugin revocation lists are not read")

		return stored, false
	}

	authority, err := trust.NewRotationAuthority(r.AuthorityKeys...)
	if err != nil {
		r.Logger.Warn("the rotation authority keys cannot be read, so carried plugin revocation lists are ignored",
			slog.String("error", err.Error()))

		return stored, false
	}

	start := stored.Epoch

	for _, list := range carried {
		next, err := r.applyOne(authority, keys, stored, list)
		if err != nil {
			r.Logger.Warn("ignoring a plugin revocation list", slog.String("from", list.From), slog.String("reason", err.Error()))

			continue
		}

		stored = next
	}

	return stored, stored.Epoch != start
}

func (r Revocations) applyOne(authority *trust.RotationAuthority, keys *Keys, stored trust.RotationRecord, list RevocationList) (trust.RotationRecord, error) {
	m, err := authority.VerifyRotationManifest(list.Manifest, list.Signature)
	if err != nil {
		return stored, err
	}

	if len(m.Add) > 0 {
		return stored, errors.Newf("it adds %d key(s), and a plugin revocation list may only revoke", len(m.Add))
	}

	agreed, err := withPlaceholderKey(keys.set)
	if err != nil {
		return stored, err
	}

	return trust.Apply(m, stored, agreed, r.Now())
}

// placeholderKey is a key nobody holds. trust.Apply refuses a list that would
// leave no signing key, which guards self-update; for plugins, revoking the
// only plugin key is how a compromise is answered, so the set Apply checks
// always keeps this one. It never verifies a plugin. Goes when
// go/signing-trust#5 lets a revoke-only consumer empty its set.
var placeholderKey = sync.OnceValues(func() (*verify.TrustSet, error) {
	entity, err := openpgp.NewEntity("plugin revocation placeholder", "", "",
		&packet.Config{Algorithm: packet.PubKeyAlgoEdDSA, Curve: packet.Curve25519})
	if err != nil {
		return nil, err
	}

	var armored bytes.Buffer

	w, err := armor.Encode(&armored, openpgp.PublicKeyType, nil)
	if err != nil {
		return nil, err
	}

	if err := entity.Serialize(w); err != nil {
		return nil, err
	}

	if err := w.Close(); err != nil {
		return nil, err
	}

	return verify.LoadTrustSet(armored.Bytes())
})

func withPlaceholderKey(set *verify.TrustSet) (*verify.TrustSet, error) {
	placeholder, err := placeholderKey()
	if err != nil {
		return nil, errors.Wrap(err, "preparing to apply a plugin revocation list")
	}

	if set == nil {
		return placeholder, nil
	}

	return set.Rotate([]*verify.TrustSet{placeholder}, nil)
}
