package generator

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
)

// projectFiles is the one place the generator writes or deletes a file of a
// project. Each operation applies the same checks in the same order: the path
// is inside the project, the .gtb/ignore rules, who owns the file, and only
// then --overwrite and --force (spec 0234).
type projectFiles struct {
	g *Generator
}

// files reads the filesystem on each call, because regenerate project swaps in
// a staged one for its run.
func (g *Generator) files() projectFiles { return projectFiles{g} }

// fileOwner says how the gate settles whose a file is.
type fileOwner int

const (
	// ownedByHash is a command file whose hash the manifest records: gtb's
	// while the two match, the author's otherwise.
	ownedByHash fileOwner = iota
	commandMain
	commandConfig
	starterFile
	// frameworkFile is rewritten from the manifest and records no hash, so
	// different content in one is reported rather than asked about. One that
	// authorWrote is kept.
	frameworkFile
	// sharedLines is a file gtb edits its own lines of. The caller has kept the
	// rest, so there is nothing to ask, and any rule stops the edit.
	sharedLines
	// askedForPage is a docs page the caller found missing or was asked to
	// rewrite. Any rule stops it.
	askedForPage
)

// handedOver lists the files that are the author's from the moment they exist
// (spec 0234 D3), and whether --force may replace one.
var handedOver = map[fileOwner]struct{ force bool }{
	commandMain:   {force: true},
	commandConfig: {},
	starterFile:   {},
}

// contain returns path in its project-relative form, or fails when it lies
// outside the project.
func (p projectFiles) contain(path string) (string, error) {
	inside, err := Within(p.g.config.Path, path)
	if err != nil {
		return "", err
	}

	if !inside {
		return "", errors.Newf("%s is outside the project %s, so gtb will not touch it", path, p.g.config.Path)
	}

	return p.g.relProjectPath(path), p.g.checkIgnoreRules()
}

func (p projectFiles) refuseLinked(path string) error {
	return refuseLinked(p.g.props.FS, p.g.config.Path, path)
}

// render writes a file gtb authors whole, unless a rule covers it or the author
// owns it and has not agreed. The decision says which.
func (p projectFiles) render(path string, owner fileOwner, content []byte) (conflictDecision, error) {
	if _, err := p.contain(path); err != nil {
		return conflictDecision{}, err
	}

	decision, err := p.decideRender(path, owner, content)
	if err != nil || !decision.Write() {
		return decision, err
	}

	return decision, p.write(path, content, DefaultFileMode)
}

// renderTracked is render for a skeleton or template file, whose hash the
// caller holds.
func (p projectFiles) renderTracked(path, storedHash string, content []byte) (conflictDecision, error) {
	relPath, err := p.contain(path)
	if err != nil {
		return conflictDecision{}, err
	}

	decision := p.g.resolveConflict(path, relPath, storedHash, content)
	if !decision.Write() {
		return decision, nil
	}

	return decision, p.write(path, content, trackedFileMode(content))
}

// trackedFileMode is the mode a skeleton or template file is created with. A
// script's first line says it's one, whatever a template source calls it.
func trackedFileMode(content []byte) os.FileMode {
	if bytes.HasPrefix(content, []byte("#!")) {
		return executableFileMode
	}

	return DefaultFileMode
}

// renderCalledMain creates a missing main.go that other files in its folder
// call into, under a plain rule as well: refusing would leave a package that
// does not compile (spec 0234 D5).
func (p projectFiles) renderCalledMain(path string, content []byte) error {
	if p.sealed(path, "creating the execution file") {
		return nil
	}

	exists, err := p.exists(path)
	if err != nil {
		return err
	}

	if exists {
		return errors.Newf("%s already exists, so gtb will not write a stub over it", path)
	}

	return p.write(path, content, DefaultFileMode)
}

func (p projectFiles) decideRender(path string, owner fileOwner, content []byte) (conflictDecision, error) {
	switch owner {
	case ownedByHash:
		return p.g.resolveCommandFileConflict(path, content), nil
	case frameworkFile:
		return p.decideFramework(path, content)
	case sharedLines, askedForPage:
		return p.unlessRuled(path), nil
	case commandMain, commandConfig, starterFile:
	}

	return p.decideHandedOver(path, handedOver[owner].force)
}

func (p projectFiles) decideFramework(path string, content []byte) (conflictDecision, error) {
	decision := p.unlessRuled(path)
	if !decision.Write() {
		return decision, nil
	}

	relPath := p.g.relProjectPath(path)

	existing, err := afero.ReadFile(p.g.props.FS, path)

	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return conflictDecision{}, errors.Newf("failed to read %s: %w", relPath, err)
	case authorWrote(relPath, existing):
		p.g.conflicts.recordKeep(filepath.ToSlash(relPath), keepReasonNoHeader+p.g.stillNeeded(path, content))

		return conflictDecision{Outcome: conflictKeep}, nil
	case !bytes.Equal(existing, content):
		p.g.conflicts.recordReplaced(relPath, existing)
	}

	return decision, nil
}

