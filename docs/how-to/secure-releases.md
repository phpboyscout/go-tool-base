---
title: Verify releases on self-update
description: Turn on checksum and signature verification for a tool's self-update so it rejects tampered binaries, then publish releases the verifier accepts. Signing itself is done by sigillum.
tags: [how-to, update, security, checksum, signature, releases]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Verify releases on self-update

Set the baseline on `props.Tool.Signing` in your tool's root. Both requirements are off unless you turn them on:

```go
Signing: props.SigningConfig{
    EmbeddedKeys:     trustkeys.Keys(),      // release public keys, //go:embed
    ExternalKeyEmail: "release@example.com", // WKD identity, cross-checks the embedded key
    KeySource:        "both",                // "embedded" | "external" | "both" (the default)
    RequireChecksum:  props.BoolPtr(true),   // refuse a release with no checksums.txt
    RequireSignature: props.BoolPtr(true),   // refuse a release with no valid checksums.txt.sig
},
```

Users and deployments can override each requirement in config, or in the environment under the tool's `EnvPrefix`:

```yaml
update:
  require_checksum: true
  require_signature: true
```

```bash
export MYTOOL_UPDATE_REQUIRE_SIGNATURE=true
```

A generated project writes the `Signing` block from the manifest's `signing` entry, so for one of those run `gtb enable signing --require-signature` rather than editing it by hand.

With both on, `Update()` downloads `checksums.txt` and its detached signature `checksums.txt.sig`, verifies the signature over the manifest bytes against the release key, then checks the binary's SHA-256 against the manifest. Any failure aborts before anything is installed. The full set of keys is under [Configuration surface](#configuration-surface).

## What the updater does

Self-update verifies a SHA-256 checksum manifest and, when the tool is set up for it, an OpenPGP signature over that manifest. Signature verification has been live in `gtb` since v0.12.2 and enforced since v0.13.0. For your own tool it stays off until you turn it on, because a tool that demanded a signature before its users held an embedded key would lock them out of the update that fixes it.

- **Checksum**: a tampered or truncated binary is rejected, and a pass is logged at INFO (`"checksum verified"`). With `RequireChecksum` unset, a release with no manifest logs a warning and the update proceeds.
- **Signature**: this closes the same-origin gap. An attacker who can replace the binary on the release platform can replace `checksums.txt` too, and only a signature from an off-platform key defeats that. Once the tool has a release key, embedded or by WKD, a present but invalid signature or a disagreement between the embedded and external key always aborts. With no key configured, no signature is checked, and requiring one refuses every update. An absent signature aborts only when `RequireSignature` is on. A pass is logged at INFO (`"signature verified"`).
- **Requiring a signature implies a manifest**: with `require_signature` on, a release with no `checksums.txt` aborts too, because the signature is over the manifest.
- **Offline updates**: the offline update path cannot verify signatures, so with `require_signature` on it refuses.

