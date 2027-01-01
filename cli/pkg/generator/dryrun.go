package generator

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
)

// DryRunResult contains the preview of planned file operations.
type DryRunResult struct {
	Created  []FilePreview `json:"created,omitempty"`
	Modified []FilePreview `json:"modified,omitempty"`
	Deleted  []string      `json:"deleted,omitempty"`
	// Actions describes non-file side effects the run would perform (e.g. the
	// post-generation git init/commit/push), surfaced as plain text lines.
	Actions []string `json:"actions,omitempty"`
}

// FilePreview represents a single file operation in a dry run.
type FilePreview struct {
	Path    string `json:"path"`
	Content []byte `json:"content,omitempty"`
	Diff    string `json:"diff,omitempty"`
}

// Print writes a human-readable preview of the dry-run result to w.
func (r *DryRunResult) Print(w io.Writer) {
	if len(r.Created) == 0 && len(r.Modified) == 0 && len(r.Deleted) == 0 && len(r.Actions) == 0 {
		_, _ = fmt.Fprintln(w, "No changes would be made.")

		return
	}

	r.printCreated(w)
	r.printModified(w)
	r.printDeleted(w)
	r.printActions(w)
}

// printCreated lists the files the run would create.
func (r *DryRunResult) printCreated(w io.Writer) {
	if len(r.Created) == 0 {
		return
	}

	_, _ = fmt.Fprintf(w, "Files to create: %d file(s) to create\n", len(r.Created))

	for _, f := range r.Created {
		_, _ = fmt.Fprintf(w, "  + %s\n", f.Path)
	}
}

// printModified lists the files the run would modify, with diffs.
func (r *DryRunResult) printModified(w io.Writer) {
	if len(r.Modified) == 0 {
		return
	}

	if len(r.Created) > 0 {
		_, _ = fmt.Fprintln(w)
	}

	_, _ = fmt.Fprintf(w, "Files to modify: %d file(s) to modify\n", len(r.Modified))

	for _, f := range r.Modified {
		_, _ = fmt.Fprintf(w, "  ~ %s\n", f.Path)

		if f.Diff != "" {
			_, _ = fmt.Fprintln(w, f.Diff)
		}
	}
}

func (r *DryRunResult) printDeleted(w io.Writer) {
	if len(r.Deleted) == 0 {
		return
	}

	if len(r.Created) > 0 || len(r.Modified) > 0 {
		_, _ = fmt.Fprintln(w)
	}

	_, _ = fmt.Fprintf(w, "Files to delete: %d file(s) to delete\n", len(r.Deleted))

	for _, path := range r.Deleted {
		_, _ = fmt.Fprintf(w, "  - %s\n", path)
	}
}

// printActions lists the non-file side effects the run would perform.
func (r *DryRunResult) printActions(w io.Writer) {
	if len(r.Actions) == 0 {
		return
	}

	if len(r.Created) > 0 || len(r.Modified) > 0 || len(r.Deleted) > 0 {
		_, _ = fmt.Fprintln(w)
	}

	_, _ = fmt.Fprintln(w, "Post-generation actions:")

	for _, a := range r.Actions {
		_, _ = fmt.Fprintf(w, "  * %s\n", a)
	}
}

// dryRunPostProcess defines post-processing commands to run on materialised
// files. Each entry is a command with arguments (e.g. []string{"go", "mod", "tidy"}).
type dryRunPostProcess struct {
	commands [][]string
}

// withDryRunOverlay swaps g.props.FS for an overlay filesystem, runs fn to
// generate files, then materialises the result to a temp directory, runs
// post-processing commands, and diffs the result against the original project.
func (g *Generator) withDryRunOverlay(ctx context.Context, projectPath string, fn func() error, pp *dryRunPostProcess) (*DryRunResult, error) {
	base, onDisk := g.writable(), g.onDisk()
	overlayFS := newStagedFS(base)

	defer g.swapFS(overlayFS)()

	if err := fn(); err != nil {
		return nil, err
	}

	// If running against a real OS filesystem and post-processing is requested,
	// materialise to a temp directory for accurate diffs.
	if onDisk && pp != nil && len(pp.commands) > 0 {
		return g.materialiseAndDiff(ctx, overlayFS, projectPath, pp)
	}

	// For in-memory filesystems (tests), skip materialisation.
	result, err := produceDryRunResult(base, overlayFS, projectPath)
	if err != nil {
		return nil, err
	}

	return result, result.addDeleted(overlayFS, projectPath)
}

