package pluginhost

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sync"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
	minisign "gitlab.com/phpboyscout/go/signing-minisign"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// revocationRecordFile is every plugin revoke the tool has learned from lists
// authority signed, in its user directory. Each authority key has a record of
// its own (spec 0223 D82), named by the key ID as sigillum prints it.
func revocationRecordFile(authority string) (string, error) {
	key, err := minisign.ParsePublicKey(authority)
	if err != nil {
		return "", errors.Wrap(err, "reading the plugin revocation authority")
	}

	return fmt.Sprintf("plugin-revocations-%X.json", key.KeyID), nil
}

const maxRevocationRecordSize = 16 << 20

// ErrRevocationRecord is a revocation record that cannot be read. No plugin
// runs while it is there.
var ErrRevocationRecord = errors.NewSentinel("gtb.pluginhost.revocation_record", "the plugin revocation record cannot be read")

// runStores holds one store for each tool, directory and authority, because one run
// builds several hosts and a revoke any of them learns applies to them all.
var runStores = struct {
	sync.Mutex

	byKey map[runStoreKey]*runStore
}{byKey: map[runStoreKey]*runStore{}}

type runStoreKey struct{ tool, dir, authority string }

func revocationStore(tool, dir, authority string, logger *slog.Logger) revocation.Store {
	runStores.Lock()
	defer runStores.Unlock()

	key := runStoreKey{tool: tool, dir: dir, authority: authority}
	if runStores.byKey[key] == nil {
		runStores.byKey[key] = &runStore{Store: newRevocationStore(dir, authority, logger)}
	}

	return runStores.byKey[key]
}

// newRevocationStore keeps the record in dir. It keeps it only in memory
// without a readable authority, which could have learned nothing, or when dir is
// inside a git checkout, whose repository could have supplied the file.
func newRevocationStore(dir, authority string, logger *slog.Logger) revocation.Store {
	file, err := revocationRecordFile(authority)
	if err != nil || dir == "" || setup.DirInCheckout(afero.NewOsFs(), dir) {
		return revocation.NewMemoryStore()
	}

	return &fileRevocationStore{path: filepath.Join(dir, file), logger: logger}
}

// runStore remembers what this run learned, so a failed save loses nothing
// before the run ends.
type runStore struct {
	revocation.Store

	mu      sync.Mutex
	learned revocation.Record
}

func (s *runStore) Load(ctx context.Context) (revocation.Record, error) {
	stored, err := s.Store.Load(ctx)
	if err != nil {
		return revocation.Record{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, _ := stored.Union(s.learned)

	return record, nil
}

func (s *runStore) Add(ctx context.Context, revokes revocation.Record) (revocation.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.learned, _ = s.learned.Union(revokes)
	stored, err := s.Store.Add(ctx, s.learned)
	record, _ := stored.Union(s.learned)

	return record, err
}

type fileRevocationStore struct {
	path   string
	logger *slog.Logger
}

func (s *fileRevocationStore) Load(context.Context) (revocation.Record, error) {
	data, err := readBounded(s.path, maxRevocationRecordSize)
	if errors.Is(err, fs.ErrNotExist) {
		return revocation.Record{}, nil
	}

	if err != nil {
		return revocation.Record{}, s.unreadable(err)
	}

	record, dropped, err := revocation.DecodeRecord(data)
	if err != nil {
		return revocation.Record{}, s.unreadable(err)
	}

	if dropped > 0 {
		s.logger.Warn("damaged signed lists in the plugin revocation record were dropped; every revoke is kept",
			slog.String("file", s.path), slog.Int("dropped", dropped))
	}

	return record, nil
}

func (s *fileRevocationStore) unreadable(err error) error {
	return errors.WithHintf(errors.Wrapf(errors.Join(ErrRevocationRecord, err), "%s", s.path),
		"Restore %s from a backup if you have one. Deleting it lets plugins run again, "+
			"and forgets every revoke until a list brings it back.", s.path)
}

func (s *fileRevocationStore) Add(ctx context.Context, revokes revocation.Record) (revocation.Record, error) {
	if err := makeTrustDir(filepath.Dir(s.path), userDirPerm); err != nil {
		return s.merged(ctx, revokes, err)
	}

	unlock, err := lockFile(s.path+".lock", userFilePerm)
	if err != nil {
		return s.merged(ctx, revokes, errors.Wrapf(err, "locking %s", s.path))
	}
	defer unlock()

	stored, err := s.Load(ctx)
	if err != nil {
		return revokes, err
	}

	record, changed := stored.Union(revokes)
	if !changed {
		return record, nil
	}

	data, err := revocation.EncodeRecord(record)
	if err != nil {
		return record, errors.Wrap(err, "encoding the plugin revocation record")
	}

	return record, replaceFile(s.path, data, userFilePerm)
}

// merged is what Add returns when it could not lock the record: the revokes
// with whatever is stored, and why nothing was saved.
func (s *fileRevocationStore) merged(ctx context.Context, revokes revocation.Record, cause error) (revocation.Record, error) {
	stored, err := s.Load(ctx)
	if err != nil {
		return revokes, errors.Join(cause, err)
	}

	record, _ := stored.Union(revokes)

	return record, cause
}
