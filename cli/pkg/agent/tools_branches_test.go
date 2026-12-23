package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gochat "gitlab.com/phpboyscout/go/chat"
	"gitlab.com/phpboyscout/go/errors"
)

// invalidJSON is a payload that fails json.Unmarshal into any of the tools'
// parameter structs (a bare array where an object is expected).
const invalidJSON = `[`

var errNoWrites = errors.New("no writes")

func noWrites(string, []byte) error { return errNoWrites }

func anyModule(string) error { return nil }

// dirToolFactories enumerates the constructors whose handler reads a "dir"
// argument and runs a fixed subprocess. Exercising them through the
// invalid-args and disallowed-path branches covers the otherwise-uncovered
// GoBuildTool/GoTestTool/LinterTool/GoModTidyTool wrappers without invoking a
// subprocess (which would need a network or external binary).
func dirToolFactories() map[string]func(afero.Fs, string) gochat.Tool {
	return map[string]func(afero.Fs, string) gochat.Tool{
		"go_build":    GoBuildTool,
		"go_test":     GoTestTool,
		"golangci":    LinterTool,
		"go_mod_tidy": func(afs afero.Fs, base string) gochat.Tool { return GoModTidyTool(afs, base, anyModule) },
	}
}

// TestDirTools_InvalidArguments covers the json.Unmarshal failure branch in
// each fixed-command directory tool (go_build/go_test/golangci_lint/go_mod_tidy).
func TestDirTools_InvalidArguments(t *testing.T) {
	t.Parallel()

	afs := afero.NewMemMapFs()
	require.NoError(t, afs.MkdirAll("/work", 0o755))

	for name, factory := range dirToolFactories() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tool := factory(afs, "/work")
			_, err := tool.Handler(context.Background(), json.RawMessage(invalidJSON))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "invalid arguments")
		})
	}
}

// TestDirTools_RejectsOutsidePath covers the ensurePathAllowed rejection branch
// in each fixed-command directory tool — the dir argument escapes basePath, so
// the handler errors before any subprocess is started.
func TestDirTools_RejectsOutsidePath(t *testing.T) {
	t.Parallel()

	afs := afero.NewMemMapFs()
	require.NoError(t, afs.MkdirAll("/work", 0o755))
	require.NoError(t, afs.MkdirAll("/elsewhere", 0o755))

	for name, factory := range dirToolFactories() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tool := factory(afs, "/work")
			args, err := json.Marshal(map[string]string{"dir": "/elsewhere"})
			require.NoError(t, err)

			_, err = tool.Handler(context.Background(), args)
			require.Error(t, err)
			assert.ErrorIs(t, err, ErrPathInvalid)
		})
	}
}

// TestGoBuildTool_SuccessOnTrivialModule drives the success path of
// createSingleDirTool through GoBuildTool against a dependency-free module, so
// it builds offline and deterministically. This and the go_test twin are the
// only tests that actually spawn the toolchain; both skip when `go` is absent.
func TestGoBuildTool_SuccessOnTrivialModule(t *testing.T) {
	// Not parallel: spawns a subprocess and uses the real OS filesystem.
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}

	base := t.TempDir()
	writeTrivialModule(t, base)

	tool := GoBuildTool(afero.NewOsFs(), base)

	args, err := json.Marshal(map[string]string{"dir": base})
	require.NoError(t, err)

	result, err := tool.Handler(context.Background(), args)
	require.NoError(t, err)
	assert.Equal(t, "Build successful", result)
}

// TestGoTestTool_SuccessOnTrivialModule mirrors the build test for go_test, so
// the GoTestTool wrapper's success path is exercised offline.
func TestGoTestTool_SuccessOnTrivialModule(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}

	base := t.TempDir()
	writeTrivialModule(t, base)

	tool := GoTestTool(afero.NewOsFs(), base)

	args, err := json.Marshal(map[string]string{"dir": base})
	require.NoError(t, err)

	result, err := tool.Handler(context.Background(), args)
	require.NoError(t, err)
	assert.Equal(t, "Tests passed", result)
}

// writeTrivialModule lays down a minimal, dependency-free Go module so the
// toolchain tools run offline.
func writeTrivialModule(t *testing.T, dir string) {
	t.Helper()

	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "go.mod"),
		[]byte("module trivial\n\ngo 1.21\n"),
		0o600,
	))
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "main.go"),
		[]byte("package main\n\nfunc main() {}\n"),
		0o600,
	))
}

// TestTruncateOutput_Empty covers the early-return branch for empty subprocess
// output.
func TestTruncateOutput_Empty(t *testing.T) {
	t.Parallel()

	assert.Empty(t, truncateOutput(nil))
	assert.Empty(t, truncateOutput([]byte{}))
}

