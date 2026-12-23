package generator

// retiredSkeletonFiles are files the skeleton once rendered and no longer
// does. Regenerate removes each from a project that still has it as
// generated, because a stale one keeps working against its replacement: the
// releaser-pleaser workflow would run beside colophon's on every push (#110).
// The cask script went when cicd's homebrew-tap component took its job (#274).
var retiredSkeletonFiles = []string{
	".github/workflows/releaser-pleaser.yaml",
	"scripts/push-homebrew-cask.sh",
}

// retireSkeletonFiles removes the retired files whose content is still what
// the generator wrote, and their hashes. Any other is left with a warning.
func (g *Generator) retireSkeletonFiles(storedHashes map[string]string) {
	for _, rel := range retiredSkeletonFiles {
		if err := g.dropSkeletonFile(rel, storedHashes, "it is no longer generated"); err != nil {
			g.props.Logger.Warn("could not remove "+rel+", which is no longer generated", "error", err)
		}
	}
}

// dropSkeletonFile cleans up a skeleton file gtb has stopped writing, and
// forgets its hash once the file is gone.
func (g *Generator) dropSkeletonFile(rel string, storedHashes map[string]string, why string) error {
	if reachedThroughLink(g.props.FS, g.config.Path, rel) {
		g.props.Logger.Warn("leaving a file in place: one of its folders is a symbolic link", "path", rel, "reason", why)

		return nil
	}

	path := joinProjectPath(g.config.Path, rel)

	removed, err := g.files().cleanUp(path, storedHashes[rel])
	if err != nil {
		return err
	}

	if removed {
		g.props.Logger.Info("removed "+rel, "reason", why)
	}

	if exists, err := g.files().exists(path); err != nil || exists && !removed {
		return err
	}

	delete(storedHashes, rel)

	return nil
}
