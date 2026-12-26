package gomod

import (
	"os"
	"path/filepath"

	"gitlab.com/phpboyscout/go/errors"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// ErrUnreadable is a go.mod or go.work that cannot be parsed.
var ErrUnreadable = errors.NewSentinel("gtb.gomod.unreadable", "cannot be parsed")

// Resolution is what a build of a project uses for one module.
type Resolution struct {
	// NoModule is set when no go.mod applies, so nothing can be built yet.
	NoModule bool
	// Version is the version the build uses. Empty when no file names one.
	Version string
	// Local is the directory a replace or a workspace points the module at.
	Local string
	// Fork is another module's path a replace points the module at.
	Fork string
	// ReplacedIn is the file whose replace directive decided it.
	ReplacedIn string
	// Workspace is the go.work the build uses, if any.
	Workspace string
}

// Resolver finds what a build uses for a module, from the files alone.
type Resolver struct {
	ReadFile func(string) ([]byte, error)
	// GoWork is the GOWORK setting: a path, "off", or empty to search.
	GoWork string
	// Writes is set when the run writes the project's own go.mod, creating it
	// where there is none.
	Writes bool
	// Raise is the version that write requires at least, or empty where it
	// names none.
	Raise string
}

type moduleFile struct {
	path string
	mod  *modfile.File
}

// Resolve reports what a build in dir uses for module.
func (r Resolver) Resolve(dir, module string) (Resolution, error) {
	own, err := r.findModule(dir)
	if err != nil {
		return Resolution{}, err
	}

	if own == nil {
		if r.Raise == "" {
			return Resolution{NoModule: true}, nil
		}

		own = &moduleFile{path: filepath.Join(dir, "go.mod"), mod: &modfile.File{}}
	}

	b, err := r.buildOf(own)
	if err != nil {
		return Resolution{}, err
	}

	res := b.resolve(module, r.Raise)
	res.Workspace = b.workspace

	return res, nil
}

func (b build) resolve(module, raise string) Resolution {
	if dir := b.folderOf(module); dir != "" {
		return Resolution{Local: dir}
	}

	version := highest(b.mods, module)
	if raise != "" && semver.Compare(version, raise) < 0 {
		version = raise
	}

	for _, set := range b.replaces {
		if match := matching(set.directives, module, version); match != nil {
			return resolutionOf(match, set.file)
		}
	}

	return Resolution{Version: version}
}

type replaceSet struct {
	file       string
	directives []*modfile.Replace
}

// build is every file that decides a build's versions. The replaces are in
// the order they win.
type build struct {
	workspace string
	mods      []*moduleFile
	replaces  []replaceSet
}

func (r Resolver) buildOf(own *moduleFile) (build, error) {
	b := build{mods: []*moduleFile{own}}

	work, workPath, err := r.findWork(filepath.Dir(own.path))
	if err != nil {
		return build{}, err
	}

	if work != nil {
		used, err := r.usedModules(work, workPath)
		if err != nil {
			return build{}, err
		}

		b.workspace = workPath
		b.mods = append(b.mods, used...)
		b.replaces = append(b.replaces, replaceSet{file: workPath, directives: work.Replace})
	}

	for _, m := range b.mods {
		b.replaces = append(b.replaces, replaceSet{file: m.path, directives: m.mod.Replace})
	}

	return b, nil
}

// folderOf is where the build has module itself, or empty.
func (b build) folderOf(module string) string {
	for _, m := range b.mods {
		if m.mod.Module != nil && m.mod.Module.Mod.Path == module {
			return filepath.Dir(m.path)
		}
	}

	return ""
}

func highest(mods []*moduleFile, module string) string {
	version := ""

	for _, m := range mods {
		for _, req := range m.mod.Require {
			if req.Mod.Path == module && (version == "" || semver.Compare(req.Mod.Version, version) > 0) {
				version = req.Mod.Version
			}
		}
	}

	return version
}

// matching is the directive go would apply: one naming the version wins over
// one that names none.
func matching(replaces []*modfile.Replace, module, version string) *modfile.Replace {
	var match *modfile.Replace

	for _, rep := range replaces {
		switch {
		case rep.Old.Path != module:
		case rep.Old.Version == version && version != "":
			return rep
		case rep.Old.Version == "":
			match = rep
		}
	}

	return match
}

func resolutionOf(rep *modfile.Replace, file string) Resolution {
	switch {
	case rep.New.Version == "":
		return Resolution{Local: rep.New.Path, ReplacedIn: file}
	case rep.New.Path != rep.Old.Path:
		return Resolution{Fork: rep.New.Path, Version: rep.New.Version, ReplacedIn: file}
	default:
		return Resolution{Version: rep.New.Version, ReplacedIn: file}
	}
}

func (r Resolver) findModule(dir string) (*moduleFile, error) {
	if r.Writes {
		return r.readModule(filepath.Join(dir, "go.mod"))
	}

	for {
		m, err := r.readModule(filepath.Join(dir, "go.mod"))
		if m != nil || err != nil {
			return m, err
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, nil
		}

		dir = parent
	}
}

func (r Resolver) readModule(path string) (*moduleFile, error) {
	src, err := r.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}

	if err != nil {
		return nil, errors.Wrapf(err, "read %s", path)
	}

	mod, err := modfile.Parse(path, src, nil)
	if err != nil {
		return nil, errors.Wrap(ErrUnreadable, err.Error())
	}

	return &moduleFile{path: path, mod: mod}, nil
}

// findWork is the workspace that covers the module in dir, or nil.
func (r Resolver) findWork(dir string) (*modfile.WorkFile, string, error) {
	if r.GoWork == "off" {
		return nil, "", nil
	}

	path, src, err := r.readWork(dir)
	if src == nil || err != nil {
		return nil, "", err
	}

	work, err := modfile.ParseWork(path, src, nil)
	if err != nil {
		return nil, "", errors.Wrap(ErrUnreadable, err.Error())
	}

	for _, use := range work.Use {
		if realPath(under(filepath.Dir(path), use.Path)) == realPath(dir) {
			return work, path, nil
		}
	}

	return nil, "", nil
}

func (r Resolver) readWork(dir string) (string, []byte, error) {
	if r.GoWork != "" {
		src, err := r.ReadFile(r.GoWork)

		return r.GoWork, src, errors.Wrapf(err, "read %s", r.GoWork)
	}

	for {
		path := filepath.Join(dir, "go.work")

		src, err := r.ReadFile(path)
		if err == nil {
			return path, src, nil
		}

		if !os.IsNotExist(err) {
			return "", nil, errors.Wrapf(err, "read %s", path)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil, nil
		}

		dir = parent
	}
}

func (r Resolver) usedModules(work *modfile.WorkFile, workPath string) ([]*moduleFile, error) {
	var used []*moduleFile

	for _, use := range work.Use {
		m, err := r.readModule(filepath.Join(under(filepath.Dir(workPath), use.Path), "go.mod"))
		if err != nil {
			return nil, err
		}

		if m != nil {
			used = append(used, m)
		}
	}

	return used, nil
}

func under(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}

	return filepath.Join(dir, path)
}

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}

	return filepath.Clean(path)
}