// Preview runs edit on an overlay of the project and prints what it would
// change. edit must reach the project through the generator's Props.
func (g *Generator) Preview(ctx context.Context, edit func() error) error {
	var kept error

	result, err := g.withDryRunOverlay(ctx, g.config.Path, func() error {
		err := edit()
		if errors.Is(err, ErrCommandFileKept) {
			kept = err

			return nil
		}

		return err
	}, nil)
	if err != nil {
		return err
	}

	result.Print(g.props.GetIO().Out())

	return kept
}

// materialiseAndDiff copies the overlay content to a temp directory on disk,
// runs post-processing commands, then diffs the result against the original.
func (g *Generator) materialiseAndDiff(ctx context.Context, overlayFS *stagedFS, projectPath string, pp *dryRunPostProcess) (*DryRunResult, error) {
	tmpDir, err := os.MkdirTemp("", "gtb-dry-run-*")
	if err != nil {
		return nil, errors.Wrap(err, "failed to create temp directory for dry-run")
	}

	defer func() { _ = os.RemoveAll(tmpDir) }()

	g.props.Logger.Info("Materialising dry-run output for post-processing...")

	if err := g.materialiseOverlay(overlayFS, projectPath, tmpDir); err != nil {
		return nil, err
	}

	g.runDryRunPostProcessing(ctx, tmpDir, pp)

	g.props.Logger.Debug("Comparing post-processed output against original project...")

	// Diff the post-processed temp dir against the original project path.
	osFS := afero.NewOsFs()

	result, err := produceDryRunResult(osFS, osFS, projectPath, tmpDir)
	if err != nil {
		return nil, err
	}

	if err := result.addDeleted(overlayFS, projectPath); err != nil {
		return nil, err
	}

	g.props.Logger.Debug("dry run result", "created", len(result.Created), "modified", len(result.Modified), "deleted", len(result.Deleted))

	return result, nil
}

// addDeleted lists the files a staged run deletes from the project.
func (r *DryRunResult) addDeleted(staged *stagedFS, projectPath string) error {
	if len(staged.deleted) == 0 {
		return nil
	}

	return errors.Wrap(afero.Walk(staged.base, projectPath, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !staged.removes(path) {
			return err
		}

		rel, err := filepath.Rel(projectPath, path)
		r.Deleted = append(r.Deleted, rel)

		return err
	}), "listing the files to delete")
}

// materialiseOverlay copies all files from the overlay filesystem under
// projectPath into the target directory on the real OS filesystem.
func (g *Generator) materialiseOverlay(overlay *stagedFS, projectPath, targetDir string) error {
	return afero.Walk(overlay, projectPath, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		relPath, err := filepath.Rel(projectPath, path)
		if err != nil {
			return errors.Wrap(err, "failed to compute relative path")
		}

		destPath := filepath.Join(targetDir, relPath)

		if info.IsDir() {
			return os.MkdirAll(destPath, DefaultDirMode)
		}

		if overlay.removes(path) {
			return nil
		}

		content, err := afero.ReadFile(overlay, path)
		if err != nil {
			return errors.Wrapf(err, "failed to read overlay file %s", path)
		}

		if err := os.MkdirAll(filepath.Dir(destPath), DefaultDirMode); err != nil {
			return errors.Wrapf(err, "failed to create directory for %s", destPath)
		}

		g.props.Logger.Debug("materialising file", "path", relPath)

		return os.WriteFile(destPath, content, materialisedFileMode)
	})
}

