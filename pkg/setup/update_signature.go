package setup

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitlab.com/phpboyscout/go/config"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
	trust "gitlab.com/phpboyscout/go/signing-trust"

	"gitlab.com/phpboyscout/go/forge"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// signatureDefaultAssetName is the filename GoReleaser produces for the
// detached signature over the checksums manifest. Override per-tool via
// the `update.signature_asset_name` config key.
const signatureDefaultAssetName = "checksums.txt.sig"

// withKeyResolver overrides the default key resolver used for signature
// verification. When set, the config-driven default (built from the tool's
// embedded keys and the update.key_source family) is bypassed entirely.
func withKeyResolver(r verify.KeyResolver) UpdaterOption {
	return func(s *SelfUpdater) { s.keyResolver = r }
}

// withEmbeddedKeys supplies release public keys (in ASCII-armored form) in
// place of props.Tool.Signing.EmbeddedKeys. NewUpdater builds the default
// resolver from these keys and the resolved update.key_source /
// external_key_email / require_external_crosscheck config. Ignored when
// withKeyResolver is also supplied.
func withEmbeddedKeys(armoredKeys ...[]byte) UpdaterOption {
	return func(s *SelfUpdater) { s.embeddedKeys = armoredKeys }
}

// anchorOnlyFingerprints parses the anchor-only keys into the fingerprints
// verify.KeyResolverConfig refuses as signers. None configured is nil.
func anchorOnlyFingerprints(armoredKeys [][]byte) ([]string, error) {
	if len(armoredKeys) == 0 {
		return nil, nil
	}

	ts, err := verify.LoadTrustSet(armoredKeys...)
	if err != nil {
		return nil, errors.Wrap(err, "loading anchor-only keys")
	}

	return ts.Fingerprints(), nil
}

// SignatureAssetName returns the configured signature filename, or the
// GoReleaser default "checksums.txt.sig" when unset.
func (s *SelfUpdater) SignatureAssetName() string {
	if s.signatureAssetName != "" {
		return s.signatureAssetName
	}

	return signatureDefaultAssetName
}

const (
	keySourceDefault        = props.KeySourceDefault
	externalKeyEmailDefault = ""
)

// resolveBool returns key from cfg when it is set, then the tool's baseline.
// Blank counts as unset, as the shipped default is blank. Every signing
// requirement is off by default, so neither set is false.
func resolveBool(cfg config.Reader, key string, toolDefault *bool) bool {
	if cfg != nil && cfg.IsSet(key) && strings.TrimSpace(cfg.GetString(key)) != "" {
		return cfg.GetBool(key)
	}

	return toolDefault != nil && *toolDefault
}

// resolveString returns key from cfg when it is set, then the tool's baseline,
// then the framework default. Blank counts as unset.
func resolveString(cfg config.Reader, key, toolDefault, frameworkDefault string) string {
	if cfg != nil && cfg.IsSet(key) {
		if v := strings.TrimSpace(cfg.GetString(key)); v != "" {
			return v
		}
	}

	if v := strings.TrimSpace(toolDefault); v != "" {
		return v
	}

	return frameworkDefault
}

// RequireSignature reports whether update refuses a release whose signature is
// missing or does not verify: the config key, else the tool's baseline.
func RequireSignature(cfg config.Reader, signing props.SigningConfig) bool {
	return resolveBool(cfg, ConfigKeyUpdateRequireSignature, signing.RequireSignature)
}

// KeySource is the update.key_source update verifies with: the config key, else
// the tool's Signing.KeySource, else props.KeySourceDefault.
func KeySource(cfg config.Reader, signing props.SigningConfig) string {
	return resolveString(cfg, ConfigKeyUpdateKeySource, signing.KeySource, keySourceDefault)
}

// ExternalKeyEmail is the WKD address update fetches the release key from:
// the config key, else the tool's Signing.ExternalKeyEmail, with a blank value
// counting as unset. Empty means no external release key.
func ExternalKeyEmail(cfg config.Reader, signing props.SigningConfig) string {
	return resolveString(cfg, ConfigKeyUpdateExternalKeyEmail, signing.ExternalKeyEmail, externalKeyEmailDefault)
}

// verifyManifestSignature resolves the trust set, fetches the detached
// signature, and verifies it against the raw manifest bytes. It runs
// before the manifest is parsed (spec decision 17).
//
// Failure handling distinguishes three cases:
//   - A fingerprint mismatch between trust anchors (verify.ErrKeyResolverMismatch)
//     is an active-tampering signal and is ALWAYS fatal.
//   - A present-but-invalid signature is ALWAYS fatal — a forged or
//     corrupted signature must never be accepted.
//   - An absent signature, an unreachable resolver, or no configured
//     resolver is gated by requireSignature: fail-closed aborts,
//     fail-open logs a warning and proceeds.
func (s *SelfUpdater) verifyManifestSignature(ctx context.Context, rel forge.Release, manifest []byte) error {
	if s.keyResolver == nil {
		if s.requireSignature {
			return errors.WithHint(
				errors.New("update.require_signature is enabled but no signing key is configured"),
				"Supply the release public key via props.Tool.Signing.EmbeddedKeys, set "+
					"update.external_key_email for a WKD-sourced key, or disable update.require_signature.",
			)
		}

		return nil
	}

	s.warnRotationNotKept()

	if err := s.applyRotation(ctx, rel); err != nil {
		return err
	}

	trustSet, err := s.keyResolver.Resolve(ctx)
	if err != nil {
		return s.handleResolveError(err)
	}

	return s.verifyAgainstTrustSet(ctx, rel, manifest, trustSet)
}