// TestReadFileTool_InvalidArguments covers the json.Unmarshal failure branch in
// ReadFileTool.
func TestReadFileTool_InvalidArguments(t *testing.T) {
	t.Parallel()

	tool := ReadFileTool(afero.NewMemMapFs(), "/project")
	_, err := tool.Handler(context.Background(), json.RawMessage(invalidJSON))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid arguments")
}

// TestReadFileTool_MissingFile covers the afero.ReadFile error branch (path is
// allowed but the file does not exist).
func TestReadFileTool_MissingFile(t *testing.T) {
	t.Parallel()

	afs := afero.NewMemMapFs()
	require.NoError(t, afs.MkdirAll("/project", 0o755))

	tool := ReadFileTool(afs, "/project")
	args, err := json.Marshal(map[string]string{"path": "/project/absent.txt"})
	require.NoError(t, err)

	_, err = tool.Handler(context.Background(), args)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to read file")
}

// TestWriteFileTool_InvalidArguments covers the json.Unmarshal failure branch
// in WriteFileTool.
func TestWriteFileTool_InvalidArguments(t *testing.T) {
	t.Parallel()

	tool := WriteFileTool(afero.NewMemMapFs(), "/project", noWrites)
	_, err := tool.Handler(context.Background(), json.RawMessage(invalidJSON))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid arguments")
}

// TestWriteFileTool_WriteError: the path is allowed and the writer refuses it,
// so the model is told why.
func TestWriteFileTool_WriteError(t *testing.T) {
	t.Parallel()

	tool := WriteFileTool(afero.NewMemMapFs(), "/project", noWrites)
	args, err := json.Marshal(map[string]string{"path": "/project/out.txt", "content": "x"})
	require.NoError(t, err)

	_, err = tool.Handler(context.Background(), args)
	require.Error(t, err)
	assert.ErrorIs(t, err, errNoWrites)
}

// TestListDirTool_InvalidArguments covers the json.Unmarshal failure branch in
// ListDirTool.
func TestListDirTool_InvalidArguments(t *testing.T) {
	t.Parallel()

	tool := ListDirTool(afero.NewMemMapFs(), "/project")
	_, err := tool.Handler(context.Background(), json.RawMessage(invalidJSON))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid arguments")
}

// TestListDirTool_MissingDir covers the afero.ReadDir error branch.
func TestListDirTool_MissingDir(t *testing.T) {
	t.Parallel()

	afs := afero.NewMemMapFs()
	require.NoError(t, afs.MkdirAll("/project", 0o755))

	tool := ListDirTool(afs, "/project")
	args, err := json.Marshal(map[string]string{"path": "/project/absent"})
	require.NoError(t, err)

	_, err = tool.Handler(context.Background(), args)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to list directory")
}

// TestReadFilesTool_InvalidArguments covers the json.Unmarshal failure branch
// in ReadFilesTool.
func TestReadFilesTool_InvalidArguments(t *testing.T) {
	t.Parallel()

	tool := ReadFilesTool(afero.NewMemMapFs(), "/project")
	_, err := tool.Handler(context.Background(), json.RawMessage(invalidJSON))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid arguments")
}

// TestReadFilesTool_MissingFileReportedInline covers the afero.ReadFile error
// branch inside the batch loop (allowed path, but the file is absent), which is
// reported inline rather than failing the whole call.
func TestReadFilesTool_MissingFileReportedInline(t *testing.T) {
	t.Parallel()

	afs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(afs, "/project/a.go", []byte("package a"), 0o644))

	tool := ReadFilesTool(afs, "/project")
	args, err := json.Marshal(map[string][]string{"paths": {"/project/a.go", "/project/absent.go"}})
	require.NoError(t, err)

	result, err := tool.Handler(context.Background(), args)
	require.NoError(t, err)

	out, ok := result.(string)
	require.True(t, ok)
	assert.Contains(t, out, "package a")
	assert.Contains(t, out, "===== /project/absent.go =====")
	assert.Contains(t, out, "error:")
}

// TestTreeTool_InvalidArguments covers the json.Unmarshal failure branch in
// TreeTool.
func TestTreeTool_InvalidArguments(t *testing.T) {
	t.Parallel()

	tool := TreeTool(afero.NewMemMapFs(), "/project")
	_, err := tool.Handler(context.Background(), json.RawMessage(invalidJSON))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid arguments")
}