// inEveryProject lists the Go files gtb writes whatever the settings. A project
// has them from the start, so none can be an author's file that happens to have
// the name, and the signing checks count on the root being gtb's or ruled.
var inEveryProject = []string{
	rootCommandRelPath, "pkg/cmd/root/generate.go", "internal/version/version.go",
}

// authorWrote reports whether the file at a framework file's path is the
// author's own: Go, without the header gtb gives every Go file it writes.
func authorWrote(relPath string, content []byte) bool {
	relPath = filepath.ToSlash(relPath)
	if path.Ext(relPath) != ".go" || path.Base(relPath) == "main.go" || slices.Contains(inEveryProject, relPath) {
		return false
	}

	for line := range bytes.Lines(content) {
		line = bytes.TrimSpace(line)

		if string(line) == generatedGoHeader {
			return false
		}

		if bytes.HasPrefix(line, []byte("package ")) {
			return true
		}
	}

	return len(bytes.TrimSpace(content)) > 0
}

// stillNeeded says which functions of gtb's version, which other files call, the
// package lacks when the author's file stays in its place.
func (g *Generator) stillNeeded(path string, content []byte) string {
	if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
		return ""
	}

	wanted, err := decorator.Parse(content)
	if err != nil {
		return ""
	}

	siblings := g.siblingFiles(filepath.Dir(path), wanted.Name.Name)

	var names []string

	for _, d := range wanted.Decls {
		fn, ok := d.(*dst.FuncDecl)
		if !ok || fn.Recv != nil || !fn.Name.IsExported() {
			continue
		}

		if !slices.ContainsFunc(siblings, func(f *dst.File) bool { return declares(f, fn.Name.Name) }) {
			names = append(names, fn.Name.Name)
		}
	}

	if len(names) == 0 {
		return ""
	}

	return ". The project won't build until this package has " + strings.Join(names, ", ")
}

func (p projectFiles) unlessRuled(path string) conflictDecision {
	if p.managed(p.g.relProjectPath(path)) {
		return conflictDecision{Outcome: conflictWrite}
	}

	return conflictDecision{Outcome: conflictIgnored}
}

// managed reports whether no rule covers a file that records no hash. A rule
// that does is noted for the end-of-run summary.
func (p projectFiles) managed(relPath string) bool {
	relPath = filepath.ToSlash(relPath)

	switch p.g.ignoreRules().State(relPath) {
	case StateSealed:
		p.g.props.Logger.Warn("sealed, not written", "path", relPath)
		p.g.conflicts.recordSealed(relPath)

		return false
	case StateIgnored:
		p.g.props.Logger.Debug("ignored by .gtb/ignore, leaving untouched", "path", relPath)
		p.g.conflicts.recordIgnored(relPath)

		return false
	case StateManaged:
	}

	return true
}

func (p projectFiles) decideHandedOver(path string, replaceable bool) (conflictDecision, error) {
	exists, err := p.exists(path)
	if err != nil {
		return conflictDecision{}, err
	}

	if exists && (!replaceable || !p.g.config.Force) {
		return conflictDecision{Outcome: conflictKeep}, nil
	}

	relPath := p.g.relProjectPath(path)
	if p.g.ignoreRules().IsIgnored(relPath) {
		p.g.conflicts.recordIgnored(relPath)

		return conflictDecision{Outcome: conflictIgnored}, nil
	}

	return conflictDecision{Outcome: conflictWrite}, nil
}

// sealed reports whether a sealed rule forbids a wiring edit, recording the
// refusal for the end-of-run summary.
//
// A plain rule does not stop wiring, because the program bears the cost of
// refusing it: an unregistered subcommand is silently absent from the built
// tool, and a missing hook stub is a compile error (spec 0188 D2).
func (p projectFiles) sealed(path, what string) bool {
	relPath := p.g.relProjectPath(path)

	if !p.g.ignoreRules().IsSealed(relPath) {
		return false
	}

	p.g.props.Logger.Warn("sealed, not wired", "path", relPath, "skipped", what)
	p.g.conflicts.recordSealed(relPath)

	return true
}

// wire replaces an existing file with its edited content. It goes through a
// temporary file, so a failed write leaves the original as it was (#301).
func (p projectFiles) wire(path, what string, content []byte) error {
	if _, err := p.contain(path); err != nil {
		return err
	}

	if p.sealed(path, what) {
		return nil
	}

	info, err := p.g.props.FS.Stat(path)
	if err != nil {
		return errors.Wrapf(err, "wiring %s", path)
	}

	return p.replace(path, content, info.Mode().Perm())
}

