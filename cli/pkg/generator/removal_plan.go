package generator

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
)

// removalPlan is everything removing a command would change. Its paths are
// relative to the project.
type removalPlan struct {
	dir      string
	commands []string
	parent   deregistration
	// files are what the command's folder holds, and own the ones among them
	// gtb cannot recognise as its work.
	files []string
	own   []string
	pages []string
	// rules are the ones protect added for the commands.
	rules []string
	// kept is what stays in the docs, with the reason.
	kept []keptDoc
}

type keptDoc struct{ path, reason string }

const (
	keptByRule = "covered by .gtb/ignore"
	keptExtra  = "not a command's page"

	docsIndexPage = "index.md"
)

// planRemoval works out a removal and refuses one that a rule or uncommitted
// work stands in the way of. It changes nothing.
func (g *Generator) planRemoval(ctx context.Context) (removalPlan, error) {
	if err := ctx.Err(); err != nil {
		return removalPlan{}, err
	}

	if err := g.verifyProjectAsIs(); err != nil {
		return removalPlan{}, err
	}

	dir, err := g.getCommandPath()
	if err != nil {
		return removalPlan{}, err
	}

	m, err := g.decodeManifestFile(ManifestPathFor(g.config.Path))
	if err != nil {
		return removalPlan{}, err
	}

	commandParts := append(g.getParentPathParts(), g.config.Name)

	removed := walkCommandPath(m.Commands, commandParts)
	if removed == nil {
		return removalPlan{}, errors.Newf("command %s not found in manifest", g.config.Name)
	}

	plan := removalPlan{dir: g.relProjectPath(dir)}

	hashes := map[string]string{}
	plan.addCommands(path.Join(commandParts...), removed, hashes)

	if err := g.planRules(&plan); err != nil {
		return removalPlan{}, err
	}

	if err := g.planFiles(&plan, hashes); err != nil {
		return removalPlan{}, err
	}

	if err := g.planPages(&plan); err != nil {
		return removalPlan{}, err
	}

	if err := g.refuseLoss(ctx, plan); err != nil {
		return removalPlan{}, err
	}

	plan.parent, err = g.planDeregistration()

	return plan, err
}

// addCommands lists the command and those beneath it, and the hashes gtb
// recorded for their files.
func (r *removalPlan) addCommands(commandPath string, command *ManifestCommand, hashes map[string]string) {
	r.commands = append(r.commands, commandPath)

	for name, hash := range command.Hashes {
		hashes[path.Join(commandsRoot, commandPath, name)] = hash
	}

	for i := range command.Commands {
		child := &command.Commands[i]
		r.addCommands(path.Join(commandPath, child.Name), child, hashes)
	}
}

func (g *Generator) planRules(plan *removalPlan) error {
	for _, command := range plan.commands {
		_, found, err := PreviewRemoveIgnorePattern(g.props.FS, g.config.Path, protectionRule(command))
		if err != nil {
			return err
		}

		if found {
			plan.rules = append(plan.rules, protectionRule(command))
		}
	}

	return nil
}

func (g *Generator) planFiles(plan *removalPlan, hashes map[string]string) error {
	files, err := g.filesUnder(plan.dir)
	if err != nil {
		return err
	}

	plan.files = files

	for _, file := range files {
		recorded := hashes[filepath.ToSlash(file)]
		if recorded != "" {
			content, err := afero.ReadFile(g.props.FS, filepath.Join(g.config.Path, file))
			if err != nil {
				return errors.Wrapf(err, "reading %s", file)
			}

			if calculateHash(content) == recorded {
				continue
			}
		}

		plan.own = append(plan.own, file)
	}

	return nil
}

// planPages finds the docs page of each command. Whatever else is in the docs
// folder stays.
func (g *Generator) planPages(plan *removalPlan) error {
	for _, command := range plan.commands {
		page := g.pageOf(command)

		exists, err := g.files().exists(filepath.Join(g.config.Path, page))
		if err != nil {
			return err
		}

		switch {
		case !exists:
		case g.ignoreRules().IsIgnored(page):
			plan.kept = append(plan.kept, keptDoc{page, keptByRule})
		default:
			plan.pages = append(plan.pages, page)
		}
	}

	return g.planExtraDocs(plan)
}

// planExtraDocs names what else is in the command's docs folder. Only a page of
// <command>/index.md means the folder is the command's own.
func (g *Generator) planExtraDocs(plan *removalPlan) error {
	page := g.pageOf(plan.commands[0])
	if filepath.Base(page) != docsIndexPage {
		return nil
	}

	files, err := g.filesUnder(filepath.Dir(page))
	if err != nil {
		return err
	}

	for _, file := range files {
		listed := slices.ContainsFunc(plan.kept, func(k keptDoc) bool { return k.path == file })
		if !listed && !slices.Contains(plan.pages, file) {
			plan.kept = append(plan.kept, keptDoc{file, keptExtra})
		}
	}

	return nil
}

// pageOf is where a command's docs page belongs, relative to the project.
func (g *Generator) pageOf(command string) string {
	_, page := g.prepareDocsContext(path.Base(command), filepath.FromSlash(path.Join(commandsRoot, command)), false)

	return g.relProjectPath(page)
}

