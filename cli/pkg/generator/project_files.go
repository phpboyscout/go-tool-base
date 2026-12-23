package generator

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"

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

	return p.g.relProjectPath(path), nil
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

	return decision, p.write(path, content)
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

	return p.write(path, content)
}

func (p projectFiles) decideRender(path string, owner fileOwner, content []byte) (conflictDecision, error) {
	handover, isHandedOver := handedOver[owner]
	if !isHandedOver {
		return p.g.resolveCommandFileConflict(path, content), nil
	}

	exists, err := p.exists(path)
	if err != nil {
		return conflictDecision{}, err
	}

	if exists && (!handover.force || !p.g.config.Force) {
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

	fs := p.g.props.FS

	info, err := fs.Stat(path)
	if err != nil {
		return errors.Wrapf(err, "wiring %s", path)
	}

	temporary := path + ".tmp"

	if err := afero.WriteFile(fs, temporary, content, info.Mode().Perm()); err != nil {
		_ = fs.Remove(temporary)

		return errors.Wrapf(err, "writing %s", path)
	}

	if err := fs.Rename(temporary, path); err != nil {
		_ = fs.Remove(temporary)

		return errors.Wrapf(err, "replacing %s", path)
	}

	return nil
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

	if err := p.g.props.FS.Remove(path); err != nil {
		return false, errors.Wrapf(err, "deleting %s", relPath)
	}

	return true, nil
}

func (p projectFiles) exists(path string) (bool, error) {
	exists, err := afero.Exists(p.g.props.FS, path)

	return exists, errors.Wrapf(err, "checking %s", path)
}

func (p projectFiles) write(path string, content []byte) error {
	if err := p.g.props.FS.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
		return errors.Wrapf(err, "creating the folder of %s", path)
	}

	return errors.Wrapf(afero.WriteFile(p.g.props.FS, path, content, DefaultFileMode), "writing %s", path)
}

// format runs go fmt on a file the gate has just written. A failure is left for
// the project's own build to report.
func (p projectFiles) format(ctx context.Context, path string) {
	if _, ok := p.g.props.FS.(*afero.OsFs); ok {
		_ = exec.CommandContext(ctx, "go", "fmt", path).Run()
	}
}
