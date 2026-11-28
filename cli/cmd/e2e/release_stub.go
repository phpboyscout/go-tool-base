package main

import (
	"bytes"
	"fmt"
	"os"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"gitlab.com/phpboyscout/go/forge"
	forgetest "gitlab.com/phpboyscout/go/forge/test"
	signingdefaults "gitlab.com/phpboyscout/go/signing/verify" //nolint:staticcheck // the signing defaults stay on this path until #268 gives them a home

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	pkgversion "gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// releaseScenarioEnv selects which in-memory release scenario the e2e binary
// exposes to the self-update subsystem. When set, applyReleaseStub injects a
// stub release source (go/forge/test) onto the tool and pins a
// deterministic current version, so `gtb update` scenarios run hermetically
// (no network). BDD scenarios set it via the "I set environment variable" step.
const releaseScenarioEnv = "GTB_E2E_RELEASE_SCENARIO"

const (
	stubCurrentVersion   = "v1.0.0"
	stubNewerVersion     = "v1.1.0"
	stubOlderVersion     = "v0.9.0"
	stubMissingTag       = "v9.9.9"
	stubNewBinaryContent = "new-binary"
)

// staticChannelEnv names a static release channel's base URL (spec 0203).
// When set, the tool's release source becomes that channel: the BDD steps
// start a local server holding the scenario's pointer and manifests and pass
// its URL here, so the static branch of the updater runs end to end with no
// network and no forge.
const staticChannelEnv = "GTB_E2E_STATIC_CHANNEL"

// forgeChannelEnv names a local server answering as the forge forgeTypeEnv
// names, so an update runs through that forge's real provider.
const (
	forgeChannelEnv = "GTB_E2E_FORGE_CHANNEL"
	forgeTypeEnv    = "GTB_E2E_FORGE_TYPE"
)

// staticReleaseKeyEnv and staticAuthorityEnv carry the armored release key
// this binary trusts and the minisign rotation authority, as a shipped binary
// embeds them. The rotation scenarios set both, so an update verifies
// signatures and applies a rotation manifest (spec 0101).
const (
	staticReleaseKeyEnv = "GTB_E2E_STATIC_RELEASE_KEY"
	staticAuthorityEnv  = "GTB_E2E_STATIC_ROTATION_AUTHORITY"
)

// exitBrokenScenario is the exit code for scenario variables that disagree.
const exitBrokenScenario = 2

// applyReleaseStub wires a hermetic release source onto the tool when one of
// the scenario variables is set, pinning a deterministic current version so
// update scenarios run without a network: an in-memory forge double for
// releaseScenarioEnv, the static channel at staticChannelEnv or the forge at
// forgeChannelEnv otherwise. It is a no-op when none is set, leaving the
// configured GitLab source in place.
func applyReleaseStub(p *props.Props) {
	if base := os.Getenv(staticChannelEnv); base != "" {
		applyReleaseChannel(p, props.ReleaseSource{Type: props.ReleaseSourceStatic, BaseURL: base})

		return
	}

	if host := os.Getenv(forgeChannelEnv); host != "" {
		applyReleaseChannel(p, props.ReleaseSource{Type: os.Getenv(forgeTypeEnv), Host: host, Owner: "acme", Repo: "gtb"})

		return
	}

	scenario := os.Getenv(releaseScenarioEnv)
	if scenario == "" {
		return
	}

	if scenario == "unsigned" {
		// This binary leaves the default off. A shipped one sets it (cli/pkg/cmd/root/signing.go).
		signingdefaults.DefaultRequireSignature = true
	}

	provider, keys := buildReleaseScenario(scenario, p.Tool.Name)
	p.Tool.ReleaseProvider = provider

	if len(keys) > 0 {
		p.Tool.Signing.EmbeddedKeys = keys
	}

	p.Version = pkgversion.NewInfo(stubCurrentVersion, "", "")
}

func applyReleaseChannel(p *props.Props, source props.ReleaseSource) {
	p.Tool.ReleaseSource = source
	p.Version = pkgversion.NewInfo(stubCurrentVersion, "", "")
	applyStaticTrust(p, os.Getenv(staticReleaseKeyEnv), os.Getenv(staticAuthorityEnv))
}

// buildReleaseScenario maps a scenario name to a stub provider and, where the
// scenario exercises signature verification, the embedded trust key the bad
// signature is checked against. The mismatch/bad-signature scenarios abort
// before any binary swap, so they are safe to run against the shared e2e binary.
func buildReleaseScenario(scenario, toolName string) (forge.Provider, [][]byte) {
	switch scenario {
	case "already-latest":
		// Latest equals the pinned current version → update is a no-op.
		return forgetest.New(forgetest.WithRelease(stubCurrentVersion)), nil

	case "stale-latest":
		// The release source reports a "latest" OLDER than the pinned current
		// version (a stale or rolled-back listing). The downgrade guard
		// refuses before any download, so the release needs no assets.
		return forgetest.New(forgetest.WithRelease(stubOlderVersion)), nil

	case "not-found":
		// `update --version <stubMissingTag>` resolves to a missing tag.
		return forgetest.New(
			forgetest.WithRelease(stubCurrentVersion),
			forgetest.WithMissingTag(stubMissingTag),
		), nil

	case "newer-available":
		// A newer release with no assets: enough for the pre-run check to see
		// an update, and any download fails before a binary swap (spec 0208).
		return forgetest.New(forgetest.WithRelease(stubNewerVersion)), nil

	case "bad-checksum":
		// A newer release whose checksums manifest hashes a different payload
		// than the served asset → checksum mismatch aborts before extract.
		asset := forgetest.TarGzAsset(toolName, toolName, stubNewBinaryContent)

		return forgetest.New(forgetest.WithRelease(stubNewerVersion,
			asset, forgetest.ChecksumsAsset(true, asset))), nil

	case "bad-signature":
		// A newer release with a good checksums manifest but a detached
		// signature over different bytes → signature verification aborts
		// before extract. The embedded trust key is the one the bad signature
		// is (unsuccessfully) checked against.
		entity := mustStubEntity()
		asset := forgetest.TarGzAsset(toolName, toolName, stubNewBinaryContent)
		manifest := forgetest.Manifest(false, asset)

		provider := forgetest.New(forgetest.WithRelease(stubNewerVersion,
			asset,
			forgetest.Asset{Name: "checksums.txt", Body: manifest},
			forgetest.SignatureAsset(entity, manifest, true),
		))

		return provider, [][]byte{armoredPublicKey(entity)}

	case "unsigned":
		// A newer release with a good checksums manifest and no signature →
		// the signature requirement aborts before extract.
		asset := forgetest.TarGzAsset(toolName, toolName, stubNewBinaryContent)

		return forgetest.New(forgetest.WithRelease(stubNewerVersion,
			asset, forgetest.ChecksumsAsset(false, asset))), [][]byte{armoredPublicKey(mustStubEntity())}

	default:
		// "unreachable" and any unknown scenario: a source with no releases
		// makes GetLatestRelease fail. The version-command offline scenarios
		// rely on this to prove degraded (default) versus hard (--check)
		// semantics without a network; for `update` it surfaces as a clear
		// non-zero error.
		return forgetest.New(), nil
	}
}

// mustStubEntity generates an ephemeral Ed25519 signing entity that satisfies
// the trust-set strength policy (Ed25519/Curve25519 is accepted), so the
// bad-signature scenario reaches signature verification rather than failing on
// a weak embedded key.
func mustStubEntity() *openpgp.Entity {
	entity, err := openpgp.NewEntity("gtb-e2e", "release stub", "e2e@example.org", &packet.Config{
		Algorithm: packet.PubKeyAlgoEdDSA,
		Curve:     packet.Curve25519,
	})
	if err != nil {
		panic("e2e release stub: generate signing entity: " + err.Error())
	}

	return entity
}

// armoredPublicKey serialises an entity's public key as ASCII-armored bytes
// suitable for props.Tool.Signing.EmbeddedKeys.
func armoredPublicKey(entity *openpgp.Entity) []byte {
	var buf bytes.Buffer

	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		panic("e2e release stub: armor encode: " + err.Error())
	}

	if err := entity.Serialize(w); err != nil {
		panic("e2e release stub: serialize public key: " + err.Error())
	}

	if err := w.Close(); err != nil {
		panic("e2e release stub: close armor: " + err.Error())
	}

	return buf.Bytes()
}

// applyStaticTrust embeds the keys and requires a signature, as a shipped
// binary does. One key without the other is a broken scenario, so the binary
// stops rather than updating with half its trust.
func applyStaticTrust(p *props.Props, releaseKey, authority string) {
	if releaseKey == "" && authority == "" {
		return
	}

	if releaseKey == "" || authority == "" {
		_, _ = fmt.Fprintln(os.Stderr, staticReleaseKeyEnv+" and "+staticAuthorityEnv+" are set together")

		os.Exit(exitBrokenScenario)
	}

	signingdefaults.DefaultRequireSignature = true
	p.Tool.Signing.EmbeddedKeys = [][]byte{[]byte(releaseKey)}
	p.Tool.Signing.RotationAuthorityKeys = []string{authority}
}