// TestTreeTool_Truncates covers the >maxTreeEntries truncation branch.
func TestTreeTool_Truncates(t *testing.T) {
	t.Parallel()

	afs := afero.NewMemMapFs()
	for i := range maxTreeEntries + 10 {
		p := filepath.Join("/project", "f"+strconv.Itoa(i)+".txt")
		require.NoError(t, afero.WriteFile(afs, p, []byte("x"), 0o644))
	}

	tool := TreeTool(afs, "/project")
	args, err := json.Marshal(map[string]string{"path": "/project"})
	require.NoError(t, err)

	result, err := tool.Handler(context.Background(), args)
	require.NoError(t, err)

	out, ok := result.(string)
	require.True(t, ok)
	assert.Contains(t, out, "truncated at")
}

// TestGoGetTool_InvalidArguments covers the json.Unmarshal failure branch in
// GoGetTool.
func TestGoGetTool_InvalidArguments(t *testing.T) {
	t.Parallel()

	tool := GoGetTool(afero.NewMemMapFs(), "/project", anyModule)
	_, err := tool.Handler(context.Background(), json.RawMessage(invalidJSON))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid arguments")
}

// TestGoGetTool_RejectsOutsidePath covers the ensurePathAllowed rejection
// branch in GoGetTool (dir escapes basePath, before validation/exec).
func TestGoGetTool_RejectsOutsidePath(t *testing.T) {
	t.Parallel()

	afs := afero.NewMemMapFs()
	require.NoError(t, afs.MkdirAll("/work", 0o755))
	require.NoError(t, afs.MkdirAll("/elsewhere", 0o755))

	tool := GoGetTool(afs, "/work", anyModule)
	args, err := json.Marshal(map[string]string{"package": "github.com/spf13/cobra", "dir": "/elsewhere"})
	require.NoError(t, err)

	_, err = tool.Handler(context.Background(), args)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPathInvalid)
}

// TestQueryUserTool_InvalidArguments covers the json.Unmarshal failure branch
// in QueryUserTool.
func TestQueryUserTool_InvalidArguments(t *testing.T) {
	t.Parallel()

	tool := QueryUserTool(func(context.Context, string, []string) (string, error) { return "", nil })
	_, err := tool.Handler(context.Background(), json.RawMessage(invalidJSON))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid arguments")
}

// The module tools ask before they start anything, naming the folder relative
// to the project.
func TestModuleTools_StopWhenRefused(t *testing.T) {
	t.Parallel()

	afs := afero.NewMemMapFs()
	refused := errors.New("go.mod is sealed")

	for name, factory := range map[string]func(ModuleCheck) gochat.Tool{
		"go_get":      func(c ModuleCheck) gochat.Tool { return GoGetTool(afs, "/work", c) },
		"go_mod_tidy": func(c ModuleCheck) gochat.Tool { return GoModTidyTool(afs, "/work", c) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var asked string

			tool := factory(func(relDir string) error {
				asked = relDir

				return refused
			})

			_, err := tool.Handler(t.Context(), json.RawMessage(`{"dir":"/work/sub","package":"example.com/x"}`))
			require.ErrorIs(t, err, refused)
			assert.Equal(t, "sub", asked)
		})
	}
}

// A base path reached through a symlink still gives the writer a path inside
// the project, or no .gtb/ignore rule would match it.
func TestWriteFileTool_NamesThePathInsideASymlinkedProject(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	base := filepath.Join(dir, "link")
	require.NoError(t, os.Mkdir(filepath.Join(dir, "real"), 0o750))
	require.NoError(t, os.Symlink(filepath.Join(dir, "real"), base))

	var wrote string

	tool := WriteFileTool(afero.NewOsFs(), base, func(relPath string, _ []byte) error {
		wrote = relPath

		return nil
	})

	args, err := json.Marshal(map[string]string{"path": filepath.Join(base, "pkg", "a.go"), "content": "x"})
	require.NoError(t, err)

	_, err = tool.Handler(t.Context(), args)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join("pkg", "a.go"), wrote)
}

// --fix would rewrite files past the write tool's checks.
func TestLinterTool_NeverFixes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in linter is a shell script")
	}

	bin, work := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "golangci-lint"), []byte("#!/bin/sh\necho \"$@\" > ran\n"), 0o755))
	t.Setenv("PATH", bin)

	args, err := json.Marshal(map[string]string{"dir": work})
	require.NoError(t, err)

	_, err = LinterTool(afero.NewOsFs(), work).Handler(t.Context(), args)
	require.NoError(t, err)

	ran, err := os.ReadFile(filepath.Join(work, "ran"))
	require.NoError(t, err)
	assert.Equal(t, "run\n", string(ran))
}