// replace writes through a temporary file renamed into place, so a failed
// write leaves what was there.
func (p projectFiles) replace(path string, content []byte, mode os.FileMode) error {
	fs := p.g.writable()
	temporary := path + ".tmp"

	for _, target := range []string{path, temporary} {
		if err := p.refuseLinked(target); err != nil {
			return err
		}
	}

	if err := afero.WriteFile(fs, temporary, content, mode); err != nil {
		_ = fs.Remove(temporary)

		return errors.Wrapf(err, "writing %s", path)
	}

	if err := fs.Rename(temporary, path); err != nil {
		_ = fs.Remove(temporary)

		return errors.Wrapf(err, "replacing %s", path)
	}

	return nil
}

// refuseSealed fails when a sealed rule covers a file the person has just
// supplied. Plans call it before anything is written.
func (p projectFiles) refuseSealed(path string) error {
	relPath, err := p.contain(path)
	if err != nil {
		return err
	}

	if !p.g.ignoreRules().IsSealed(relPath) {
		return nil
	}

	return errors.WithHintf(errors.Newf("%s is sealed in .gtb/ignore, so gtb will not write it", relPath),
		"Remove the rule that covers it, or write the file yourself.")
}

// supply writes a file the person has just handed to the command, such as a
// plugin key. Nothing is asked, and only a sealed rule refuses it (spec 0234 D3).
func (p projectFiles) supply(path string, content []byte) error {
	if err := p.refuseSealed(path); err != nil {
		return err
	}

	if err := p.refuseLinked(path); err != nil {
		return err
	}

	if err := p.g.writable().MkdirAll(filepath.Dir(path), DefaultDirMode); err != nil {
		return errors.Wrapf(err, "creating the folder of %s", path)
	}

	return p.replace(path, content, DefaultFileMode)
}

// withdraw deletes a file supply has just created, to undo half a change.
func (p projectFiles) withdraw(path string) error {
	return errors.Wrapf(p.g.writable().Remove(path), "removing %s", path)
}

// cleanUp deletes a file gtb no longer needs, and reports whether it went. Only
// a file that still matches the hash gtb recorded goes; --force changes nothing.
func (p projectFiles) cleanUp(path, storedHash string) (bool, error) {
	relPath, err := p.contain(path)
	if err != nil {
		return false, err
	}

	content, err := afero.ReadFile(p.g.props.FS, path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, errors.Wrapf(err, "reading %s", relPath)
	}

	if p.g.ignoreRules().IsIgnored(relPath) {
		p.g.conflicts.recordIgnored(relPath)

		return false, nil
	}

	if storedHash == "" || storedHash != calculateHash(content) {
		reason := keepReasonEdited
		if storedHash == "" {
			reason = keepReasonNotCreatedByGtb
		}

		p.g.props.Logger.Warn("no longer needed, but not gtb's to delete", "path", relPath, "reason", reason)
		p.g.conflicts.recordKeep(relPath, reason)

		return false, nil
	}

	if err := p.remove(path); err != nil {
		return false, errors.Wrapf(err, "deleting %s", relPath)
	}

	return true, nil
}

// cleanUpFramework deletes a framework file the manifest no longer calls for,
// and the folders that leaves empty, unless a rule covers it or the author
// wrote it.
func (p projectFiles) cleanUpFramework(relPath string) error {
	path := filepath.Join(p.g.config.Path, relPath)
	if _, err := p.contain(path); err != nil {
		return err
	}

	content, err := afero.ReadFile(p.g.props.FS, path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return errors.Wrapf(err, "reading %s", relPath)
	}

	if !p.managed(relPath) {
		return nil
	}

	if authorWrote(relPath, content) {
		p.g.conflicts.recordKeep(filepath.ToSlash(relPath), keepReasonNoHeader)

		return nil
	}

	if err := p.remove(path); err != nil {
		return errors.Newf("failed to remove %s: %w", relPath, err)
	}

	return p.dropEmptyFolders(filepath.Dir(relPath))
}

// fileMove is one move. replace says the caller knows any file at the new path
// is gtb's own.
type fileMove struct {
	from, to string
	replace  bool
}