// filesUnder lists every file below a folder of the project. A missing folder
// holds none.
func (g *Generator) filesUnder(relDir string) ([]string, error) {
	var files []string

	err := afero.Walk(g.props.FS, filepath.Join(g.config.Path, relDir), func(file string, info os.FileInfo, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		if err != nil {
			return err
		}

		if !info.IsDir() {
			files = append(files, g.relProjectPath(file))
		}

		return nil
	})

	return files, errors.Wrapf(err, "listing %s", relDir)
}

// refuseLoss stops a removal that would delete a file a rule covers, or work git
// could not give back. One --force agrees to both, so the run names the files of
// both kinds before it refuses. Nothing agrees to deleting a sealed file.
func (g *Generator) refuseLoss(ctx context.Context, plan removalPlan) error {
	command := plan.commands[0]
	sealed, ruled := g.ruledFiles(plan.files)
	lost := g.uncommittedFiles(ctx, plan)

	switch {
	case len(sealed) > 0:
		return errors.WithHintf(
			errors.Wrapf(ErrCommandProtected, "refusing to remove %q: a sealed rule in .gtb/ignore covers its files", command),
			"Nothing was changed. --force never deletes a sealed file. Run %s first, then remove the command with --force.", unsealCommands(sealed))
	case g.config.Force || len(ruled)+len(lost) == 0:
		return nil
	case len(ruled) > 0:
		return errors.WithHintf(
			errors.Wrapf(ErrCommandProtected, "refusing to remove %q: .gtb/ignore covers its files with %s", command, strings.Join(ruled, " and ")),
			"Nothing was changed. --force deletes every file listed above, which includes %d not in the last commit.", len(lost))
	default:
		return errors.WithHint(
			errors.Wrapf(ErrWorkNotCommitted, "refusing to remove %q: %d of its files would be lost for good", command, len(lost)),
			"Nothing was changed. Commit the files listed above, or pass --force to delete them anyway.")
	}
}

// ruledFiles names the files a rule covers, and returns the patterns of the sealed
// and of the plain rules.
func (g *Generator) ruledFiles(files []string) (sealed, plain []string) {
	rules := g.ignoreRules()

	for _, file := range files {
		switch rules.State(file) {
		case StateSealed:
			sealed = append(sealed, rules.sealedBy(file))

			g.props.Logger.Warn("sealed in .gtb/ignore, so the command stays", "path", file, "rule", rules.sealedBy(file)+" "+attrSealed)
		case StateIgnored:
			plain = append(plain, rules.covering(file))

			g.props.Logger.Warn("covered by .gtb/ignore", "path", file, "rule", rules.covering(file))
		case StateManaged:
		}
	}

	slices.Sort(sealed)
	slices.Sort(plain)

	return slices.Compact(sealed), slices.Compact(plain)
}

func unsealCommands(patterns []string) string {
	commands := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		commands = append(commands, fmt.Sprintf("gtb ignore unseal '%s'", pattern))
	}

	return strings.Join(commands, " and ")
}

// uncommittedFiles names the files that would be lost for good. One gtb wrote
// and still recognises is not work.
func (g *Generator) uncommittedFiles(ctx context.Context, plan removalPlan) []string {
	atRisk := slices.Concat(plan.own, plan.pages)
	if len(atRisk) == 0 {
		return nil
	}

	ask := g.lastCommit
	if ask == nil {
		ask = inLastCommit
	}

	committed, err := ask(ctx, g.config.Path, atRisk)
	if err != nil {
		g.props.Logger.Warn("git cannot give back anything this deletes", "reason", err)
	}

	lost := slices.DeleteFunc(atRisk, func(file string) bool { return committed[file] })
	for _, file := range lost {
		g.props.Logger.Warn("not in the last commit as it stands", "path", file)
	}

	return lost
}

func (r *removalPlan) log(log logger.Logger) {
	for _, file := range r.own {
		log.Info("removing a file gtb did not write, or that has changed since", "path", file)
	}

	for _, command := range r.commands {
		log.Info("removing command", "command", command)
	}

	for _, rule := range r.rules {
		log.Info("removing the command's rule from .gtb/ignore", "rule", rule)
	}

	for _, doc := range r.kept {
		log.Info("keeping a file in the command's docs", "path", doc.path, "reason", doc.reason)
	}
}

// Print lists what the removal deletes, changes and keeps.
func (r *removalPlan) Print(w io.Writer) {
	gtbs := slices.DeleteFunc(slices.Clone(r.files), func(file string) bool { return slices.Contains(r.own, file) })

	printList(w, "Files to delete that gtb did not write, or that have changed since:", r.own)
	printList(w, "Files to delete that gtb wrote:", gtbs)
	printList(w, "Docs pages to delete:", r.pages)
	printList(w, "Commands to remove from the manifest:", r.commands)
	printList(w, "Rules to remove from .gtb/ignore:", r.rules)

	kept := make([]string, 0, len(r.kept))
	for _, doc := range r.kept {
		kept = append(kept, fmt.Sprintf("%s (%s)", doc.path, doc.reason))
	}

	printList(w, "Docs to keep:", kept)
}

func printList(w io.Writer, title string, items []string) {
	if len(items) == 0 {
		return
	}

	_, _ = fmt.Fprintln(w, title)

	for _, item := range items {
		_, _ = fmt.Fprintln(w, "  "+item)
	}
}
