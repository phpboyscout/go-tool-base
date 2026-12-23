package generator

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
)

// committedFunc reports which of a project's files are in its last commit
// exactly as they stand. An error says why git can answer for none of them.
type committedFunc func(ctx context.Context, projectPath string, files []string) (map[string]bool, error)

// hashBatch keeps a command line within what Windows accepts.
const hashBatch = 100

// inLastCommit compares blob ids rather than reading git status, which leaves
// out files marked assume-unchanged or skip-worktree.
func inLastCommit(ctx context.Context, projectPath string, files []string) (map[string]bool, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errors.New("git is not installed")
	}

	if _, err := gitOutput(ctx, projectPath, "rev-parse", "--is-inside-work-tree"); err != nil {
		return nil, errors.Wrap(err, "the project is not in a git repository git can read")
	}

	if _, err := gitOutput(ctx, projectPath, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		return nil, errors.New("the repository has no commit yet")
	}

	blobs, err := headBlobs(ctx, projectPath, files)
	if err != nil {
		return nil, err
	}

	committed := map[string]bool{}

	for batch := range slices.Chunk(regularFiles(projectPath, files, blobs), hashBatch) {
		out, err := gitOutput(ctx, projectPath, append([]string{"hash-object", "--"}, batch...)...)
		if err != nil {
			return nil, err
		}

		for i, id := range strings.Fields(string(out)) {
			committed[batch[i]] = id == blobs[filepath.ToSlash(batch[i])]
		}
	}

	return committed, nil
}

// headBlobs maps the files that are in HEAD to their blob ids, by path relative
// to the project.
func headBlobs(ctx context.Context, projectPath string, files []string) (map[string]string, error) {
	blobs := map[string]string{}

	for batch := range slices.Chunk(files, hashBatch) {
		out, err := gitOutput(ctx, projectPath, append([]string{"ls-tree", "-z", "HEAD", "--"}, batch...)...)
		if err != nil {
			return nil, err
		}

		// <mode> <type> <id>\t<path>
		for entry := range strings.SplitSeq(string(out), "\x00") {
			meta, path, found := strings.Cut(entry, "\t")
			if fields := strings.Fields(meta); found && len(fields) == 3 && fields[1] == "blob" {
				blobs[path] = fields[2]
			}
		}
	}

	return blobs, nil
}

// regularFiles are the ones worth hashing: in HEAD, and not a link, whose blob
// is its target's name.
func regularFiles(projectPath string, files []string, blobs map[string]string) []string {
	return slices.DeleteFunc(slices.Clone(files), func(file string) bool {
		info, err := os.Lstat(filepath.Join(projectPath, file))

		return err != nil || !info.Mode().IsRegular() || blobs[filepath.ToSlash(file)] == ""
	})
}

func gitOutput(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir

	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	out, err := cmd.Output()

	return out, errors.Wrapf(err, "git %s: %s", args[0], strings.TrimSpace(stderr.String()))
}
