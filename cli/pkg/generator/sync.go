package generator

import (
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
)

// syncDerivedFromManifest is the one function that brings a project's
// generated files into line with its manifest: the derived fields an older
// manifest lacks, the root command, the entry point, version package and
// generate directives beside it (#84), the signing-owned files and the adapter
// files (chat, forge, the framework links, the chat defaults bundle). Every writer of
// the manifest runs it (regenerate, enable/disable, enable signing, attach),
// so no command leaves a tree that needs a regenerate to build (spec 0197
// D7).
//
// The derived fields are recorded before anything renders, so the render
// reads them and a later hash persistence that re-reads the manifest from
// disk keeps them.
func (g *Generator) syncDerivedFromManifest(m *Manifest) error {
	if err := g.refuseAKeptRootThatWeakensSigning(*m); err != nil {
		return err
	}

	if _, err := featureSpecs(templates.Descriptions, m.Properties.Features); err != nil {
		return err
	}

	if err := g.syncDerivedManifestFields(m); err != nil {
		return err
	}

	g.warnAboutManifest(m)
	g.noteDormantMCPPaths(*m)

	if err := g.renderFrameworkFiles(m); err != nil {
		return err
	}

	// After every generated Go file is on disk, so the imports the seed reads
	// are this run's (spec 0200 D2).
	return g.seedGoMod(g.config.Path, manifestModulePath(*m), resolveGoVersion(m.Version.Go), g.currentVersion(),
		usesReleaseManifestTool(m.ReleaseSource.Backend, m.ReleaseSource.Type, m.Properties.Signing, g.rotationAuthorityWired(g.config.Path)))
}

func (g *Generator) renderFrameworkFiles(m *Manifest) error {
	if err := g.regenerateRootCommand(*m); err != nil {
		return err
	}

	if err := g.syncSkeletonGoFiles(*m); err != nil {
		return err
	}

	if err := g.syncSigningFiles(*m); err != nil {
		return err
	}

	g.warnKeptSigningPosture(*m)

	return g.syncAdapterFiles(m)
}

// syncChangeFromManifest is syncDerivedFromManifest for a command that has
// changed m, and not written it yet. The command rewrites framework files as its
// job, so only content the manifest on disk would not have rendered is reported.
func (g *Generator) syncChangeFromManifest(m *Manifest) error {
	prior, err := g.priorFrameworkFiles()
	if err != nil {
		g.props.Logger.Debug("could not tell gtb's own changes from edits; every rewritten file is reported", "error", err)
	}

	g.conflicts.prior = prior

	return g.syncDerivedFromManifest(m)
}

// priorFrameworkFiles renders the framework files from the manifest on disk
// into memory, keyed by project-relative path.
func (g *Generator) priorFrameworkFiles() (map[string][]byte, error) {
	m, err := g.loadManifest()
	if err != nil {
		return nil, err
	}

	if _, err := deriveMissingManifestFields(m); err != nil {
		return nil, err
	}

	staged := newStagedFS(g.writable())
	quiet := *g.props
	quiet.Logger, quiet.FS = logger.NewNoop(), readOnly(staged, &refusedWrites)

	held, log := g.props, g.conflicts
	g.props, g.conflicts = &quiet, conflictLog{}
	err = g.renderFrameworkFiles(m)
	g.props, g.conflicts = held, log

	if err != nil {
		return nil, err
	}

	prior := make(map[string][]byte, len(staged.written))

	for path := range staged.written {
		content, err := afero.ReadFile(staged.layer, path)
		if err != nil {
			return nil, errors.Wrapf(err, "reading the earlier %s", path)
		}

		prior[g.relProjectPath(path)] = content
	}

	return prior, nil
}

// warnAboutManifest logs what ManifestWarnings has to say, once per run, on
// every path that writes the manifest.
func (g *Generator) warnAboutManifest(m *Manifest) {
	for _, w := range ManifestWarnings(m) {
		g.props.Logger.Warn(w)
	}
}
