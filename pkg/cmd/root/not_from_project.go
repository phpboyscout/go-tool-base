package root

import (
	"slices"
	"sort"
	"sync"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// notFromProject drops the keys a tool's NotFromProject patterns cover from a
// project-local file, trusted or not, and records what it dropped for doctor
// (spec 0231 D2, D5).
type notFromProject struct {
	spec    p.ConfigSpec
	dropped *droppedKeys
}

// strip removes the covered keys from every decoded document, records them,
// and returns them sorted.
func (n notFromProject) strip(docs []map[string]any) []string {
	if len(n.spec.NotFromProject) == 0 {
		return nil
	}

	var removed []string

	for _, doc := range docs {
		if doc != nil {
			removed = append(removed, stripKeys(doc, n.spec.DeniesFromProject)...)
		}
	}

	sort.Strings(removed)
	n.dropped.set(removed)

	return removed
}

// refuse returns ErrConfigNotFromProject for an edit that would write a
// covered key into the file. A removal is allowed, so a covered key can be
// cleaned out (spec 0231 D4).
func (n notFromProject) refuse(path string, edits []config.Edit) error {
	for _, edit := range edits {
		if edit.Remove {
			continue
		}

		if n.spec.DeniesFromProject(edit.Path, edit.Value) || walkEntries(edit.Value, edit.Path, n.spec.DeniesFromProject) {
			return errors.WithHint(
				errors.Wrapf(p.ErrConfigNotFromProject, "%s may not set %s", path, edit.Path),
				"set it in your own config instead: the project file's value would be ignored")
		}
	}

	return nil
}

// droppedKeys holds what the project filter dropped on the latest load. A
// reload decodes on the watcher's goroutine, hence the lock.
type droppedKeys struct {
	mu   sync.Mutex
	keys []string
}

func (d *droppedKeys) set(keys []string) {
	if d == nil {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	d.keys = slices.Clone(keys)
}

func (d *droppedKeys) list() []string {
	if d == nil {
		return nil
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	return slices.Clone(d.keys)
}
