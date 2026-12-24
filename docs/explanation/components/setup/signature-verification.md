---
title: "Signature Verification, Trust Anchors & Key Resolvers"
description: "Phase 2 self-update signature verification: an immutable TrustSet with a minimum-strength policy, a detached-signature verifier, and a pluggable KeyResolver chain (embedded, WKD, composite cross-check) that diffuses the signing trust anchor away from the VCS. The verification primitives now live in the standalone signing/verify module; gtb consumes them."
date: 2026-05-21
tags: [component, security, signing, self-update, openpgp, wkd]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Signature Verification: Trust Anchors & Key Resolvers

Phase 1 of secure self-update verifies a downloaded binary against the release's `checksums.txt` manifest (see [Remote Checksum Verification](index.md#remote-checksum-verification-phase-1)). That defends against a corrupted or truncated download, but it does **not** defend against an attacker who can publish a *replacement* `checksums.txt`: anyone who compromises the VCS platform can swap both the binary and the manifest.

Phase 2 closes that gap: the release pipeline signs `checksums.txt` with an OpenPGP key, and the updater verifies that detached signature against a **trust set** of vetted public keys before the manifest is ever parsed. This page documents the cryptographic primitives that make up the trust layer.

!!! success "Status, Phase 2 shipped"
    Both the verification primitives and the production wiring are live:

    - **v0.12.2** (2026-06-09): first signed release. `checksums.txt.sig` attached to every release going forward; signature produced by an AWS-KMS-held RSA-4096 key via OIDC-federated CI.
    - **v0.13.0** (2026-06-09): `verify.DefaultRequireSignature = true`. Every update now refuses to install an unsigned release.
    - **v0.13.1** (2026-06-10): wired `verify.DefaultExternalKeyEmail = "release@phpboyscout.uk"` so the resolver chain becomes `CompositeResolver{Embedded, WKD}` by default. Before this, the verifier silently degraded to embedded-only: see [Interpreting verifier log output](#interpreting-verifier-log-output) below.

    Downstream tools using `pkg/setup` get the same wiring out of the box by setting `props.Tool.Signing.ExternalKeyEmail` in their root (or by passing `update.external_key_email` via config). Until spec 0225 these baselines were `Default*` variables on `go/signing/verify`; gtb now refuses a tool that still sets one. The [phase2-signing-prep doc](../../../development/phase2-signing-prep.md) and the [remote-update-checksum-verification spec](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0056-remote-update-checksum-verification) cover the rollout history end-to-end.

The verifier itself, `TrustSet`, the `KeyResolver` chain (embedded, WKD,
composite), `BuildKeyResolver`, the minimum-strength policy, the sentinel
errors and the `Max*` bounds, is the
[`gitlab.com/phpboyscout/go/signing-openpgp/verify`](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/verify) package.
Key rotation is [`gitlab.com/phpboyscout/go/signing-trust`](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-trust).
This page covers what GTB owns: how `SelfUpdater` (`pkg/setup`) wires the
module in, injecting an `*slog.Logger` and the hardened `*http.Client` from
[`pkg/http`](../http.md) for WKD fetches; the `update.*` config keys and
`Tool.Signing` fields an author and an operator set; and how to read the
verifier's log lines. A tool's signing baseline, the checksum gate included,
is a `props.Tool.Signing` field, not a package variable (spec 0225).

## Threat Model

A signature is only as trustworthy as the key used to check it. If the public key travels through the same channel as the binary (baked into source on the VCS) then a single VCS compromise lets an attacker replace the binary, the manifest, the signature, *and* the key. The signature would still "verify", against the attacker's own key.

The defence is to **diffuse the trust anchor**: publish the public key at an independent service whose compromise is uncorrelated with a VCS compromise, and require the two to agree. GTB publishes its release key via [Web Key Directory (WKD)](https://datatracker.ietf.org/doc/draft-koch-openpgp-webkey-service/) under a domain it controls, and cross-checks the embedded key against the WKD-served key on every update.

| Attacker capability | Outcome |
|---------------------|---------|
| Controls VCS only | Can replace binaries and the embedded key. The WKD cross-check detects the mismatch → update aborts. |
| Controls WKD endpoint only (DNS hijack, TLS MITM) | Cannot replace binaries. Cross-check fails → update aborts with a clear alarm. |
| Controls **both** VCS and WKD endpoint | Full compromise. Now requires breaching two independent systems within the same detection window. |

The objective is not invulnerability but **cost**: raising the attacker's bar from "breach one system" to "breach two independent systems at once". Simultaneous compromise of both sources remains unsolved at this layer and is deferred to a future transparency-log phase.

## TrustSet

A `TrustSet` is an immutable collection of public keys that can validate an update signature. It is constructed by a [`KeyResolver`](#keyresolver) per update attempt.

`LoadTrustSet` parses one or more ASCII-armored public-key blobs and enforces the [minimum-strength policy](#minimum-strength-policy) at construction time. Any weak key in the input aborts the load, so a weak key never enters a trust set even transiently.

- `Fingerprints` returns the 40-character uppercase hex fingerprint of every key, sorted ascending, so two trust sets can be compared for equality by their fingerprint slices (this is what [`CompositeResolver`](#compositeresolver) uses to cross-check).
- `VerifyManifestSignature` verifies an ASCII-armored detached signature over the manifest using any key in the set. It returns `nil` on the first key that validates, and `ErrSignatureInvalid` for an empty, malformed, or non-validating signature. The failure path deliberately does **not** name the keys tried, so a caller that logs only the sentinel does not leak which key rejected the signature.
- `VerifyManifestSignatureSigner` is the fingerprint-returning form: on success it returns the 40-char uppercase hex fingerprint of the key that validated the signature (empty on any error), so the updater can record which key authorised the update for the audit trail. `VerifyManifestSignature` delegates to it.

### Minimum-Strength Policy

Every key entering a trust set (embedded or fetched) is checked against a short, explicit accept-list. The check covers the primary key **and every signing-capable subkey**, because signature verification resolves issuers including subkeys; the RSA floor is also enforced at verification time (`MinRSABits`) as defense-in-depth.

| Algorithm | Decision |
|-----------|----------|
| Ed25519 (legacy `EdDSA` and modern `Ed25519` packet forms) | **Accepted** |
| RSA ≥ 3072 bits | **Accepted** |
| RSA < 3072 bits | Rejected (`ErrWeakKey`) |
| DSA, ElGamal, ECDH, ECDSA, X25519, X448, Ed448, RSA-encrypt-only | Rejected (`ErrWeakKey`) |
| Any unknown / future algorithm | Rejected (`ErrWeakKey`): fails closed |

The policy fails closed: an algorithm a future `go-crypto` release might add is rejected by the `default` branch rather than slipping through. A weak **embedded** key surfaces at binary startup (the binary refuses to start); a weak **WKD** key fails the individual update with `ErrWeakKey`. This is fail-loud at whichever layer introduced the weak key.

The signature's hash is checked too. A signature, or any packet merged beside it, over a hash other than SHA-256, SHA-384, SHA-512, SHA3-256 or SHA3-512 fails with `ErrSignatureInvalid`. gpg 2.x's defaults are unaffected. A release signed with an older or deliberately weakened setting has to be re-signed.

## KeyResolver

`KeyResolver` decouples *where the trust anchor comes from* from *how a signature is verified against it*. The updater depends on the interface; the concrete chain is wired per tool.


> [!NOTE]
> See [pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/verify](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/verify) for the full API definition.


Three implementations ship in Phase 2.

### EmbeddedResolver

Keys baked into the binary via `//go:embed`. No I/O; always available; preserves offline and air-gapped update paths.

Keys are parsed and strength-checked **at construction**, so a weak, malformed, or empty input **panics** in `NewEmbeddedResolver`. This is intentional: a broken embedded key is a build-time defect and must surface when the binary starts, not at the first update attempt. Tool authors typically call this from an internal `trustkeys` package at init, embedding their public keys:

```go
//go:embed keys/*.asc
var keyFS embed.FS

func Resolver() verify.KeyResolver {
    primary, _ := keyFS.ReadFile("keys/release.asc")
    return verify.NewEmbeddedResolver(primary)
}
```

### WKDResolver

Fetches a public key from a [Web Key Directory](https://datatracker.ietf.org/doc/draft-koch-openpgp-webkey-service/) URL derived from a release email. This is the independent, externally-administered trust anchor.

`NewWKDResolver` takes the release email and the hardened HTTP client; `WKDURLs` derives the two addresses below and is exported for tooling.

#### URL derivation: the only configurable input is the email

URL derivation follows [draft-koch-openpgp-webkey-service §3.1][wkd-draft]. Given a release email `release@example.org`, the resolver computes:

| Component | Source |
|-----------|--------|
| Local part | Everything before the `@` (`release`) |
| Domain | Everything after the `@`, lowercased (`example.org`) |
| Hash | SHA-1 of the lower-cased local part, encoded in z-base-32 |
| **Advanced URL** | `https://openpgpkey.<domain>/.well-known/openpgpkey/<domain>/hu/<hash>?l=<localpart>` |
| **Direct URL** (fallback on 404) | `https://<domain>/.well-known/openpgpkey/hu/<hash>?l=<localpart>` |

The `openpgpkey.` subdomain prefix is **not configurable**. It is part of the WKD wire format. Every WKD client (GnuPG, our `WKDResolver`, Sequoia, etc.) hardcodes this prefix when constructing the advanced URL, so a WKD-publishing domain serves the key under that fixed pattern.

Before deriving any URL, `WKDURLs` validates the email domain with the same hostname rules the publish side (`signing/openpgpkey.WriteWKDTree`) applies: the domain must be a plain DNS hostname (letters, digits, hyphens, dot separators) with no path separator, no `..`, and no leading/trailing dot. A domain that fails this check is rejected with an error rather than spliced into an `https://<domain>/…` URL, so an operator-supplied email cannot reshape the request target or escape the WKD path.

In practice: **the only thing a tool author aligns across the framework, the DNS, and the hosting account is the release email.** Setting `props.Tool.Signing.ExternalKeyEmail` (or `update.external_key_email` via config) is sufficient: the verifier derives the URLs, the operator stands up the matching `openpgpkey.<domain>` endpoint, the keys flow.

[wkd-draft]: https://datatracker.ietf.org/doc/draft-koch-openpgp-webkey-service/

!!! info "SHA-1 here is a directory lookup hash, not a security mechanism"
    The WKD wire format mandates SHA-1 to locate the key file. It is **not** used for integrity: signature verification runs on Ed25519/RSA via go-crypto. The `gosec` G401/G505 findings on this single use are exempted by path in `.golangci.yaml` for exactly this reason.

`Resolve` behaviour:

- Tries the **advanced** URL first; falls back to the **direct** URL only on HTTP 404. Any other failure (network, non-200, TLS, oversize, weak key) returns to the caller without falling through.
- Requires a hardened `*http.Client`: wire [`pkg/http.NewClient`](../http.md) so TLS 1.2+, certificate validation, the request timeout, and the HTTPS-downgrade redirect policy are all enforced. Non-HTTPS targets are refused outright.
- Caps the response body at `MaxWKDResponseSize` (64 KiB, accommodates multiple keys per identity) → `ErrWKDResponseTooLarge`.
- Parses the binary OpenPGP wire format and **filters the returned entities by UID-to-email match**: only keys carrying a User ID for the resolved address (`release@example.org`) are trusted. A WKD endpoint is addressed by the local-part hash, but the server still controls the returned bytes: without this filter a hostile or misconfigured directory could smuggle an off-address key into the trust set. When no returned key matches, `Resolve` fails with `ErrKeyResolverUnavailable`. This gives the single-source (`key_source=external`) path the same anchoring guarantee that the composite path gets from its fingerprint cross-check.
- Runs the same [strength policy](#minimum-strength-policy) as the embedded path on the surviving (UID-matching) keys.
- Surfaces network and HTTP failures as `ErrKeyResolverUnavailable`.

### CompositeResolver

Wraps an ordered list of resolvers and requires them to **agree** on the set of key fingerprints. The production default for GTB is `CompositeResolver{EmbeddedResolver, WKDResolver}`.


> [!NOTE]
> See [pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/verify](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/verify) for the full API definition.


- Children run **concurrently**; resolve cost is `max(child latencies)`, not the sum.
- **Fingerprint disagreement always aborts** with `ErrKeyResolverMismatch`, regardless of `RequireAll`. Tampering of a single source must never be silenced.
- `RequireAll == true` (**fail-closed**): any child failure aborts with `ErrKeyResolverUnavailable`. Recommended where WKD downtime is acceptable as a "skip this update" signal.
- `RequireAll == false` (**fail-open**): child failures are logged at Warn (when a `Logger` is set) and the composite returns the surviving children's trust set, as long as at least one succeeded. Suitable for tools that must update through transient WKD outages.

```
key_source: embedded  →  EmbeddedResolver                    (no cross-check)
key_source: external  →  WKDResolver                         (single source; UID-to-email filtered)
key_source: both      →  CompositeResolver{Embedded, WKD}    (default; cross-checked)
```

## Interpreting verifier log output

Every `gtb update` emits two structured log lines that tell you exactly which trust anchors were consulted. They're the primary diagnostic both for operators and for support conversations.

### `update signature verification configured`

Emitted at debug level when the updater is constructed, **before** any network I/O for signature material. The `resolver` field names the concrete `KeyResolver` that will be asked to produce the trust set. It is debug rather than info because the updater is built during the root pre-run of every command, so at info it appeared under `version` and `--help` as well as under `update`; pass `--debug` to see it.

```
DEBUG update signature verification configured resolver=<name>
```

| `resolver=<name>` value | Meaning | Trust-anchor count |
|--------------------------|---------|--------------------|
| `embedded` | Only the keys baked into the binary at build time. WKD is **not** consulted. Happens when `update.key_source` is `embedded`, OR when `key_source=both` but `update.external_key_email` is empty. | 1 |
| `wkd:<host>` | Only the keys served from that WKD endpoint. The embedded set is **not** consulted. Happens when `update.key_source` is `external`, OR when `key_source=both` but no keys were embedded into the binary. | 1 |
| `composite[embedded,wkd:<host>]` | **The intended Phase 2 default.** Both the embedded set AND the WKD-served set are fetched. Their fingerprints must agree, or the update aborts with `ErrKeyResolverMismatch`. | 2 |
| `composite[wkd:<host>,…]` (multiple WKD entries) | A tool author wired more than one external anchor. All listed entries are fetched in parallel and must agree. | ≥2 |

### `signature verified`

Emitted after the detached signature has been verified against the resolved trust set, i.e. after a successful signature check.

```
INFO signature verified resolver=<name> fingerprint=<40-char-hex>
```

The `fingerprint` field records the **verifying key's** 40-character uppercase hex fingerprint: exactly which trust-anchor key authorised this update. It is the primary audit-trail field: cross-reference it against `Fingerprints()` of the embedded/WKD key to confirm which anchor was used. The `resolver` value matches the one logged at `configured` (verification runs against the trust set the resolver produced). Seeing this line means:

1. `update.require_signature` was enabled (or the release happened to ship a sig anyway).
2. The trust set resolved successfully: including, for `composite[…]`, that all configured anchors **agreed on the same fingerprint set**.
3. The OpenPGP signature over `checksums.txt` validated against at least one key in that trust set.

### Failure-side log lines

Mismatch, missing signature, weak key, or signature-doesn't-validate all log at `Warn` or `Error` with the matching sentinel from the [Sentinel Errors](#sentinel-errors) table. Notable failure shapes:

```
WARN composite resolver failed (RequireAll=false, continuing) resolver=wkd:openpgpkey.example.com err=...
```

A child resolver in a `composite[…]` chain failed (typically a transient network error or a 404 from the WKD endpoint), but `RequireAll` was `false` (the default), so the surviving resolver's trust set was used and the update continued. Re-run with `--debug` and check the WKD endpoint if you see this consistently.

```
ERROR ErrKeyResolverMismatch: composite: resolvers returned divergent fingerprint sets
```

**Active-tampering signal.** Two trust anchors disagreed on which key is currently valid. The update is aborted; investigate which anchor is wrong before retrying. This is the highest-priority signal the verifier emits.

### Customer-facing summary

For tickets where a user asks "is my update actually being verified?", read the `resolver=` value:

- `resolver=composite[embedded,wkd:openpgpkey.phpboyscout.uk]`: full two-of-three trust-anchor independence. Both `internal/trustkeys/keys/*.asc` (embedded) and the live key served from Cloudflare Pages were consulted and agreed.
- `resolver=embedded`: single-anchor verification. The embedded key alone was authoritative. **Cryptographically sound, but lower defence-in-depth.** This was the state of v0.13.0 binaries between 2026-06-09 (Phase 2 ship) and 2026-06-10 (the `DefaultExternalKeyEmail` fix in v0.13.1). Tell the customer: their next `gtb update` (from v0.13.1+) will upgrade to the composite resolver automatically.
- `resolver=wkd:…`: single-anchor verification via WKD only. The customer's tool was built without an embedded key; the externally-served key is the sole trust anchor.

## Sentinel Errors

Match on these with `errors.Is`; the underlying cause is wrapped for diagnostics but the sentinel is the contract.

| Error | Meaning |
|-------|---------|
| `ErrSignatureInvalid` | No key in the trust set validated the signature; also returned for an empty or malformed signature, or one over a weak hash. |
| `verify.ErrSignerRevoked` | The signing key is one an applied rotation manifest revoked. It matches `ErrSignatureInvalid` too, so a caller that checks for that still catches it. |
| `ErrSignatureMissing` | `require_signature` is set but no signature asset was found in the release. |
| `ErrWeakKey` | A key (embedded or fetched) failed the minimum-strength policy. |
| `ErrSignatureTooLarge` | The detached-signature download exceeded `MaxSignatureSize`. |
| `ErrWKDResponseTooLarge` | A WKD response exceeded `MaxWKDResponseSize`. |
| `ErrKeyResolverUnavailable` | A resolver could not produce a trust set (network/HTTP failure, or all children failed). |
| `ErrKeyResolverMismatch` | Successful resolvers returned divergent fingerprint sets: a tampering alarm. |

## Tunable Bounds & Defaults

The two size caps are package variables on `gitlab.com/phpboyscout/go/signing-openpgp/verify`, which a tool author can override in `main()`. Setting one on `go/signing/verify` has no effect, because from go/signing v0.16.0 those are copies:

| Variable | Default | Purpose |
|----------|---------|---------|
| `MaxSignatureSize` | 8 KiB | Cap on a detached-signature download (real signatures are < 1 KiB). |
| `MaxWKDResponseSize` | 64 KiB | Cap on a WKD key fetch (room for multiple keys per identity). |

The signing baseline is four fields on `props.Tool.Signing`, set in the tool's root beside `RequireChecksum`. Each is the value an update uses when config does not set its `update.*` key. A generated project writes them from the manifest's `signing` block.

| Field | Framework default | Purpose |
|-------|-------------------|---------|
| `RequireSignature` (`*bool`) | `false` | Signature enforcement. Set `props.BoolPtr(true)` once a signed release exists and clients have received an embedded key in a prior release. |
| `KeySource` (`string`) | `"both"` | `embedded` \| `external` \| `both`. |
| `RequireExternalCrosscheck` (`*bool`) | `false` | When `true`, a WKD fetch failure aborts the update rather than silently falling back to embedded-only. |
| `ExternalKeyEmail` (`string`) | `""` | Email used to derive the WKD URL; set to the tool's release email. |

Until `RequireSignature` is on, nothing stops an update that carries no signature, so two things remind the author. The tool's `doctor` reports an **Update signatures** warning while it has a release key (an embedded key, or an external key email) and `update.require_signature` resolves false. `gtb generate` and `gtb regenerate` print a hint when the manifest has `signing.enabled` without `require_signature`. Both name `gtb enable signing --require-signature`, and neither changes the default.

The `Default*` variables on `gitlab.com/phpboyscout/go/signing/verify` are no longer read. A tool that still sets one is refused before any command runs, with `ErrOldSigningDefault` naming the field to use instead (spec 0225 D3). The [migration note](../../../reference/migration/v0.x-signing-defaults-on-the-tool.md) has a before and after for each.

## Wiring into SelfUpdater

`SelfUpdater` consumes the trust layer automatically during `Update()`. A tool author supplies the keys; the framework builds the resolver from config.

### Supplying keys

```go
//go:embed keys/release.asc
var releaseKey []byte

props.Tool.Signing.EmbeddedKeys = [][]byte{releaseKey}
updater, err := setup.NewUpdater(ctx, props, version, force)
```

`Tool.Signing.EmbeddedKeys` hands the framework the raw armored keys; `NewUpdater` calls [`verify.BuildKeyResolver`](#buildkeyresolver) (in `signing-openpgp/verify`), and wraps it in signing-trust's rotating resolver when the tool names a rotation authority, with the resolved `update.key_source` family to produce the resolver. The resolver chain is not pluggable from outside the framework: a further source (a DNS resolver, Sigstore) is a `Tool.Signing` field when a tool asks for one.

`Tool.Signing.AnchorOnlyKeys` takes keys that must be in the trust set but may never sign a release. A rotation-authority key is the case: it is published in the same WKD bucket as the release keys, so the embedded set has to include it for the cross-check to agree. The framework adds these keys to the trust set and passes their fingerprints to `verify.KeyResolverConfig.AnchorOnlyFingerprints`. A manifest signed by one then fails with `verify.ErrSignatureInvalid`. gtb passes its rotation-authority key this way, from `cli/pkg/trustkeys/authority/`, and a generated tool from `internal/trustkeys/authority/`.

### BuildKeyResolver

`verify.BuildKeyResolver` maps a `key_source` onto a concrete resolver:

| `key_source` | Result | Errors when |
|--------------|--------|-------------|
| `embedded` | `EmbeddedResolver(keys)` | no keys supplied |
| `external` | `WKDResolver(email)` | no `external_key_email` |
| `both` (default) | `CompositeResolver{Embedded, WKD}` when both keys and email are present; degrades to whichever single source is configured | neither keys nor email |

`RequireExternalCrosscheck` maps to `CompositeResolver.RequireAll`. Embedded keys are strength-checked here, so a weak or malformed key is returned as an error from `NewUpdater` (not a panic).

### Configuration

End users tune behaviour via the `update.*` config keys (each also settable via the tool's env prefix and resolved with the same precedence as `require_checksum`: explicit config → env var → the tool's `props.Tool.Signing` field → the framework default):

```yaml
update:
  require_signature: false            # else Tool.Signing.RequireSignature
  signature_asset_name: ""            # override "checksums.txt.sig"
  key_source: both                    # embedded | external | both
  external_key_email: ""              # WKD lookup email; else Tool.Signing.ExternalKeyEmail
  require_external_crosscheck: false  # abort if WKD unreachable (CompositeResolver.RequireAll)
```

### Verification ordering and failure policy

During `Update()`, after the checksums manifest is downloaded but **before** it is parsed:

1. The trust set is resolved (the composite cross-check runs here, the earliest failure point).
2. The detached signature is fetched (via [`SignatureProvider`](https://forge.go.phpboyscout.uk/explanation/optional-capabilities/) when the provider opts in, else by asset-name lookup).
3. The signature is verified over the **raw manifest bytes**. Only on success is the manifest parsed for checksum comparison.

Failure handling is deliberately asymmetric:

| Condition | Outcome |
|-----------|---------|
| Signature present but does not verify | **Always fatal** (`ErrSignatureInvalid`): a forged/corrupt signature is never accepted |
| Trust anchors disagree (`ErrKeyResolverMismatch`) | **Always fatal**: active-tampering signal |
| The static channel refuses a redirect on the way to the checksums or the signature (`static.ErrEscapesBase`, `static.ErrTooManyRedirects`) | **Always fatal**: the store sent the updater somewhere it will not follow |
| Signature absent, resolver unreachable, or no resolver configured | Gated by `require_signature`: fail-closed aborts, fail-open logs a warning and proceeds |

## Key Rotation

Trust sets hold multiple keys, and verification passes if **any** key validates the signature. During a rotation window the release pipeline signs `checksums.txt` with both the outgoing and incoming keys, and a new WKD identity serves the new set alongside the embedded keys. Once every supported tool version has shipped with the new key, the old key stops signing; its public half stays embedded for as long as older releases should verify, and the WKD entries shipped binaries pin are never edited, because the verifier requires the two anchors to agree exactly. That is scheduled rotation, and it needs nothing below.

### Emergency rotation: the rotation manifest

!!! warning "Not in a release yet"
    Don't embed a rotation authority key in a release yet. That is the minisign
    key in `internal/trustkeys/rotation/`. The OpenPGP key in
    `internal/trustkeys/authority/` isn't affected.

When a release key is stolen, waiting for every installed binary to ship a new trust set is too slow. An emergency rotation is a **rotation manifest**: a signed instruction that adds replacement release keys and revokes compromised ones, carried as two files on a release, `rotate-keys.json` and its minisign signature `rotate-keys.json.minisig`. The format and the verification belong to go/signing; the updater's side is described here, and the whole design is in [spec 0101](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0101-signing-key-rotation).

A tool takes part by naming the minisign public keys allowed to sign a manifest, in `props.Tool.Signing.RotationAuthorityKeys`. These are a separate power from `AnchorOnlyKeys`: an anchor-only key may not sign a release, and a rotation authority may rewrite the trust set. With no authority keys, the updater never reads a manifest and behaves exactly as before.

A generated tool with signing enabled has an `internal/trustkeys/rotation/` directory for them, wired through `trustkeys.RotationAuthorityKeys()`. Each `*.pub` file there (a minisign public-key file, comment line and all) is embedded at build time. It ships empty, so a generated tool takes no part in rotation until its author adds a key. gtb's own binary reads `cli/pkg/trustkeys/rotation/` the same way, and has no key there yet.

With them, an update does this, before it checks the release's own signature:

1. If the release lists `rotate-keys.json`, the updater fetches it and its signature (the static channel lists both in `release.json`; a forge release carries them as assets of those names).
2. go/signing verifies the signature against the authority keys and applies the manifest to the agreed trust set: `agreed − revoked ∪ added`. Agreement between the embedded keys and the WKD bucket is still computed on the compiled-in keys alone, so no bucket a shipped binary pins ever changes.
3. The applied record (epoch, added keys, revoked fingerprints, and a revoke date where the manifest gave one) is saved as `rotation.json` in the tool's config directory, and re-applied on every later verification, offline ones included. A later release without a manifest keeps the replacement key trusted.
4. The release signature is then checked against the rotated set, so a release signed by the replacement key installs on the same update.

Manifests are cumulative: each one carries every add and revoke since the baseline, whatever its `reason` ([spec 0101](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0101-signing-key-rotation) D5). An install that skipped the release that introduced a revoke has no stored copy of it, and learns it only from a later manifest. `sigillum keys rotate` carries the revokes forward when given `--previous`.

A copy applies the rules of the binary that runs the update. Copies built on gtb v0.52.0 to v0.55.1 refuse a revoke in a `scheduled` manifest, so while any are installed, a manifest that carries a revoke says `reason: compromise`. Copies built on v0.52.0 to v0.55.0 also build the record from the manifest alone, so a manifest that leaves out a revoke trusts that key again on them. v0.55.1 refuses such a manifest instead. The cumulative rule keeps every one of them safe.

| Condition | Outcome |
|-----------|---------|
| The release lists a manifest that cannot be fetched, has no signature, or does not verify | **Always fatal**, whatever `require_signature` says |
| The manifest does not parse, or names a fingerprint that is not 40 hex characters | **Always fatal** (`verify.ErrRotationManifestMalformed`); nothing changes |
| The manifest is expired, future-dated, names an anchor-only key, is more than 1024 epochs above the stored one, or would leave no key that may sign | **Always fatal** (`verify.ErrRotationRefused`); nothing changes |
| The manifest's epoch is below the stored one | **Always fatal** (`verify.ErrRotationReplayed`) |
| The manifest leaves out a revoke `rotation.json` holds | The record keeps the revoke, because revocation is permanent. The manifest is still wrong: an install that skipped the revoking release holds no copy of the revoke, so on it the key stays trusted |
| The manifest's epoch equals the stored one, with the same added keys and no revoke the record lacks | A no-op, so a manifest every later release carries applies once |
| The manifest's epoch equals the stored one, with other added keys or a new revoke | **Always fatal** (`verify.ErrRotationRefused`); an epoch is never reissued with new keys |
| Saving the record would drop a revoke it holds | **Always fatal** (`verify.ErrRotationRefused`), and the record keeps the revoke. This stops two updates in one process from losing one. Updates in two processes at once are not serialised |
| The release lists no manifest | The stored record stays in force |
| The release is signed by a key the record revokes | **Always fatal** (`verify.ErrSignerRevoked`). The update names the key and says a rotation manifest revoked it, with the date when the manifest gave one, and its hint tells the user not to install it and to report it, because the key may be compromised or the mirror stale. A key nobody ever trusted still fails as `signature verification failed`, which is usually misconfiguration. A record stored before revoke dates existed has none until a later manifest carries the revoke again, so its message gives the key without a date |
| `rotation.json` cannot be read, is not JSON, holds a key that does not parse, holds a revoke that is not 40 hex characters, or holds keys at epoch 0 | **Always fatal** (`ErrRotationStoreCorrupt`), whatever `require_signature` says, and never treated as empty, because the empty record forgets every revoke |
| `rotation.json` would leave no key that may sign | **Always fatal** (`verify.ErrRotationRefused`), whatever `require_signature` says |

Two details protect the record. A config directory inside a git checkout could have been supplied by the repository, so there the record is neither read nor written: a manifest still applies for that run, from memory, the same treatment the trust store and the update pin get. **A key that manifest revoked is trusted again** on the next update whose release carries no manifest, so every update there warns, and `doctor`'s **Key rotation** check warns too. A tool with `props.ConfigDirXDG` meets this wherever `~/.config` is itself a git repository. And `update.rotation.enabled: false` turns rotation off for a locked-down deployment that pins its trust set. The cost is that a key the maintainers revoke stays trusted, so the updater warns on every manifest it skips and `doctor`'s **Key rotation** check warns while it is off. A project-local config cannot set that key until the folder is trusted.

A tool that changes its directory style after a release leaves `rotation.json` in the old directory, and nothing reads it there. Until an update meets a release that carries a manifest, a key revoked before the change is trusted again. Keep the manifest on every release, or move the file with the rest of the directory.

The command that issues a manifest is sigillum's `keys rotate`, from sigillum v0.6.0, and [Issue a rotation manifest](https://sigillum.phpboyscout.uk/how-to/issue-a-rotation-manifest/) is the runbook. gtb's own binary embeds no rotation authority yet, so no gtb release carries a manifest today.

## See Also

- [signing module documentation](https://signing.go.phpboyscout.uk) and [pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/verify](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/verify) and [pkg.go.dev/gitlab.com/phpboyscout/go/signing-trust](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-trust): the canonical reference for the extracted verifier and rotation APIs.
- [Setup Package](index.md): the surrounding self-update system and Phase 1 checksum verification.
- [Secure Releases How-To](../../../how-to/secure-releases.md): operator-facing setup story.
- [HTTP client](../http.md): the hardened client `WKDResolver` expects.
- [remote-update-checksum-verification spec](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0056-remote-update-checksum-verification): full design, decisions, and rollout phases.
