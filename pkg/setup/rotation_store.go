package setup

import (
	"context"
	"encoding/hex"
	"encoding/json"
	iofs "io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
	trust "gitlab.com/phpboyscout/go/signing-trust"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// rotationStoreFilename is the applied rotation record, beside the trust store
// in the tool's config directory (spec 0101 D11).
const rotationStoreFilename = "rotation.json"

// PluginRotationStoreFilename is the applied plugin revocation list, kept apart
// from the release record so neither can drop the other's revokes
// (go-tool-base spec 0223 D65).
const PluginRotationStoreFilename = "plugin-rotation.json"

// ErrRotationStoreCorrupt is a rotation record that cannot be read, holds a key
// that does not parse or a revoke that is not a fingerprint, or holds keys at
// epoch 0, which signing-trust ignores. It is never treated as empty, because
// the empty record forgets every revoke.
var ErrRotationStoreCorrupt = errors.NewSentinel("gtb.setup.rotation_store_corrupt",
	"the rotation record cannot be read, or holds keys that cannot apply")

// ErrRotationRecordNotKept is a config directory the applied rotation record
// cannot be kept in, so a key a manifest revoked is trusted again when a release carries no manifest.
var ErrRotationRecordNotKept = errors.NewSentinel("gtb.setup.rotation_record_not_kept",
	"the rotation record is not kept")

// rotationStoreMu serialises every file store's read-compare-write, since two
// updaters in one process each build their own store over the same file. It
// does not reach another process.
var rotationStoreMu sync.Mutex

// CanKeepRotationRecord reports why the updater cannot keep or read tool's
// applied rotation record, or nil when it can.
func CanKeepRotationRecord(fs afero.Fs, tool props.Tool) error {
	return canKeepRotationRecordIn(fs, ConfigDir(tool))
}

func canKeepRotationRecordIn(fs afero.Fs, dir string) error {
	if dir == "" {
		return errors.WithHint(errors.Wrap(ErrRotationRecordNotKept, "the config directory cannot be resolved"),
			"Set HOME to a directory that exists.")
	}

	if DirInCheckout(fs, dir) {
		return errors.WithHint(errors.Wrapf(ErrRotationRecordNotKept, "%s is inside a git checkout", dir),
			"A record there could have come from the repository. Keep the config directory outside any git checkout.")
	}

	return nil
}

// newRotationStore is the record kept in dir. A directory that cannot keep one
// gets a store held in memory: a manifest still applies for the run, and
// nothing a repository could have written is read (go-tool-base#179).
func newRotationStore(fs afero.Fs, dir string) trust.RotationStore {
	return newRotationStoreFile(fs, dir, rotationStoreFilename)
}

// PluginRotationStore is the applied plugin revocation list kept in dir, the
// plugin host's user directory. It keeps the release record's guarantees: the
// epoch never moves back and a revoke is never dropped.
func PluginRotationStore(fs afero.Fs, dir string) trust.RotationStore {
	return newRotationStoreFile(fs, dir, PluginRotationStoreFilename)
}

func newRotationStoreFile(fs afero.Fs, dir, filename string) trust.RotationStore {
	if canKeepRotationRecordIn(fs, dir) != nil {
		return trust.NewMemoryRotationStore()
	}

	return &fileRotationStore{fs: fs, path: filepath.Join(dir, filename)}
}

// CheckRotationRecord loads the applied rotation record the updater would load
// for tool and applies it to the tool's embedded keys, so doctor reports a
// record an update would refuse. A tool with no embedded keys has only the
// load checked, because its trust set comes over the network.
func CheckRotationRecord(ctx context.Context, fs afero.Fs, tool props.Tool) error {
	store := newRotationStore(fs, ConfigDir(tool))
	if _, err := store.Load(ctx); err != nil {
		return err
	}

	if len(tool.Signing.EmbeddedKeys) == 0 || len(tool.Signing.RotationAuthorityKeys) == 0 {
		return nil
	}

	anchorOnly, err := anchorOnlyFingerprints(tool.Signing.AnchorOnlyKeys)
	if err != nil {
		return err
	}

	embedded, err := verify.BuildKeyResolver(verify.KeyResolverConfig{KeySource: "embedded", AnchorOnlyFingerprints: anchorOnly},
		slices.Concat(tool.Signing.EmbeddedKeys, tool.Signing.AnchorOnlyKeys)...)
	if err != nil {
		return err
	}

	rotating, err := trust.NewResolver(embedded, trust.Config{AuthorityKeys: tool.Signing.RotationAuthorityKeys, Store: store})
	if err != nil {
		return err
	}

	_, err = rotating.Resolve(ctx)

	return err
}

type fileRotationStore struct {
	fs   afero.Fs
	path string
}

func (s *fileRotationStore) Load(context.Context) (trust.RotationRecord, error) {
	rotationStoreMu.Lock()
	defer rotationStoreMu.Unlock()

	return s.read()
}

// Save refuses a lower epoch, other keys at the stored epoch, and a record
// lacking a revoke it holds, because revocation is permanent (spec 0101 D20)
// and ApplyRotation does not serialise Load and Save. For the same reason it
// keeps every revoke date it holds over the record's (D11). The record is written to
// a temporary file and renamed over the old one, so a crash leaves one record
// or the other.
func (s *fileRotationStore) Save(_ context.Context, rec trust.RotationRecord) error {
	rotationStoreMu.Lock()
	defer rotationStoreMu.Unlock()

	stored, err := s.read()
	if err != nil {
		return err
	}

	if rec.Epoch < stored.Epoch {
		return errors.Wrapf(trust.ErrRotationReplayed, "epoch %d, stored epoch is %d", rec.Epoch, stored.Epoch)
	}

	if rec.Epoch == stored.Epoch && !sameRotationKeys(rec, stored) {
		return errors.Wrapf(trust.ErrRotationRefused, "epoch %d is already stored with different keys", rec.Epoch)
	}

	if dropped := droppedRevokes(stored, rec); len(dropped) > 0 {
		return errors.Wrapf(trust.ErrRotationRefused, "epoch %d drops the stored revoke of %s", rec.Epoch, strings.Join(dropped, ", "))
	}

	rec.RevokedSince = keepStoredRevokeDates(stored.RevokedSince, rec.RevokedSince)

	data, err := json.Marshal(rec)
	if err != nil {
		return errors.Wrap(err, "encoding the rotation record")
	}

	if err := s.fs.MkdirAll(filepath.Dir(s.path), dirPermTrust); err != nil {
		return errors.Wrap(err, "creating the config directory for the rotation record")
	}

	tmp := s.path + ".tmp"
	if err := afero.WriteFile(s.fs, tmp, data, filePermTrust); err != nil {
		return errors.Wrap(err, "writing the rotation record")
	}

	return errors.Wrap(s.fs.Rename(tmp, s.path), "replacing the rotation record")
}

func (s *fileRotationStore) read() (trust.RotationRecord, error) {
	data, err := afero.ReadFile(s.fs, s.path)
	if errors.Is(err, iofs.ErrNotExist) {
		return trust.RotationRecord{}, nil
	}

	if err != nil {
		return trust.RotationRecord{}, s.corrupt(err)
	}

	var rec trust.RotationRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return trust.RotationRecord{}, s.corrupt(err)
	}

	if err := checkRecord(rec); err != nil {
		return trust.RotationRecord{}, s.corrupt(err)
	}

	return rec, nil
}

