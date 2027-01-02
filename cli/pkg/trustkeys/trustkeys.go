// Package trustkeys exposes the public keys embedded in the gtb binary
// for self-update signature verification (Phase 2 of the
// remote-update-checksum-verification spec).
//
// To embed a release public key, drop its ASCII-armored form into
// internal/trustkeys/keys/<name>.asc. Every *.asc file in that directory
// is embedded at build time and surfaced to the SelfUpdater via
// props.Tool.Signing.EmbeddedKeys (wired in internal/cmd/root).
//
// The directory ships with the active release public key(s) under
// keys/*.asc alongside a .gitkeep placeholder. When no *.asc file is
// present Keys returns nil, which leaves the embedded trust anchor unset
// and keeps signature verification dormant
// (props.Tool.Signing.RequireSignature is unset) until a key is added and the
// rollout turns it on. See docs/development/phase2-signing-prep.md.
package trustkeys

import (
	"embed"
	"io/fs"
	"path"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// keyFS embeds the keys directory. `all:` is required so the directory
// matches even when it contains only a dotfile (.gitkeep); without an
// embeddable entry the //go:embed directive would fail to compile.
//
//go:embed all:keys
var keyFS embed.FS

// authorityFS holds keys that anchor trust but must never sign a release.
// They live outside keys/ so Keys cannot return them.
//
//go:embed authority/*.asc
var authorityFS embed.FS

// rotationFS holds the minisign keys that may sign a key-rotation manifest.
// It ships with only a .gitkeep until a key is minted (spec 0101 D19).
//
//go:embed all:rotation
var rotationFS embed.FS

// Keys returns every embedded ASCII-armored public key (the contents of
// internal/trustkeys/keys/*.asc). It returns nil when no key files are
// present, which leaves the embedded trust anchor unset.
//
// A walk or read failure over the embedded filesystem is a build-time
// corruption of the binary's trust anchors, not a recoverable runtime
// condition. Keys then returns nil and records the error with
// [props.RefuseStart], so the tool never starts with a partial or empty trust
// set. A caller that isn't the tool itself checks [props.StartRefusal]
// afterwards, or uses [KeysE].
func Keys() [][]byte {
	return orRefuse(keysFromFS(keyFS, "keys"))
}

// KeysE is the error-returning form of [Keys]. It propagates any error
// encountered while walking or reading the embedded keys directory rather
// than swallowing it, so trust-anchor corruption fails loud at the call
// site instead of degrading silently to an empty (verification-open) set.
func KeysE() ([][]byte, error) {
	return keysFromFS(keyFS, "keys")
}

// AuthorityKeys returns the embedded rotation-authority public keys, for
// props.Tool.Signing.AnchorOnlyKeys. Like Keys, it returns nil and
// refuses the start if the embedded store cannot be read.
func AuthorityKeys() [][]byte {
	return orRefuse(keysFromFS(authorityFS, "authority"))
}

// RotationAuthorityKeys returns the embedded minisign public keys (the
// contents of rotation/*.pub) that may sign a key-rotation manifest, for
// props.Tool.Signing.RotationAuthorityKeys. Like Keys, it returns nil and
// refuses the start if the embedded store cannot be read.
func RotationAuthorityKeys() []string {
	return orRefuse(rotationKeysFromFS(rotationFS))
}

func orRefuse[T any](keys []T, err error) []T {
	if err != nil {
		props.RefuseStart(err)

		return nil
	}

	return keys
}

// rotationKeysFromFS reads rotation/*.pub at the top level only, so a retired
// key moved into a subdirectory stops being trusted. Each key comes through
// as written: a malformed one is the updater's to refuse, loudly, and
// dropping it here would turn rotation off without a word.
func rotationKeysFromFS(fsys fs.FS) ([]string, error) {
	// Not fs.Glob, which hides a directory it cannot read.
	files, err := fs.ReadDir(fsys, "rotation")
	if err != nil {
		return nil, errors.Wrap(err, "listing embedded rotation authority keys")
	}

	keys := make([]string, 0, len(files))

	for _, f := range files {
		if f.IsDir() || path.Ext(f.Name()) != ".pub" {
			continue
		}

		name := path.Join("rotation", f.Name())

		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, errors.Wrapf(err, "reading embedded rotation authority key %s", name)
		}

		keys = append(keys, string(b))
	}

	return keys, nil
}

// keysFromFS walks root in fsys, collecting every *.asc file's contents.
// It propagates the first walk or read error rather than swallowing it,
// so a corrupt trust-anchor store fails loud. Factored out of KeysE so the
// error path is unit-testable with a fault-injecting fs.FS.
func keysFromFS(fsys fs.FS, root string) ([][]byte, error) {
	var out [][]byte

	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			return nil
		}

		if path.Ext(p) != ".asc" {
			return nil
		}

		b, readErr := fs.ReadFile(fsys, p)
		if readErr != nil {
			return readErr
		}

		out = append(out, b)

		return nil
	})
	if err != nil {
		return nil, errors.Wrap(err, "walking embedded trust-key directory")
	}

	return out, nil
}