// runDryRunPostProcessing runs the configured post-processing commands in the
// materialised temp directory. Failures are logged as warnings (non-fatal).
func (g *Generator) runDryRunPostProcessing(ctx context.Context, dir string, pp *dryRunPostProcess) {
	for _, cmdArgs := range pp.commands {
		if len(cmdArgs) == 0 {
			continue
		}

		g.props.Logger.Info(fmt.Sprintf("Dry run post-processing: %s", strings.Join(cmdArgs, " ")))

		if err := g.runDryRunCommand(ctx, dir, cmdArgs[0], cmdArgs[1:]...); err != nil {
			g.props.Logger.Warn("dry run post-processing failed", "command", cmdArgs[0], "error", err)
		}
	}
}

// runDryRunCommand is runSkeletonCommand without the output, which would name
// files in a temporary copy the reader never sees.
func (g *Generator) runDryRunCommand(ctx context.Context, dir, name string, args ...string) error {
	if g.runCommand != nil {
		_, err := g.runCommand(ctx, dir, name, args...)

		return err
	}

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir

	return cmd.Run()
}

// produceDryRunResult compares files between two filesystem locations and
// produces a DryRunResult describing what would change. When basePath and
// overlayPath differ (materialised mode), files are read from separate
// directory trees on the same filesystem.
const (
	// maxDryRunPaths is a base path and an overlay path.
	maxDryRunPaths = 2
	// materialisedFileMode is for the dry run's temporary copy, which only its
	// own post-processing reads.
	materialisedFileMode = 0o600
)

func produceDryRunResult(base, overlay afero.Fs, paths ...string) (*DryRunResult, error) {
	// One path is overlay mode, the same path on both filesystems. Two is
	// materialised mode: the original project, then the temp directory.
	if len(paths) == 0 || len(paths) > maxDryRunPaths {
		return nil, errors.New("produceDryRunResult requires 1 or 2 path arguments")
	}

	basePath, overlayPath := paths[0], paths[len(paths)-1]

	result := &DryRunResult{}

	err := afero.Walk(overlay, overlayPath, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		if info.IsDir() {
			return nil
		}

		return classifyFile(base, overlay, basePath, overlayPath, path, result)
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to walk overlay filesystem")
	}

	return result, nil
}

// classifyFile compares a single file between base and overlay, appending to
// the result as created or modified.
func classifyFile(base, overlay afero.Fs, basePath, overlayPath, path string, result *DryRunResult) error {
	relPath, err := filepath.Rel(overlayPath, path)
	if err != nil {
		return errors.Wrap(err, "failed to compute relative path")
	}

	overlayContent, err := afero.ReadFile(overlay, path)
	if err != nil {
		return errors.Wrap(err, "failed to read overlay file")
	}

	baseFilePath := filepath.Join(basePath, relPath)

	existsOnBase, err := afero.Exists(base, baseFilePath)
	if err != nil {
		return errors.Wrap(err, "failed to check base file existence")
	}

	if !existsOnBase {
		result.Created = append(result.Created, FilePreview{
			Path:    relPath,
			Content: overlayContent,
		})

		return nil
	}

	return classifyModifiedFile(base, relPath, baseFilePath, overlayContent, result)
}

// classifyModifiedFile checks whether an existing file has changed and, if so,
// generates a unified diff and appends it to the result.
func classifyModifiedFile(base afero.Fs, relPath, absPath string, overlayContent []byte, result *DryRunResult) error {
	baseContent, err := afero.ReadFile(base, absPath)
	if err != nil {
		return errors.Wrap(err, "failed to read base file")
	}

	if string(baseContent) == string(overlayContent) {
		return nil
	}

	diff, err := generateUnifiedDiff(relPath, baseContent, overlayContent)
	if err != nil {
		return errors.Wrap(err, "failed to generate diff")
	}

	result.Modified = append(result.Modified, FilePreview{
		Path: relPath,
		Diff: diff,
	})

	return nil
}

// generateUnifiedDiff produces a unified diff string between two byte slices.
func generateUnifiedDiff(path string, original, modified []byte) (string, error) {
	diff, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        difflib.SplitLines(string(original)),
		B:        difflib.SplitLines(string(modified)),
		FromFile: path + " (current)",
		ToFile:   path + " (incoming)",
		Context:  diffContextLines,
	})
	if err != nil {
		return "", errors.Wrap(err, "difflib failed")
	}

	return strings.TrimRight(diff, "\n"), nil
}
