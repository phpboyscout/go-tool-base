package generator

import (
	"os"
	"slices"
	"sync"
	"time"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// ErrOutsideGate is a write or delete that did not go through projectFiles. It
// is a fault in gtb, not in the project.
var ErrOutsideGate = errors.NewSentinel("gtb.generator.outside_gate", "gtb tried to change a project file without checking whose it is")

// refusedWrites holds the attempts of every generator in the process, because
// a caller may log the error and carry on. The package's tests fail on any.
var refusedWrites writeLog

type writeLog struct {
	mu       sync.Mutex
	attempts []string
}

func (l *writeLog) add(attempt string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.attempts = append(l.attempts, attempt)
}

func (l *writeLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return slices.Clone(l.attempts)
}

// readOnlyFS is the filesystem as the generator holds it (spec 0234 D11): it
// reads, and refuses to write. Writers ask for writable by name.
type readOnlyFS struct {
	afero.Fs

	log *writeLog
}

func readOnly(fs afero.Fs, log *writeLog) afero.Fs {
	if _, already := fs.(*readOnlyFS); already || fs == nil {
		return fs
	}

	return &readOnlyFS{Fs: fs, log: log}
}

// readOnlyProps copies p, so the caller's own filesystem stays as it was.
func readOnlyProps(p *props.Props) *props.Props {
	if p == nil {
		return nil
	}

	own := *p
	own.FS = readOnly(p.FS, &refusedWrites)

	return &own
}

// writable is the filesystem under the read-only one. Only the gate and the
// writers named in internal/repopolicy may call it.
func (g *Generator) writable() afero.Fs { return withoutGuard(g.props.FS) }

func withoutGuard(fs afero.Fs) afero.Fs {
	if guarded, ok := fs.(*readOnlyFS); ok {
		return guarded.Fs
	}

	return fs
}

// onDisk reports a run on the real filesystem, where other programs can see
// the project.
func (g *Generator) onDisk() bool {
	_, ok := g.writable().(*afero.OsFs)

	return ok
}

// swapFS reads and writes through fs until the returned func is called.
func (g *Generator) swapFS(fs afero.Fs) (restore func()) {
	held := g.props.FS
	g.props.FS = readOnly(fs, &refusedWrites)

	return func() { g.props.FS = held }
}

func (f *readOnlyFS) refuse(operation, path string) error {
	f.log.add(operation + " " + path)

	return errors.Wrapf(ErrOutsideGate, "%s %s", operation, path)
}

func (f *readOnlyFS) Create(name string) (afero.File, error) {
	return nil, f.refuse("create", name)
}

func (f *readOnlyFS) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_APPEND|os.O_CREATE|os.O_TRUNC) != 0 {
		return nil, f.refuse("open for writing", name)
	}

	return f.Fs.OpenFile(name, flag, perm)
}

func (f *readOnlyFS) Mkdir(name string, _ os.FileMode) error { return f.refuse("mkdir", name) }

func (f *readOnlyFS) MkdirAll(path string, _ os.FileMode) error { return f.refuse("mkdir", path) }

func (f *readOnlyFS) Remove(name string) error { return f.refuse("remove", name) }

func (f *readOnlyFS) RemoveAll(path string) error { return f.refuse("remove", path) }

func (f *readOnlyFS) Rename(oldname, _ string) error { return f.refuse("rename", oldname) }

func (f *readOnlyFS) Chmod(name string, _ os.FileMode) error { return f.refuse("chmod", name) }

func (f *readOnlyFS) Chown(name string, _, _ int) error { return f.refuse("chown", name) }

func (f *readOnlyFS) Chtimes(name string, _, _ time.Time) error { return f.refuse("chtimes", name) }

func (f *readOnlyFS) SymlinkIfPossible(_, newname string) error {
	return f.refuse("symlink", newname)
}

func (f *readOnlyFS) LstatIfPossible(name string) (os.FileInfo, bool, error) {
	if lstater, ok := f.Fs.(afero.Lstater); ok {
		return lstater.LstatIfPossible(name)
	}

	info, err := f.Stat(name)

	return info, false, err
}

func (f *readOnlyFS) ReadlinkIfPossible(name string) (string, error) {
	if reader, ok := f.Fs.(afero.LinkReader); ok {
		return reader.ReadlinkIfPossible(name)
	}

	return "", &os.PathError{Op: "readlink", Path: name, Err: afero.ErrNoReadlink}
}