// handleResolveError applies the trust-set resolution failure policy: a
// fingerprint mismatch, an unreadable rotation record or a stored record that
// will not apply is always fatal; any other resolver error is gated by
// requireSignature. Proceeding past the record would drop the revokes it
// holds (spec 0101 D11).
func (s *SelfUpdater) handleResolveError(err error) error {
	if errors.Is(err, verify.ErrKeyResolverMismatch) || errors.Is(err, ErrRotationStoreCorrupt) ||
		errors.Is(err, trust.ErrRotationRefused) {
		return err
	}

	if s.requireSignature {
		return errors.Wrap(err, "resolving signing trust set (require_signature is enabled)")
	}

	s.logger.Warn("could not resolve signing trust set; proceeding without signature verification",
		"resolver", s.keyResolver.Name(), "error", err)

	return nil
}

// verifyAgainstTrustSet fetches the detached signature and verifies it
// against the resolved trust set. A present-but-invalid signature and a refused
// redirect are always fatal; an absent signature is gated by requireSignature.
func (s *SelfUpdater) verifyAgainstTrustSet(ctx context.Context, rel forge.Release, manifest []byte, trustSet *verify.TrustSet) error {
	sig, err := s.fetchSignature(ctx, rel)
	if redirectRefused(err) {
		return s.explainRefusal(ctx, errors.Wrap(err, "failed to retrieve signature"))
	}

	if err != nil {
		if s.requireSignature {
			return errors.Wrap(err, "failed to retrieve signature (require_signature is enabled)")
		}

		s.logger.Warn("failed to retrieve signature; proceeding without signature verification",
			"release", rel.GetName(), "error", err)

		return nil
	}

	if sig == nil {
		if s.requireSignature {
			return errors.WithHintf(verify.ErrSignatureMissing,
				"No %q was found in release %q and update.require_signature is enabled.",
				s.SignatureAssetName(), rel.GetName())
		}

		s.logger.Warn("no signature found; skipping signature verification",
			"release", rel.GetName(), "expected", s.SignatureAssetName())

		return nil
	}

	fingerprint, err := trustSet.VerifyManifestSignatureSigner(manifest, sig)
	if errors.Is(err, verify.ErrSignerRevoked) {
		return s.explainRevokedSigner(ctx, rel, err)
	}

	if err != nil {
		return err
	}

	// Record the verifying key's fingerprint for the audit trail: it
	// identifies exactly which trust-anchor key authorised this update.
	s.logger.Info("signature verified",
		"resolver", s.keyResolver.Name(), "fingerprint", fingerprint)

	return nil
}

// fetchSignature retrieves the detached signature for rel, preferring
// [forge.SignatureProvider] when the provider opts in and falling
// back to asset-list lookup otherwise. Returns (nil, nil) when no
// signature is available by either route.
func (s *SelfUpdater) fetchSignature(ctx context.Context, rel forge.Release) ([]byte, error) {
	sig, err := s.releaseChannel().Signature(ctx, rel, verify.MaxSignatureSize)
	if err == nil {
		return sig, nil
	}

	if !errors.Is(err, forge.ErrNotSupported) {
		return nil, err
	}
	// ErrNotSupported: the channel has no direct route. Fall through to asset lookup.

	sigAsset, found := s.findSignatureAsset(rel)
	if !found {
		return nil, nil
	}

	return s.downloadBoundedAsset(ctx, sigAsset, verify.MaxSignatureSize, verify.ErrSignatureTooLarge, "signature")
}

// findSignatureAsset returns the release asset whose name matches the
// configured signature filename. The second return value is false when
// no matching asset is present.
func (s *SelfUpdater) findSignatureAsset(rel forge.Release) (forge.ReleaseAsset, bool) {
	return findAssetNamed(rel, s.SignatureAssetName())
}

// explainRevokedSigner tells a release signed by a revoked key apart from one
// signed by an unknown key, because the user should stop and report it rather
// than check their configuration (#214). It names the key, and the date it was
// revoked when the stored record has one (#275).
func (s *SelfUpdater) explainRevokedSigner(ctx context.Context, rel forge.Release, err error) error {
	const hint = "This release may come from a compromised key or a stale mirror. Don't install it; report it to the tool's maintainers."

	var revoked *verify.RevokedSignerError
	if !errors.As(err, &revoked) {
		return errors.WithHint(errors.Wrapf(err, "release %s is signed by a key that a rotation manifest revoked", rel.GetTagName()), hint)
	}

	msg := fmt.Sprintf("release %s is signed by key %s, which a rotation manifest revoked", rel.GetTagName(), revoked.Fingerprint)
	if since := s.revokedSince(ctx, revoked.Fingerprint); !since.IsZero() {
		msg += " on " + since.UTC().Format(time.DateOnly)
	}

	return errors.WithHint(errors.Wrap(err, msg), hint)
}

// revokedSince is the zero time when no date is stored. The date only feeds
// the message, so a record that cannot be read leaves it out.
func (s *SelfUpdater) revokedSince(ctx context.Context, fingerprint string) time.Time {
	if s.rotationInUse == nil {
		return time.Time{}
	}

	rec, err := s.rotationInUse.Load(ctx)
	if err != nil {
		return time.Time{}
	}

	return rec.RevokedSince[fingerprint]
}
