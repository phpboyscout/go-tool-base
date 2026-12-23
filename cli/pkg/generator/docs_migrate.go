package generator

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
)

// migrateFlatDocsToDiataxis moves the pages of the legacy flat layout
// (docs/commands, docs/packages) to docs/reference/cli and
// docs/explanation/components, and records the new layout. Moving keeps
// whatever a person wrote in them.
//
// It looks before it starts: when any page cannot move it moves none, so a
// project is never left half in each layout (spec 0234 D4).
func (g *Generator) migrateFlatDocsToDiataxis() error {
	manifestPath := ManifestPathFor(g.config.Path)

	m, err := g.decodeManifestFile(manifestPath)
	if err != nil {
		return errors.Wrap(err, "migrate docs layout: load manifest")
	}

	moves, strangers, err := g.planDocsMigration(m)
	if err != nil {
		return errors.Wrap(err, "migrate docs layout")
	}

	blocked, err := g.blockedMoves(moves)
	if err != nil {
		return errors.Wrap(err, "migrate docs layout")
	}

	if len(blocked) > 0 {
		g.props.Logger.Warn("docs left in the flat layout: a page cannot move, because a .gtb/ignore rule covers it or "+
			"another page is at its new path", "pages", strings.Join(blocked, ", "))

		return nil
	}

	g.props.Logger.Info("Migrating documentation to the Diátaxis layout...")

	for _, move := range moves {
		if err := g.files().move(move); err != nil {
			return errors.Wrap(err, "migrate docs layout")
		}
	}

	if len(strangers) > 0 {
		g.props.Logger.Warn("files gtb does not recognise stay in the old docs folders", "files", strings.Join(strangers, ", "))
	}

	m.Properties.DocsLayout = DocsLayoutDiataxis
	if err := g.writeManifestFile(manifestPath, *m); err != nil {
		return errors.Wrap(err, "migrate docs layout: stamp manifest")
	}

	return nil
}

func (g *Generator) blockedMoves(moves []fileMove) ([]string, error) {
	var blocked []string

	targets := map[string]bool{}

	for _, move := range moves {
		free, err := g.files().movable(move)
		if err != nil {
			return nil, err
		}

		if !free || targets[move.to] {
			blocked = append(blocked, g.relProjectPath(move.from))
		}

		targets[move.to] = true
	}

	return blocked, nil
}

// planDocsMigration lists each page of the flat trees with its new path, and
// the files there that are not one. The flat layout holds every page as an
// index.md in the command's or package's own folder.
func (g *Generator) planDocsMigration(m *Manifest) (moves []fileMove, strangers []string, err error) {
	for _, root := range []string{"commands", "packages"} {
		src := filepath.Join(g.config.Path, "docs", root)

		exists, err := afero.DirExists(g.props.FS, src)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "checking %s", src)
		}

		if !exists {
			continue
		}

		err = afero.Walk(g.props.FS, src, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil || info.IsDir() {
				return walkErr
			}

			if info.Name() != "index.md" {
				strangers = append(strangers, g.relProjectPath(path))

				return nil
			}

			page, err := filepath.Rel(src, filepath.Dir(path))
			if err != nil {
				return errors.Wrapf(err, "placing %s", path)
			}

			if page == "." {
				page = ""
			}

			to := g.migratedDocDestination(m, page, root == "packages")
			moves = append(moves, fileMove{from: path, to: to, replace: g.isScaffoldedIndex(m, to)})

			return nil
		})
		if err != nil {
			return nil, nil, errors.Wrapf(err, "reading %s", src)
		}
	}

	return moves, strangers, nil
}

// isScaffoldedIndex reports whether the file at path is an index page from the
// skeleton that nobody has added to. The skeleton has the new layout's folders
// whatever layout the project is on, so a flat project usually holds one.
// Every version of these pages has only added lines, so comparing lines
// recognises an older one, where the recorded hash may have adopted an edit.
func (g *Generator) isScaffoldedIndex(m *Manifest, path string) bool {
	relPath := filepath.ToSlash(g.relProjectPath(path))

	index, ok := sectionIndexAt(relPath)
	if !ok {
		return false
	}

	page, err := afero.ReadFile(g.props.FS, path)
	if err != nil {
		return false
	}

	scaffold, err := skeletonAssets.ReadFile("assets/skeleton/" + relPath)
	if err != nil {
		return false
	}

	known := strings.Split(strings.ReplaceAll(string(scaffold), "{{ .Name }}", m.Properties.Name), "\n")

	content := string(page)
	if start, end, marked := index.region(content); marked {
		content = content[:start] + content[end+len(index.end):]
	}

	for line := range strings.SplitSeq(content, "\n") {
		if !slices.Contains(known, strings.TrimRight(line, "\r")) {
			return false
		}
	}

	return true
}

// migratedDocDestination maps a flat doc (identified by its command/package
// relative path) to its absolute Diátaxis path, applying the leaf-flat /
// parent-subsection rule for commands.
func (g *Generator) migratedDocDestination(m *Manifest, docRel string, isPackage bool) string {
	if isPackage {
		if docRel == "" {
			return filepath.Join(g.config.Path, "docs", "explanation", "components", "index.md")
		}

		return filepath.Join(g.config.Path, "docs", "explanation", "components", docRel+".md")
	}

	cliBase := filepath.Join(g.config.Path, "docs", "reference", "cli")
	if docRel == "" {
		return filepath.Join(cliBase, "index.md")
	}

	parts := strings.Split(docRel, string(filepath.Separator))
	name := parts[len(parts)-1]
	parentParts := parts[:len(parts)-1]

	if cmd := findCommandAt(m.Commands, parentParts, name); cmd != nil && len(cmd.Commands) > 0 {
		return filepath.Join(cliBase, docRel, "index.md")
	}

	return filepath.Join(cliBase, docRel+".md")
}
