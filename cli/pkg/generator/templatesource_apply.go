package generator

// Applying resolved template overlays on top of the embedded skeleton, in
// manifest (layer) order with last-writer-wins, recording per-source hashes
// and the resolved pin (SHA for git, fingerprint for local) back into each
// source entry. Overlay output participates in the existing hash/conflict and
// .gtb/ignore machinery exactly as embedded files do (D8); a `replaces:`
// suppression has already removed the relevant embedded files from the walk
// before this runs.

import (
	"maps"
	"slices"

	"gitlab.com/phpboyscout/go/errors"
)

// resolveAllSources resolves every source to a readable tree + descriptor +
// pin, preserving manifest (layer) order. A single source failing to resolve
// is fatal for the run — a missing/offline source must not silently produce a
// different output.
func (g *Generator) resolveAllSources(sources []TemplateSource) ([]*resolvedSource, error) {
	resolved := make([]*resolvedSource, 0, len(sources))

	for i := range sources {
		rs, err := g.resolveTemplateSource(sources[i])
		if err != nil {
			return nil, errors.Wrapf(err, "template source %q", sourceLabel(sources[i]))
		}

		resolved = append(resolved, rs)
	}

	return resolved, nil
}

// collectSuppressedPrefixes unions the suppressed embedded path prefixes across
// all resolved sources' descriptors (D3). Order does not matter — suppression
// is a set applied before the overlay layers.
func collectSuppressedPrefixes(resolved []*resolvedSource) []string {
	prefixes := make([]string, 0, len(resolved))
	for _, rs := range resolved {
		prefixes = append(prefixes, suppressedPrefixes(rs.descriptor)...)
	}

	return prefixes
}

// overlayRender is every source's rendered files, in manifest order, with the
// index of the source that wins each path: the last one to supply it (D6).
type overlayRender struct {
	files   [][]renderedOverlayFile
	winners map[string]int
}

// supplies reports whether an overlay writes the file at relPath, which the
// embedded skeleton then leaves to it. Writing both in turn would make the
// second write look like an edit of the first.
func (o overlayRender) supplies(relPath string) bool {
	_, ok := o.winners[relPath]

	return ok
}

// renderOverlays renders every source before anything is written. A path a rule
// covers has no winner, so nobody writes it.
func (g *Generator) renderOverlays(destPath string, data any, rules *IgnoreRules, sources []TemplateSource, resolved []*resolvedSource) (overlayRender, error) {
	out := overlayRender{files: make([][]renderedOverlayFile, len(sources)), winners: map[string]int{}}
	contractData := toOverlayContractData(data)

	for i, source := range sources {
		rs, label := resolved[i], sourceLabel(source)

		files, err := renderOverlay(rs.fs, rs.root, destPath, contractData)
		if err != nil {
			return overlayRender{}, errors.Wrapf(err, "template source %q", label)
		}

		out.files[i] = files

		for _, f := range files {
			if rules.IsIgnored(f.relPath) {
				g.props.Logger.Debug("ignored by .gtb/ignore", "path", f.relPath)
				g.conflicts.recordIgnored(f.relPath)

				continue
			}

			if prev, ok := out.winners[f.relPath]; ok {
				g.props.Logger.Info("overlay source overrides earlier source",
					"path", f.relPath, "source", label, "overrides", sourceLabel(sources[prev]))
			}

			out.winners[f.relPath] = i
		}
	}

	return out, nil
}

// applyOverlays writes the rendered overlay files through the existing
// hash/conflict machinery, each path once, recording its hash under the winning
// source's own Hashes map. The returned slice is the input sources updated with
// the resolved SHA/fingerprint and the per-source hashes.
func (g *Generator) applyOverlays(destPath string, storedHashes, collectedHashes map[string]string, sources []TemplateSource, resolved []*resolvedSource, overlays overlayRender) []TemplateSource {
	updated := make([]TemplateSource, len(sources))

	for i, incoming := range sources {
		src := incoming
		srcHashes := make(map[string]string, len(overlays.files[i]))

		for _, f := range overlays.files[i] {
			if winner, ok := overlays.winners[f.relPath]; !ok || winner != i {
				continue
			}

			hash, err := g.writeOverlayFile(destPath, f, storedHashes)
			if err != nil {
				g.props.Logger.Warn("skipped overlay", "path", f.relPath, "error", err)

				continue
			}

			g.conflicts.annotate(f.relPath, "template source "+sourceLabel(src)+" supplies this file and its version was not applied. "+
				"Merge the two by hand, or answer yes to it in gtb regenerate project")

			recordSkeletonHash(srcHashes, f.relPath, hash)
			recordSkeletonHash(collectedHashes, f.relPath, hash)
		}

		// Record the pin and per-source hashes back onto the entry.
		src.Resolved = resolved[i].resolvedSHA
		src.Fingerprint = resolved[i].fingerprint
		src.Hashes = srcHashes

		// Warn on local-source drift: the recorded fingerprint differs from
		// the tree we just read (O5). Only meaningful on regenerate, where the
		// incoming entry already carries a fingerprint.
		g.warnLocalDrift(incoming, resolved[i])

		updated[i] = src
	}

	return updated
}

// warnLocalDrift logs a warning when a local source's recorded fingerprint
// (from a prior generation) no longer matches the current on-disk tree.
func (g *Generator) warnLocalDrift(incoming TemplateSource, rs *resolvedSource) {
	if incoming.Type != TemplateSourceLocal || incoming.Fingerprint == "" {
		return
	}

	if incoming.Fingerprint != rs.fingerprint {
		g.props.Logger.Warn(
			"local template source has drifted since last generation (fingerprint changed); regenerated output reflects the current on-disk tree",
			"source", sourceLabel(incoming),
		)
	}
}

// writeOverlayFile writes one rendered overlay file through the same
// conflict-checked write path embedded files use, so a user-edited overlay
// output is protected identically (D8). It returns the written content hash.
func (g *Generator) writeOverlayFile(destPath string, f renderedOverlayFile, storedHashes map[string]string) (string, error) {
	fullPath := joinProjectPath(destPath, f.relPath)

	return g.renderPreRenderedSkeletonFile(fullPath, f.relPath, f.content, storedHashes)
}

// removeStrandedSuppressed cleans up the tracked files a `replaces:` descriptor
// now suppresses, so an incremental regenerate leaves no orphan from an earlier
// run. It runs after the overlays, and leaves the paths one of them supplied.
func (g *Generator) removeStrandedSuppressed(suppressed []string, storedHashes, collectedHashes map[string]string) error {
	for _, rel := range slices.Sorted(maps.Keys(storedHashes)) {
		if _, supplied := collectedHashes[rel]; supplied || !isSuppressed(rel, suppressed) {
			continue
		}

		if err := g.dropSkeletonFile(rel, storedHashes, "a template replaces it"); err != nil {
			return err
		}
	}

	return nil
}

// sourceLabel returns a stable human label for a source for logs and errors:
// its Name when set, else its Location.
func sourceLabel(ts TemplateSource) string {
	if ts.Name != "" {
		return ts.Name
	}

	return ts.Location
}
