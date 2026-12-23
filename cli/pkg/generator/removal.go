package generator

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"gitlab.com/phpboyscout/go/errors"
)

// ErrWorkNotCommitted is a removal that would delete work git could not give
// back.
var ErrWorkNotCommitted = errors.NewSentinel("gtb.generator.work_not_committed", "work is not in the last commit")

// Remove deletes a command and everything beneath it. It works out the whole
// removal first, so a refusal leaves the project as it was (spec 0234 D6).
func (g *Generator) Remove(ctx context.Context) error {
	plan, err := g.planRemoval(ctx)
	if err != nil {
		return err
	}

	plan.log(g.props.Logger)

	if err := g.performRemoval(plan); err != nil {
		return err
	}

	// The mirror of the first-child reshape on add: a parent that has just
	// lost its last child is a leaf again, and its cmd.go still wired
	// setup.GroupRunE with nothing under it until the next regenerate.
	if err := g.reshapeParentIfLeafAgain(ctx); err != nil {
		g.props.Logger.Warn("failed to reshape the parent after its last child was removed", "error", err)
	}

	if err := g.generateCommandsIndex(); err != nil {
		g.props.Logger.Warn("failed to regenerate commands index", "error", err)
	}

	if err := g.regenerateMkdocsNav(); err != nil {
		g.props.Logger.Warn("failed to regenerate mkdocs navigation", "error", err)
	}

	g.props.Logger.Info("successfully removed command", "name", g.config.Name)

	return nil
}

// PreviewRemove prints what Remove would delete, or fails as it would. It
// changes nothing.
func (g *Generator) PreviewRemove(ctx context.Context, w io.Writer) error {
	plan, err := g.planRemoval(ctx)
	if err != nil {
		return err
	}

	plan.Print(w)

	return nil
}

func (g *Generator) performRemoval(plan removalPlan) error {
	if err := g.deregisterSubcommand(plan.parent); err != nil {
		return err
	}

	parent := filepath.Join(g.getParentPathParts()...)

	switch plan.parent.written {
	case parentWrittenOverEdit:
		g.props.Logger.Warn("removed the command from a parent that has been modified since it was generated; the parent's recorded hash is left as it was, so the next regenerate reports the conflict",
			"parent", parent)
	case parentWrittenUnrecorded:
		g.props.Logger.Info("removed the command from a parent the manifest records no hash for; the parent stays unrecorded, so regenerate keeps it",
			"parent", parent)
	case parentWritten:
		if err := g.updateParentCmdHash(); err != nil {
			g.props.Logger.Warn("failed to update parent command hash after deregistration", "error", err)
		}
	case parentUntouched:
	}

	if err := g.removeFromManifest(); err != nil {
		return err
	}

	if err := g.files().removeCommand(plan.dir, plan.pages); err != nil {
		return err
	}

	return g.dropRules(plan.rules)
}

// dropRules takes the commands' own rules out of .gtb/ignore. Left behind, they
// would refuse a new command of the same name.
func (g *Generator) dropRules(rules []string) error {
	for _, rule := range rules {
		if _, err := RemoveIgnorePattern(g.writable(), g.config.Path, rule); err != nil {
			return err
		}
	}

	g.rules = nil

	return nil
}

// reshapeParentIfLeafAgain re-renders the parent canonically when the command
// just removed was its last child (a parent -> leaf transition). No-op for a
// root-level command or a parent that still has children. RegenerateCommand
// applies the conflict rules, so a hand-edited parent is kept and reported.
func (g *Generator) reshapeParentIfLeafAgain(ctx context.Context) error {
	parentParts := g.getParentPathParts()
	if len(parentParts) == 0 {
		return nil
	}

	m, err := g.loadManifest()
	if err != nil {
		return nil //nolint:nilerr // no manifest, nothing to reshape
	}

	grandparent := parentParts[:len(parentParts)-1]
	parentName := parentParts[len(parentParts)-1]

	parent := findCommandAt(m.Commands, grandparent, parentName)
	if parent == nil || len(parent.Commands) != 0 {
		return nil
	}

	g.props.Logger.Debug(fmt.Sprintf("Parent %q lost its last child; reshaping to canonical leaf form", parentName))

	g.moveCommandDocForShape(m, parentParts, false)

	return g.reshapeParent(ctx, *parent, grandparent)
}
