---
title: "openpgpkey"
description: "OpenPGP packet assembly from a `crypto.Signer`: the primitive that wraps an HSM/KMS-held RSA key as an ASCII-armored OpenPGP public key. Now a standalone module."
date: 2026-06-08
tags: [components, openpgp, signing, kms, rsa]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# `openpgpkey`

!!! info "Extracted into the signing-openpgp module"
    This package was extracted from go-tool-base. It now lives in the
    standalone, independently-versioned **signing-openpgp** module at
    **`gitlab.com/phpboyscout/go/signing-openpgp/openpgpkey`**. The copy in
    `go/signing` is deprecated and will be removed.

    - **API reference:** [pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/openpgpkey](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/openpgpkey)
    - **Module documentation:** [signing.go.phpboyscout.uk](https://signing.go.phpboyscout.uk)

    The change is relevant to anyone writing Go against the package.

## How sigillum uses it

Mints an ASCII-armored OpenPGP public key from any `crypto.Signer` whose
`Public()` returns `*rsa.PublicKey`, so an opaque HSM-backed signer (AWS KMS,
GCP KMS, YubiKey) works without the private key ever leaving the HSM. In
the [sigillum](https://sigillum.phpboyscout.uk) binary it backs `sigillum keys mint`, `sigillum keys generate` (RSA path),
`sigillum keys wkd` (Web Key Directory tree generation), and the `DetachSign` half
of `sigillum sign` (the per-release `checksums.txt` → `checksums.txt.sig` step).
The full API reference, algorithm/version details, reproducibility notes, and
worked examples live in the
[signing module documentation](https://signing.go.phpboyscout.uk) and on
[pkg.go.dev](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/openpgpkey).

For the operator-facing recipes, see:

- [How-to: mint a signing key](../../how-to/mint-signing-key.md)
- [How-to: sign release artefacts](https://sigillum.phpboyscout.uk/how-to/sign-a-release-artefact/)
- [How-to: publish via WKD](../../how-to/publish-wkd.md)

## Related

- [Release-binary signing concept](../concepts/release-binary-signing.md): the big-picture story
- [`signing`](signing.md): the backend registry that drives
  `sigillum keys mint`