// move puts a file at a new path with its content unchanged. A rule on either
// path, or a file already at the new one, leaves it where it is (spec 0234 D4).
func (p projectFiles) move(m fileMove) error {
	from, to := m.from, m.to

	free, err := p.movable(m)
	if err != nil || !free {
		return err
	}

	for _, path := range []string{from, to} {
		if err := p.refuseLinked(path); err != nil {
			return err
		}
	}

	if err := p.g.writable().MkdirAll(filepath.Dir(to), DefaultDirMode); err != nil {
		return errors.Wrapf(err, "creating the folder of %s", to)
	}

	if err := p.g.writable().Rename(from, to); err != nil {
		return errors.Wrapf(err, "moving %s", from)
	}

	return p.dropEmptyFolders(filepath.Dir(p.g.relProjectPath(from)))
}

// movable reports whether move would move the file, naming what stops it.
func (p projectFiles) movable(m fileMove) (bool, error) {
	relFrom, err := p.contain(m.from)
	if err != nil {
		return false, err
	}

	relTo, err := p.contain(m.to)
	if err != nil {
		return false, err
	}

	if exists, err := p.exists(m.from); err != nil || !exists {
		return false, err
	}

	if !p.managed(relFrom) || !p.managed(relTo) {
		return false, nil
	}

	return p.vacant(m)
}

// vacant reports whether nothing of the author's is at the new path.
func (p projectFiles) vacant(m fileMove) (bool, error) {
	if m.replace || p.gone(m.to) {
		return true, nil
	}

	taken, err := p.exists(m.to)
	if err != nil {
		return false, err
	}

	if taken {
		p.g.props.Logger.Warn("not moved: there is already a file at the new path",
			"from", p.g.relProjectPath(m.from), "to", p.g.relProjectPath(m.to))
	}

	return !taken, nil
}

// removeCommand deletes a command's folder and the docs pages of its tree,
// because the person named the command. planRemoval has already checked every
// file in them.
func (p projectFiles) removeCommand(relDir string, pages []string) error {
	dir := filepath.Join(p.g.config.Path, relDir)
	if _, err := p.contain(dir); err != nil {
		return err
	}

	if err := p.refuseLinked(dir); err != nil {
		return err
	}

	if err := p.g.writable().RemoveAll(dir); err != nil {
		return errors.Newf("failed to remove command directory: %w", err)
	}

	for _, page := range pages {
		path := filepath.Join(p.g.config.Path, page)
		if _, err := p.contain(path); err != nil {
			return err
		}

		if err := p.remove(path); err != nil {
			return errors.Newf("failed to remove %s: %w", page, err)
		}

		if err := p.dropEmptyFolders(filepath.Dir(page)); err != nil {
			return err
		}
	}

	return nil
}

func (p projectFiles) remove(path string) error {
	if err := p.refuseLinked(path); err != nil {
		return err
	}

	return p.g.writable().Remove(path)
}

// dropEmptyFolders deletes relDir and its parents while they hold nothing and
// no rule names them.
func (p projectFiles) dropEmptyFolders(relDir string) error {
	for dir := filepath.Clean(relDir); dir != "." && !p.g.ignoreRules().IsIgnored(dir); dir = filepath.Dir(dir) {
		full := filepath.Join(p.g.config.Path, dir)

		entries, err := afero.ReadDir(p.g.props.FS, full)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			return errors.Newf("failed to read %s: %w", dir, err)
		}

		if slices.ContainsFunc(entries, func(e os.FileInfo) bool { return !p.gone(filepath.Join(full, e.Name())) }) {
			return nil
		}

		if err := p.g.writable().Remove(full); err != nil {
			return errors.Newf("failed to remove %s: %w", dir, err)
		}
	}

	return nil
}

// gone reports a path a staged run has deleted, which its reads still show.
func (p projectFiles) gone(path string) bool {
	staged, ok := p.g.writable().(*stagedFS)

	return ok && staged.deleted[filepath.Clean(path)]
}

func (p projectFiles) exists(path string) (bool, error) {
	exists, err := afero.Exists(p.g.props.FS, path)

	return exists, errors.Wrapf(err, "checking %s", path)
}

// write creates or replaces a whole file, and notes that this run did.
func (p projectFiles) write(path string, content []byte, mode os.FileMode) error {
	if err := p.refuseLinked(path); err != nil {
		return err
	}

	if err := p.g.writable().MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
		return errors.Wrapf(err, "creating the folder of %s", path)
	}

	if err := afero.WriteFile(p.g.writable(), path, content, mode); err != nil {
		return errors.Wrapf(err, "writing %s", path)
	}

	if p.g.written == nil {
		p.g.written = map[string]bool{}
	}

	p.g.written[p.g.relProjectPath(path)] = true

	return nil
}

// format runs go fmt on a file the gate has just written. A failure is left for
// the project's own build to report.
func (p projectFiles) format(ctx context.Context, path string) {
	if p.g.onDisk() {
		_ = exec.CommandContext(ctx, "go", "fmt", path).Run()
	}
}