// checkRecord refuses a record signing-trust would fail on or ignore at resolve
// time, where the failure would read as an ordinary resolver error and be gated
// by require_signature.
func checkRecord(rec trust.RotationRecord) error {
	for i, key := range rec.Added {
		if _, err := verify.LoadTrustSet([]byte(key)); err != nil {
			return errors.Wrapf(err, "stored rotation key #%d", i)
		}
	}

	if rec.Epoch == 0 && (len(rec.Added) > 0 || len(rec.Revoked) > 0) {
		return errors.New("keys stored at epoch 0, which no manifest applies")
	}

	for _, fp := range rec.Revoked {
		if !isFingerprint(fp) {
			return errors.Newf("stored revoke %q is not a %d-character hex fingerprint", fp, fingerprintHexLen)
		}
	}

	return nil
}

func (s *fileRotationStore) corrupt(cause error) error {
	return errors.WithHintf(errors.Wrapf(ErrRotationStoreCorrupt, "%s: %v", s.path, cause),
		"Fix or delete %s and run update again. Until the next release that carries a rotation manifest, "+
			"the keys it revoked are trusted again, so ask the tool's maintainers first.", s.path)
}

// droppedRevokes lists the stored revokes that rec leaves out.
func droppedRevokes(stored, rec trust.RotationRecord) []string {
	kept := make(map[string]bool, len(rec.Revoked))
	for _, fp := range rec.Revoked {
		kept[normalFingerprint(fp)] = true
	}

	var dropped []string

	for _, fp := range stored.Revoked {
		if !kept[normalFingerprint(fp)] {
			dropped = append(dropped, fp)
		}
	}

	return dropped
}

// fingerprintHexLen is a v4 OpenPGP fingerprint's length in hex, which
// go/signing-trust requires of every stored revoke.
const fingerprintHexLen = 40

func isFingerprint(fp string) bool {
	normal := normalFingerprint(fp)
	_, err := hex.DecodeString(normal)

	return err == nil && len(normal) == fingerprintHexLen
}

// normalFingerprint ignores case and spaces, as go/signing-trust's
// RotationStore contract does.
func normalFingerprint(fp string) string {
	return strings.ToUpper(strings.ReplaceAll(fp, " ", ""))
}

func sameRotationKeys(a, b trust.RotationRecord) bool {
	return sameSet(a.Added, b.Added) && sameSet(a.Revoked, b.Revoked)
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)

	return slices.Equal(a, b)
}

func keepStoredRevokeDates(stored, incoming map[string]time.Time) map[string]time.Time {
	if len(stored) == 0 {
		return incoming
	}

	merged := maps.Clone(incoming)
	if merged == nil {
		merged = make(map[string]time.Time, len(stored))
	}

	maps.Copy(merged, stored)

	return merged
}