Signing is not done by gtb. The separate [sigillum](https://sigillum.phpboyscout.uk) CLI produces the signature; see [sign a release artefact](https://sigillum.phpboyscout.uk/how-to/sign-a-release-artefact/). gtb only verifies. The design is in [`0056-remote-update-checksum-verification`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0056-remote-update-checksum-verification).

## How it fits together

```
Update() →  findReleaseAsset()           = target binary
         →  fetchChecksumsManifest()     = checksums.txt (via ChecksumProvider or asset list)
         →  VerifyChecksumFromManifest() = binary SHA-256 vs manifest entry
         →  extract()                    = only reached when verify succeeds
         →  binaryCheck()                = the binary's recorded version vs the one asked for
```

`checksums.txt` is GoReleaser's default manifest. One `<hex-sha256>  <filename>` entry per line. If your `.goreleaser.yaml` uses the defaults, no changes are needed; the file is already attached to every release.

## Producing verifiable releases

### GoReleaser (recommended)

The default GoReleaser `checksum` block generates `checksums.txt` and attaches it to the release. No configuration change is required. Verify locally with:

```bash
just snapshot
ls dist/checksums.txt
```

**The release runs the binary it built before publishing.** The scaffolded
`.goreleaser.yaml` (and gtb's own) carries a post-build hook that runs the
freshly built artefact once, `<tool> version --ci`, on the target that matches
the runner; the other targets pass through. A tool whose binary cannot start
therefore fails the build, and nothing is published. This is deliberately the
artefact GoReleaser built and not a `go run` of the package: the two are
different builds (main path, tags, ldflags, CGO), and a release that built a
single `main.go` instead of the package shipped green with a binary that died
at start (go-tool-base #95). A tool that needs a build tag to start sets it in
the build's `flags`, where the hook already sees it.

### Manual / CI pipelines

If you don't use GoReleaser, produce the manifest with standard `sha256sum` output and upload it alongside the binaries. The file format is:

```
<64-hex-hash>  <filename>
<64-hex-hash>  <filename>
```

Blank lines at end-of-file are tolerated; **every other line must match** or the whole manifest is rejected (a truncated manifest never produces a false pass).

### Bitbucket

Upload `checksums.txt` to the repository's **Downloads** alongside the binaries (same upload flow as your release assets). The Bitbucket provider looks it up by exact filename: not via the asset-name regex that the binary uses.

### Direct HTTP releases

Set `checksum_url_template` in the `direct` configuration subtree to a URL template that expands to the manifest location:

```yaml
direct:
  url_template: https://releases.example.com/{tool}/{version}/{tool}_{os}_{arch}.{ext}
  checksum_url_template: https://releases.example.com/{tool}/{version}/checksums.txt
```

The release source itself names only the connection:

```go
props.Tool.ReleaseSource = props.ReleaseSource{Type: "direct"}
```

The same placeholders (`{version}`, `{version_bare}`, `{os}`, `{arch}`, `{tool}`, `{ext}`) are available.

### Publishing on the static channel

A tool on the static release channel ([spec 0203](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0203-the-static-release-channel)) reads no forge, so the release has to publish what the reader needs: a per-tag `release.json` beside the archives and a `latest.json` pointer at the base URL, moved last. The scaffolded `.goreleaser.yaml` of a project generated with `--release-channel static` carries the three pieces, in pipeline order:

1. A **`before_publish`** hook (GoReleaser **Pro**, the one slot that runs after checksums and signatures exist and before anything is uploaded) runs `go tool releasemanifest`, which writes `dist/release.json` and `dist/latest.json` from `metadata.json`, `checksums.txt` and the archives themselves. The `go.mod` `tool` directive for it is scaffolded with the channel.
2. **`blobs:`** uploads the tag's objects to an S3-compatible store, `release.json` among them, under `<base URL path>/<tag>/`.
3. A **`publishers:`** entry, last in the publish pipe and skipped with it, runs `scripts/move-pointer.sh`: a conditional SigV4 `curl` that reads the pointer's ETag and `PUT`s the new one with `If-Match` (`If-None-Match: *` for a first release) and `Cache-Control: no-cache`, so two publishes cannot silently clobber each other.

The pipeline needs, as CI/CD variables: `GORELEASER_KEY` (the Pro licence; the scaffolded GitLab pipeline sets the goreleaser component's `pro: true` input), `RELEASE_STORE_ENDPOINT` and `RELEASE_STORE_BUCKET` (the store's S3 endpoint and bucket; the scaffolded pipeline maps the estate's onto them), and `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` for the store, which the estate's goreleaser component supplies. The public base URL must serve the bucket's path prefix. The signature over `checksums.txt` is produced exactly as above; the manifest names it and the reader verifies it the same way.

The layout, field by field, is [the static release channel reference](../reference/static-release-channel.md); a publisher without GoReleaser follows it directly.

## Consuming (tool author)

### Pick a failure mode

By default a release without `checksums.txt` logs a warning and the update proceeds, which keeps tools whose existing releases predate the manifest working. Once your tool has shipped at least one release with a manifest, set `RequireChecksum` as shown at the top. The fields are pointers so "unset" stays distinguishable from "explicitly false": nil leaves the framework default, which is off.

### Overriding at runtime

```yaml
update:
  require_checksum: true          # abort if manifest missing or verification fails
  checksum_asset_name: ""         # override default "checksums.txt" filename
```

The environment variable is `<PREFIX>_UPDATE_REQUIRE_CHECKSUM`, using the tool's configured env prefix. Precedence is the framework's usual one: a value set by an environment variable (or a changed flag) beats the config files, and any of those beats the tool-author baseline in `props.Tool.Signing.RequireChecksum`. See [the configuration reference](../reference/config/index.md#which-layer-wins-the-precedence-order).

> **GTB itself** sets both `Signing.RequireChecksum` and `Signing.RequireSignature`: every `gtb update` verifies. Updating across a legacy release that predates the manifest needs both turned off, `GTB_UPDATE_REQUIRE_CHECKSUM=false` and `GTB_UPDATE_REQUIRE_SIGNATURE=false` (or `update.require_checksum: false` and `update.require_signature: false`), because a required signature needs a manifest too. All GoReleaser-built releases have one, so this should rarely apply.

### Size bounds

The manifest download is capped at `setup.DefaultMaxChecksumsSize` (1 MiB); the
binary download at `setup.DefaultMaxBinaryDownloadSize` (512 MiB). A hostile
server streaming beyond those bounds aborts with `ErrChecksumTooLarge`.

Those are constants, not package variables (the previous mutable globals
raced under `t.Parallel()` and scoped a bound to the whole process). No tool
has needed a different bound; one that ships larger artefacts asks for a
`props.Tool` field rather than a per-updater option.

## Signed manifests

A checksum defends against accidental corruption and single-asset tampering, but a full compromise of the release platform can replace both the binary and `checksums.txt`. Signing the manifest with a project-controlled key closes that gap: an attacker who replaces the files still cannot produce a valid `checksums.txt.sig` without the private key.

!!! info "Verifier API extracted into the signing module"
    The verification primitives, `TrustSet`, the `KeyResolver` chain
    (embedded, WKD, composite), `LoadTrustSet` and the minimum-strength
    policy, live at **`gitlab.com/phpboyscout/go/signing-openpgp/verify`**.
    go-tool-base's `SelfUpdater` (in `pkg/setup`) consumes the baseline on
    `props.Tool.Signing`, injecting an `*slog.Logger` and a hardened
    `*http.Client`. Where the snippets below show these symbols with a
    `setup.` prefix, read them as `verify.`. See the
    [Signature Verification component reference][svdocs] and the
    [signing module docs](https://signing.go.phpboyscout.uk).

> **Status**: the rollout is complete for `gtb` itself. Every release carries a
> detached `checksums.txt.sig` alongside the manifest, produced by the GoReleaser
> `signs` block in `.goreleaser.yaml`, and `cli/pkg/cmd/root/root.go` sets
> `RequireSignature: props.BoolPtr(true)`, so `gtb update` refuses an unsigned
> release rather than warning about one.
>
> **For a tool you build on GTB, the default is off.** Turn it on in your
> root once a signed release is out and a key has shipped ahead of it. The
> [Signing Prep](../development/phase2-signing-prep.md) checklist has the
> N+1 / N+2 / N+3 ordering, and the [Signature Verification component](../explanation/components/setup/signature-verification.md)
> has the verifier API.
>
> Until you turn it on, the tool warns you. `generate` and `regenerate` print a
> hint when the manifest has `signing.enabled: true` and no
> `require_signature`, and the tool's `doctor` reports an **Update signatures**
> warning when it has a release key but does not require signatures. For a
> generated tool, `gtb enable signing --require-signature` sets it in the
> manifest and the root.

### Producing signed releases

The signature is produced by [sigillum](https://sigillum.phpboyscout.uk); its flags, backends and reproducible-signature options are in [Sign a release artefact](https://sigillum.phpboyscout.uk/how-to/sign-a-release-artefact/), and the signature checks out under `gpg --verify` as well as the in-tool verifier. The rest of this section is gtb's own wiring. GoReleaser signs `checksums.txt` via a `signs` block that shells out to `scripts/sign-release.sh`, producing an ASCII-armored detached `checksums.txt.sig` (the exact shape `TrustSet.VerifyManifestSignature` expects):

```yaml
# .goreleaser.yaml
signs:
  - id: checksums
    cmd: scripts/sign-release.sh
    artifacts: checksum
    signature: "${artifact}.sig"
    args: ["${artifact}", "${signature}"]
    output: true
```

`scripts/sign-release.sh` does not touch a local gpg keyring. It shells out to
`sigillum sign --backend aws-kms`, so the private half never leaves KMS and nothing on
the runner can export it. Three variables select the key, all with defaults:

| Variable | Default | What it is |
| :--- | :--- | :--- |
| `GTB_SIGNING_KEY_ID` | `alias/gtb-release-signing-v2` | the KMS key alias to sign with |
| `GTB_SIGNING_KEY_PUBLIC` | `cli/pkg/trustkeys/keys/signing-key-v2.asc` | the public half, which must be present in the working tree |
| `AWS_REGION` | `eu-west-2` | where the key lives |

**There is no signing gate, and the script fails closed.** If neither
`AWS_ACCESS_KEY_ID` nor `AWS_WEB_IDENTITY_TOKEN_FILE` is set, `sign-release.sh`
refuses to sign and exits non-zero rather than quietly producing an unsigned
release. A tag pipeline that cannot reach KMS fails; it does not degrade.

CI resolves credentials through **OIDC web identity** rather than a stored
secret. GitLab injects a token with `aud: sts.amazonaws.com`, the job writes it to
a file, and the AWS SDK assumes the signer role. That role's trust policy pins it
to `project_path:phpboyscout/go-tool-base:ref_type:tag:ref:v*`, so a leaked role
ARN still only lets this project's **tag** pipelines sign anything.

> **One signer, two trusted keys.** The 2026-07-24 rotation moved signing
> to `alias/gtb-release-signing-v2` in a new AWS account; releases were
> signed with both keys until every supported binary trusted v2, and the
> old account was closed on 2026-09-15, which destroyed the v1 private key.
> The v1 **public** key stays in `cli/pkg/trustkeys/keys/` so releases
> signed before then keep verifying: verification is offline and never
> needs the private half. Nothing in the pipeline references v1 any more.

The **sign→verify contract**. That a signature `sigillum sign` produces is
accepted by the trust set self-update enforces is tested in sigillum, by
`pkg/cmd/sign/trustset_contract_test.go`, since gtb no longer ships the `sign`
command. gtb owns the verifying half, in `pkg/setup` over `go/signing-openpgp/verify` and `go/signing-trust`.

!!! warning "Coverage gap: the KMS path in `scripts/sign-release.sh`"
    The script itself is not exercised by any test. It is KMS-only, it shells out
    to `sigillum sign --backend aws-kms` and refuses to run without AWS credentials, so
    covering it requires a real KMS key and OIDC-derived credentials.

    The previous end-to-end test (`TestSignReleaseScript_VerifiesViaTrustSet`, gated
    `INT_TEST_SIGNING=1`) drove the script with **gpg** and was lost when signing
    moved to [`go/signing`](https://signing.go.phpboyscout.uk). It cannot simply be
    restored: the gpg path it depended on no longer exists.

    What remains untested is therefore the script's argument wiring and its KMS
    round-trip, not the cryptographic contract above.

### Customised `.goreleaser.yaml` and `.gtb/ignore`

`gtb enable signing --key-id …` (and `gtb disable signing`) adds or removes the
top-level `signs:` block in your `.goreleaser.yaml`. It does this **without
re-rendering the whole file**, so a hand-customised release config, extra
builds, `app_bundles:`, `dmg:`, deliberate platform exclusions, is preserved.
The precedence is:

1. **Listed in [`.gtb/ignore`](configure-generator-ignore.md)** → the file is
   never written (this takes precedence over the command's overwrite mode). The
   command prints the exact `signs:` block to paste and continues with the rest
   of enable signing.
2. **Present and safely editable** → only the top-level `signs:` key is
   injected (enable) or removed (disable); every other block, comment, and
   scalar is left byte-for-byte intact. Disable removes **only** a block gtb
   itself wrote (identified by its `# Release signing: gtb enable signing wired
   this.` marker); an author-written `signs:` block is never touched.
3. **A `signs:` block already exists, the file is unparseable, holds more
   than one YAML document or repeats a key, or absent-then-customised** → the file is not
   modified; the command prints the block to
   paste (advisory) and still scaffolds `internal/trustkeys`, wires the root
   command, and updates the manifest.

Because the release-config edit can degrade to an advisory, always check the
command output: it states clearly when `.goreleaser.yaml` was **not** modified
and manual action is required. Only a brand-new (absent) `.goreleaser.yaml` is
rendered from the full skeleton, and not if `.gtb/ignore` lists it: an ignored
path is never created either.

### Trust model at a glance

A signature is only as trustworthy as the key used to verify it. The verifier uses a **composite trust set**: the verifier loads public keys from two independent sources and requires their fingerprints to agree before accepting a signature.

```
┌─────────────────────┐      ┌──────────────────────────────┐
│  embedded in binary │      │   external: Web Key Directory │
│  (//go:embed)       │      │   or custom HTTPS endpoint    │
└──────────┬──────────┘      └──────────────┬───────────────┘
           │                                │
           └──────────►  CompositeResolver ◄┘
                             fingerprints must match
                                     │
                                     ▼
                              TrustSet ──► verify(checksums.txt.sig)
```

- **Embedded key**: baked into each binary at build time via `//go:embed`. Works offline and in air-gapped environments. Rotates only when a new binary is shipped.
- **External key (third-party source)**: fetched from an HTTPS endpoint under a domain you control. For a VCS compromise to produce a valid signature, the attacker must *also* control your DNS and TLS termination; the two trust anchors are administered independently. The canonical implementation is [Web Key Directory (WKD)](https://datatracker.ietf.org/doc/draft-koch-openpgp-webkey-service/), an OpenPGP RFC-draft serving public keys from a well-known path. Other HTTPS endpoints (self-hosted, Vault, a static S3 bucket) are supported via a custom `KeyResolver`.

### Resolver implementations

```go
// Interface — implement this to plug in any key source.
type KeyResolver interface {
    Resolve(ctx context.Context) (*TrustSet, error)
}
```

Three ship with GTB:

| Resolver | Source | Offline? | Primary use |
|----------|--------|----------|-------------|
| `setup.NewEmbeddedResolver(...)` | `//go:embed` of `*.asc` files in `internal/trustkeys/keys/` | ✅ Yes | Always available; the fallback that keeps air-gapped updates working. |
| `setup.NewWKDResolver(cfg)` | `https://openpgpkey.<domain>/.well-known/openpgpkey/<domain>/hu/<z-base-32>?l=<email>` | ❌ No | The project's public key published via the GPG WKD standard; cross-checks the embedded copy. |
| `setup.CompositeResolver{Resolvers: []KeyResolver{embedded, wkd}}` | Both, with fingerprint-equality enforcement | ⚠️ Partial | The production default. Offline builds still work via `update.key_source=embedded`. |

### Configuration surface

```yaml
update:
  require_signature: false               # else props.Tool.Signing.RequireSignature
  key_source: both                       # "embedded" | "external" | "both"
  external_key_email: release@example.com  # drives the WKD URL
  require_external_crosscheck: false     # true → WKD failure aborts update
  signature_asset_name: ""               # override default "checksums.txt.sig"
```

The tool's own baseline, used when config leaves a key unset, goes on
`props.Tool.Signing` in the root:

```go
Signing: props.SigningConfig{
    EmbeddedKeys:              trustkeys.Keys(),
    RequireSignature:          props.BoolPtr(true),
    KeySource:                 "both",
    ExternalKeyEmail:          "release@example.com",
    RequireExternalCrosscheck: props.BoolPtr(true),
},
```

A generated project writes these from the manifest's `signing` block, so set
them with `gtb enable signing` rather than by hand.

### Publishing a public key

1. **Generate** an Ed25519 signing keypair (RSA-4096 is acceptable if your KMS doesn't support Ed25519). DSA, 1024-bit RSA, and weak curves are refused at load time.
2. **Embed** the public half. Drop the ASCII-armored file at `internal/trustkeys/keys/signing-key-v1.asc` in your repo: `go:embed` picks it up at build time. Tests gate a CI check that refuses any accidentally committed private key.
3. **Publish** the same key via your chosen external source:
   - **WKD**: serve the ASCII-armored key at the WKD path under `openpgpkey.<yourdomain>`. DNS and TLS cert are your trust anchors, administered independently from your VCS.
   - **Anything else** (Vault, static S3, an internal CA-served endpoint) is not wired into the updater: the resolver chain is built from `update.key_source` (`embedded`, `external` over WKD, or `both`). A tool needing another source asks for it as a `props.Tool.Signing` field.
4. **Store** the private half in a KMS (AWS/GCP/Azure), Vault Transit, or a hardware token. GitHub encrypted secrets are a last resort. See the spec's Key Management section.

### Diagnosing live updates from logs

Every `gtb update` (or your tool's equivalent) emits structured log lines that name the concrete resolver used. The first is at debug level, because the updater is built on every invocation and the line would otherwise appear under `version` and `--help` too, so run with `--debug` to see it:

```
DEBUG update signature verification configured resolver=composite[embedded,wkd:openpgpkey.<yourdomain>]
INFO signature verified resolver=composite[embedded,wkd:openpgpkey.<yourdomain>]
```

The `resolver=` value is the most useful single field for support triage. `composite[embedded,wkd:…]` means both trust anchors were consulted and agreed; `embedded` or `wkd:…` alone means only one anchor was consulted (cryptographically sound but lower defence-in-depth). Full interpretation table (including failure-side log shapes for active-tampering signals) lives in the [Signature Verification component reference][svdocs].

[svdocs]: ../explanation/components/setup/signature-verification.md#interpreting-verifier-log-output

### Custom resolvers (third-party key source)

The updater builds its resolver chain itself, from the tool's embedded keys
(`props.Tool.Signing.EmbeddedKeys`) and the `update.key_source` family, through
`verify.BuildKeyResolver`. There is no hook for a tool to hand it a resolver of
its own: the option that did that was a test seam in practice and was removed
(spec 0198 D4). A tool that needs a further key source (Vault, an internal
endpoint) asks for it as a `props.Tool.Signing` field, so that the same rules
below apply to it as to the built-in sources:

- Return a `*TrustSet` containing only keys that passed the minimum-strength policy.
- Honour the context's deadline and cancellation.
- Cap response bodies at `verify.MaxWKDResponseSize` (64 KiB) or an equivalent bound.
- Not leak private material anywhere.

### Key rotation

The trust set is a *set*, not a single key. During a rotation window, ship releases signed by both the old and new key; the verifier accepts either. Once all supported versions of the tool include the new key in their trust set, the old key can stop signing. Keep its public half in the embedded `trustkeys` directory for as long as anything signed by it should still verify, and never edit a WKD entry a shipped binary pins: the verifier requires the embedded set and the WKD set for its compiled-in identity to agree exactly, so a new trust set gets a new WKD identity and the old entry stays frozen (see infra spec 0012 D2 for the 2026 rotation that established this).

!!! warning "Not in a release yet"
    Don't embed a rotation authority key in a release yet. That is the minisign
    key in `internal/trustkeys/rotation/`. The OpenPGP key in
    `internal/trustkeys/authority/` isn't affected.

For emergency rotation (compromise of the primary signing key), the design reserves a second "rotation-authority" key whose private half is stored offline. It authorises a change to the trust set and never signs a release. It is a minisign key, listed in `props.Tool.Signing.RotationAuthorityKeys`, which the release verifier never reads, so a release it signs is refused. An update applies the rotation manifest a release carries (see [Signature Verification](../explanation/components/setup/signature-verification.md#emergency-rotation-the-rotation-manifest)). [Generate the rotation-authority key](generate-rotation-key.md) creates the key, and sigillum's `keys rotate` (v0.6.0 and later) issues a manifest, following [Issue a rotation manifest](https://sigillum.phpboyscout.uk/how-to/issue-a-rotation-manifest/).

---

## Testing

Run the checksum tests:

```bash
go test ./pkg/setup/ -run "TestVerifyChecksum|TestVerifyAssetChecksum|TestFindChecksumsAsset"
```

…and the manifest fuzzer:

```bash
go test ./pkg/setup/ -run "^$" -fuzz=FuzzParseChecksumManifest -fuzztime=30s
```

## Related

- [Setup Package Reference](../explanation/components/setup/index.md): `VerifyChecksumFromManifest`, `VerifyChecksumFromManifestReader`, and the updater options.
- [VCS Release Providers](https://forge.go.phpboyscout.uk/reference/providers/): the `ChecksumProvider` optional interface and per-provider behaviour.
- [Sign a release artefact](https://sigillum.phpboyscout.uk/how-to/sign-a-release-artefact/): producing the signature with sigillum.
- [Custom Release Source](custom-release-source.md): implementing a custom `release.Provider` (and optionally `release.ChecksumProvider`) for a proprietary release backend.
- [Credential Storage Hardening Spec](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0054-credential-storage-hardening): the related defence-in-depth spec that covers credential storage during update and setup.
- [Remote Update Integrity Spec](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0056-remote-update-checksum-verification): the full design.
