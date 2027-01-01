package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stale = "# v0.9.0 (stale)\n"

// project is a repository with two releases, or one with no commits.
func project(t *testing.T, commits bool) string {
	t.Helper()

	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	require.NoError(t, err)

	if !commits {
		return dir
	}

	tree, err := repo.Worktree()
	require.NoError(t, err)

	author := &object.Signature{Name: "t", Email: "t@example.test", When: time.Now()}

	for _, release := range []struct{ message, tag string }{
		{"chore: start", ""}, {"feat: one", "v1.0.0"}, {"fix: two", "v1.0.1"},
	} {
		hash, err := tree.Commit(release.message, &git.CommitOptions{Author: author, AllowEmptyCommits: true})
		require.NoError(t, err)

		if release.tag == "" {
			continue
		}

		_, err = repo.CreateTag(release.tag, hash, nil)
		require.NoError(t, err)
	}

	return dir
}

// shallowClone has every tagged commit and not the one before them, because
// go-git fetches the tags too.
func shallowClone(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	_, err := git.PlainClone(dir, false, &git.CloneOptions{URL: project(t, true), Depth: 1})
	require.NoError(t, err)

	return dir
}

// generate runs the command line in dir, and returns the exit code and what it
// printed.
func generate(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Chdir(dir)

	var out, errOut bytes.Buffer

	code = run(append([]string{"generate"}, args...), &out, &errOut)

	return code, out.String(), errOut.String()
}

func TestGenerate_WritesTheChangelog(t *testing.T) {
	dir := project(t, true)

	code, _, stderr := generate(t, dir, "--output", "CHANGELOG.md")
	require.Zero(t, code, stderr)

	got, err := os.ReadFile(filepath.Join(dir, "CHANGELOG.md"))
	require.NoError(t, err)
	assert.Contains(t, string(got), "v1.0.1")
}

func TestGenerate_PrintsTheChangelog(t *testing.T) {
	code, stdout, stderr := generate(t, project(t, true))
	require.Zero(t, code, stderr)
	assert.Contains(t, stdout, "v1.0.1")
	assert.Empty(t, stderr)
}

func TestGenerate_FailsInAShallowClone(t *testing.T) {
	dir := shallowClone(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte(stale), 0o600))

	code, stdout, stderr := generate(t, dir, "--output", "CHANGELOG.md")
	assert.Equal(t, 1, code)
	assert.Equal(t, 1, strings.Count(stderr, "Error:"), stderr)
	assert.Contains(t, stderr, "git fetch --unshallow --tags")
	assert.Empty(t, stdout, "no usage text")

	got, err := os.ReadFile(filepath.Join(dir, "CHANGELOG.md"))
	require.NoError(t, err)
	assert.Equal(t, stale, string(got), "a failed run leaves the file alone")
}

func TestGenerate_FailsWhenTheFileCannotBeWritten(t *testing.T) {
	code, _, stderr := generate(t, project(t, true), "--output", filepath.Join("missing", "CHANGELOG.md"))
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "writing the changelog")
}

func TestGenerate_FailsOnAnUnknownSinceTag(t *testing.T) {
	code, _, stderr := generate(t, project(t, true), "--since", "v9.9.9", "--output", "CHANGELOG.md")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "v9.9.9")
}

func TestGenerate_SkipsOutsideARepository(t *testing.T) {
	dir := t.TempDir()

	code, _, stderr := generate(t, dir, "--output", "CHANGELOG.md")
	assert.Zero(t, code)
	assert.Contains(t, stderr, "changelog generation skipped")
	assert.NoFileExists(t, filepath.Join(dir, "CHANGELOG.md"))
}

func TestGenerate_PassesBeforeTheFirstCommit(t *testing.T) {
	dir := project(t, false)

	code, _, stderr := generate(t, dir, "--output", "CHANGELOG.md")
	require.Zero(t, code, stderr)
	assert.FileExists(t, filepath.Join(dir, "CHANGELOG.md"))
}
