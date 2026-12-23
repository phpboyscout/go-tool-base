package generator

import (
	"bytes"
	"maps"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
)

// ErrRepairRefused is a file or command the AI repair step may not touch. The
// model reads the message, so it says why.
var ErrRepairRefused = errors.NewSentinel("gtb.generator.repair_refused", "refused")

// repairGate holds the AI repair step to the rules the run itself follows
// (spec 0234 D10). It implements verifier.ProjectGate.
type repairGate struct {
	g *Generator
	// mu holds for a whole call, because a provider may run a model's tool
	// calls at the same time and two prompts cannot share a terminal.
	mu sync.Mutex
	// declined are the files the person has said no to, so a model that tries
	// again does not ask again.
	declined map[string]bool
}

func (g *Generator) newRepairGate() *repairGate {
	return &repairGate{g: g, declined: map[string]bool{}}
}

// Repair writes a file this run wrote, or one that is not there yet. Any
// other file is asked about first.
func (r *repairGate) Repair(relPath string, content []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	relPath = filepath.ToSlash(relPath)

	if isToolState(relPath) {
		return errors.Wrapf(ErrRepairRefused, "%s is not project source, so it can't be changed", relPath)
	}

	files := r.g.files()
	fullPath := filepath.Join(r.g.config.Path, filepath.FromSlash(relPath))

	if _, err := files.contain(fullPath); err != nil {
		return err
	}

	if !files.managed(relPath) {
		return errors.Wrapf(ErrRepairRefused, "a .gtb/ignore rule covers %s, so it can't be changed. Fix the problem in another file", relPath)
	}

	exists, err := files.exists(fullPath)
	if err != nil {
		return err
	}

	if !exists {
		return files.write(fullPath, content, DefaultFileMode)
	}

	return r.replace(files, fullPath, relPath, content)
}

func (r *repairGate) replace(files projectFiles, fullPath, relPath string, content []byte) error {
	existing, err := afero.ReadFile(r.g.props.FS, fullPath)
	if err != nil {
		return errors.Wrapf(err, "reading %s", relPath)
	}

	if bytes.Equal(existing, content) {
		return nil
	}

	if !r.g.written[relPath] && !r.agreed(fullPath, relPath, existing, content) {
		return errors.Wrapf(ErrRepairRefused, "%s was there before this run and its author has not agreed to a change. Fix the problem in another file", relPath)
	}

	info, err := r.g.props.FS.Stat(fullPath)
	if err != nil {
		return errors.Wrapf(err, "reading %s", relPath)
	}

	return files.replace(fullPath, content, info.Mode().Perm())
}

// agreed settles a file this run did not write. --force and --overwrite allow
// answer for a file gtb has a hash for, and for no other.
func (r *repairGate) agreed(fullPath, relPath string, existing, content []byte) bool {
	cfg := r.g.config

	switch {
	case r.declined[relPath]:
		return false
	case (cfg.Force || cfg.Overwrite == OverwriteAllow) && r.g.recordedHashes()[relPath] != "":
		return true
	case cfg.Overwrite != OverwriteDeny && !cfg.NonInteractive && !r.g.isNonInteractive() &&
		r.g.askOverwriteAction("The AI repair step wants to change "+relPath+", which this run did not write.", fullPath, existing, content):
		return true
	}

	r.declined[relPath] = true
	r.g.props.Logger.Warn("kept a file the AI repair step wanted to change", "path", relPath)

	return false
}

// ModuleCommand refuses go get and go mod tidy in a folder whose module files
// are sealed.
func (r *repairGate) ModuleCommand(relDir string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if sealed := r.g.sealedModuleFileFor(filepath.ToSlash(relDir)); sealed != "" {
		return errors.Wrapf(ErrRepairRefused, "%s is sealed by .gtb/ignore, so go get and go mod tidy can't run. Say in your reply which command the author has to run", sealed)
	}

	return nil
}

// isToolState reports whether a path belongs to git or to gtb itself. Writing
// one could change the rules this gate applies.
func isToolState(relPath string) bool {
	parts := strings.Split(path.Clean(relPath), "/")
	if strings.EqualFold(parts[0], ".gtb") {
		return true
	}

	for _, part := range parts {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}

	return false
}

// recordedHashes are the hashes the manifest holds, for project and command
// files alike, by project path.
func (g *Generator) recordedHashes() map[string]string {
	m, err := g.decodeManifestFile(ManifestPathFor(g.config.Path))
	if err != nil {
		return nil
	}

	hashes := map[string]string{}
	maps.Copy(hashes, m.Hashes)
	g.collectCommandHashes(m.Commands, nil, hashes)

	return hashes
}
