package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/invopop/jsonschema"
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/redact"

	gochat "gitlab.com/phpboyscout/go/chat"
)

var (
	ErrBuildFailed        = errors.NewSentinel("gtb.agent.build_failed", "build failed")
	ErrTestFailed         = errors.NewSentinel("gtb.agent.test_failed", "tests failed")
	ErrGoGetFailed        = errors.NewSentinel("gtb.agent.go_get_failed", "go get failed")
	ErrLinterFailed       = errors.NewSentinel("gtb.agent.linter_failed", "lint issues found")
	ErrGoModTidyFailed    = errors.NewSentinel("gtb.agent.go_mod_tidy_failed", "go mod tidy failed")
	ErrPathInvalid        = errors.NewSentinel("gtb.agent.path_invalid", "path is outside of allowed directory")
	ErrInvalidPackageName = errors.NewSentinel("gtb.agent.invalid_package_name", "invalid package name")
)

var goGetPackagePattern = regexp.MustCompile(`^[a-zA-Z0-9_./@][a-zA-Z0-9_\-./@]*$`)

const maxSymlinkDepth = 255

// outputHeadLines and outputTailLines cap the number of subprocess-output
// lines folded into wrapped errors. Addresses L-1 from
// docs/development/reports/security-audit-2026-04-17.md — prevents a
// tool that emits a large stderr from flooding the AI context. The
// retained head+tail is additionally routed through redact.String so a
// secret embedded in subprocess output (e.g. a token echoed by `go get`
// or a failing test) is scrubbed before the text reaches an AI provider,
// completing the L-1 follow-up.
const (
	outputHeadLines = 50
	outputTailLines = 50
)

// truncateOutput returns a bounded, credential-redacted head+tail
// representation of b suitable for embedding in error messages that flow
// back to an AI provider. When the line count is within the head+tail
// budget the full (still redacted) output is returned; otherwise the
// middle is elided.
func truncateOutput(b []byte) string {
	if len(b) == 0 {
		return ""
	}

	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) <= outputHeadLines+outputTailLines {
		return redact.String(strings.Join(lines, "\n"))
	}

	omitted := len(lines) - outputHeadLines - outputTailLines

	var sb strings.Builder

	sb.WriteString(strings.Join(lines[:outputHeadLines], "\n"))
	fmt.Fprintf(&sb, "\n… [omitted %d line(s)] …\n", omitted)
	sb.WriteString(strings.Join(lines[len(lines)-outputTailLines:], "\n"))

	return redact.String(sb.String())
}

// symlinksResolver holds state for component-by-component symlink resolution.
type symlinksResolver struct {
	lstater     afero.Lstater
	reader      afero.LinkReader
	resolved    string
	linksUsed   int
	maxSymlinks int
}

// resolveComponent processes a single path component, following symlinks if needed.
// It returns the updated components slice and index, or an error.
func (r *symlinksResolver) resolveComponent(components []string, i int) ([]string, int, error) {
	comp := components[i]
	candidate := filepath.Join(r.resolved, comp)

	info, lstatCalled, lstatErr := r.lstater.LstatIfPossible(candidate)
	if lstatErr != nil {
		// Path doesn't exist — append remaining components as-is
		for j := i; j < len(components); j++ {
			if components[j] != "" {
				r.resolved = filepath.Join(r.resolved, components[j])
			}
		}

		return components, len(components), nil
	}

	if !lstatCalled || info.Mode()&fs.ModeSymlink == 0 {
		r.resolved = candidate

		return components, i, nil
	}

	return r.followSymlink(candidate, components, i)
}

func (r *symlinksResolver) followSymlink(candidate string, components []string, i int) ([]string, int, error) {
	r.linksUsed++
	if r.linksUsed > r.maxSymlinks {
		return nil, 0, errors.New("too many levels of symlinks")
	}

	target, readErr := r.reader.ReadlinkIfPossible(candidate)
	if readErr != nil {
		return nil, 0, errors.Wrap(readErr, "failed to read symlink")
	}

	targetComponents := strings.Split(filepath.Clean(target), string(filepath.Separator))

	if filepath.IsAbs(target) {
		r.resolved = string(filepath.Separator)
	}

	remaining := make([]string, 0, len(targetComponents)+len(components)-i-1)
	remaining = append(remaining, targetComponents...)
	remaining = append(remaining, components[i+1:]...)

	return remaining, -1, nil
}

// resolveSymlinks resolves symlinks in the given path using the provided filesystem.
// If the filesystem doesn't support symlink operations (e.g., MemMapFs),
// the absolute path is returned unchanged.
func resolveSymlinks(afs afero.Fs, p string) (string, error) {
	absPath, err := filepath.Abs(p)
	if err != nil {
		return "", errors.Wrap(err, "failed to resolve absolute path")
	}

	lstater, hasLstat := afs.(afero.Lstater)
	reader, hasReadlink := afs.(afero.LinkReader)

	if !hasLstat || !hasReadlink {
		return absPath, nil
	}

	r := &symlinksResolver{
		lstater:     lstater,
		reader:      reader,
		resolved:    string(filepath.Separator),
		maxSymlinks: maxSymlinkDepth,
	}

	components := strings.Split(filepath.Clean(absPath), string(filepath.Separator))

	for i := 0; i < len(components); i++ {
		if components[i] == "" {
			continue
		}

		var resolveErr error

		components, i, resolveErr = r.resolveComponent(components, i)
		if resolveErr != nil {
			return "", resolveErr
		}
	}

	return r.resolved, nil
}

// isPathAllowed resolves symlinks in both paths via the provided filesystem
// and checks that the requested path falls within the base path. It returns
// the resolved absolute path on success.
func isPathAllowed(afs afero.Fs, basePath, requestedPath string) (string, error) {
	absBase, err := filepath.Abs(basePath)
	if err != nil {
		return "", errors.Wrap(err, "failed to resolve absolute base path")
	}

	absReq, err := filepath.Abs(requestedPath)
	if err != nil {
		return "", errors.Wrap(err, "failed to resolve absolute requested path")
	}

	realBase, err := resolveSymlinks(afs, absBase)
	if err != nil {
		return "", errors.Wrap(err, "failed to evaluate symlinks in base path")
	}

	realReq, err := resolveSymlinks(afs, absReq)
	if err != nil {
		// File may not exist yet (write operations) — resolve parent
		parentDir := filepath.Dir(absReq)

		realParent, parentErr := resolveSymlinks(afs, parentDir)
		if parentErr != nil {
			return "", errors.Wrap(parentErr, "failed to evaluate symlinks in parent directory")
		}

		realReq = filepath.Join(realParent, filepath.Base(absReq))
	}

	if !strings.HasPrefix(realReq, realBase+string(filepath.Separator)) && realReq != realBase {
		return "", ErrPathInvalid
	}

	return realReq, nil
}

func ensurePathAllowed(afs afero.Fs, basePath, targetPath string) (string, error) {
	return isPathAllowed(afs, basePath, targetPath)
}

// relativeToBase names a resolved path relative to the resolved base path.
func relativeToBase(afs afero.Fs, basePath, resolved string) (string, error) {
	base, err := isPathAllowed(afs, basePath, basePath)
	if err != nil {
		return "", err
	}

	rel, err := filepath.Rel(base, resolved)

	return rel, errors.Wrap(err, "failed to name the path relative to the project")
}

func checkModule(afs afero.Fs, basePath, resolvedDir string, allowed ModuleCheck) error {
	relDir, err := relativeToBase(afs, basePath, resolvedDir)
	if err != nil {
		return err
	}

	return allowed(relDir)
}

func createSingleDirTool(name, description, successMsg string, command []string, failureErr error, afs afero.Fs, basePath string, allowed ModuleCheck) gochat.Tool {
	return gochat.Tool{
		Name:        name,
		Description: description,
		Parameters: jsonschema.Reflect(struct {
			Dir string `json:"dir" jsonschema:"description=The directory to run the command in"`
		}{}),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var params struct {
				Dir string `json:"dir"`
			}
			if err := json.Unmarshal(args, &params); err != nil {
				return nil, errors.Wrap(err, "invalid arguments")
			}

			resolvedDir, err := ensurePathAllowed(afs, basePath, params.Dir)
			if err != nil {
				return nil, err
			}

			if allowed != nil {
				if err := checkModule(afs, basePath, resolvedDir, allowed); err != nil {
					return nil, err
				}
			}

			//nolint:gosec // G204: argv is a fixed dev-tool allow-list (go build/test, golangci-lint) plus an operator-sanctioned dir, never raw model output
			cmd := exec.CommandContext(ctx, command[0], command[1:]...)
			cmd.Dir = resolvedDir

			output, err := cmd.CombinedOutput()
			if err != nil {
				// Distinguish a non-zero *exit* (the tool ran and reported
				// problems — e.g. lint issues) from a failure to *start* the
				// process (missing binary, permission denied). Only the former
				// maps to failureErr; the latter has no output, so wrapping it
				// in failureErr would surface an empty "lint issues found" and
				// hide the real "executable file not found" cause.
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) {
					return nil, errors.Wrapf(err, "%s: failed to run %q", failureErr, command[0])
				}

				return nil, errors.Wrapf(failureErr, "\n%s", truncateOutput(output))
			}

			return successMsg, nil
		},
	}
}

// ReadFileTool returns a tool for reading file content.
func ReadFileTool(afs afero.Fs, basePath string) gochat.Tool {
	return gochat.Tool{
		Name:        "read_file",
		Description: "Reads the content of a file at the given path.",
		Parameters: jsonschema.Reflect(struct {
			Path string `json:"path" jsonschema:"description=The absolute path to the file to read"`
		}{}),
		Handler: func(_ context.Context, args json.RawMessage) (any, error) {
			var params struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(args, &params); err != nil {
				return nil, errors.Wrap(err, "invalid arguments")
			}

			resolvedPath, err := ensurePathAllowed(afs, basePath, params.Path)
			if err != nil {
				return nil, err
			}

			content, err := afero.ReadFile(afs, resolvedPath)
			if err != nil {
				return nil, errors.Wrap(err, "failed to read file")
			}

			return string(content), nil
		},
	}
}

// FileWriter writes a file named relative to the base path, symlinks resolved,
// or says why it will not. The model reads the error.
type FileWriter func(relPath string, content []byte) error

// ModuleCheck says why go get and go mod tidy may not run in a folder named
// relative to the base path, or returns nil.
type ModuleCheck func(relDir string) error

// WriteFileTool returns a tool for writing content to a file through write,
// which decides whether the file may be changed.
func WriteFileTool(afs afero.Fs, basePath string, write FileWriter) gochat.Tool {
	return gochat.Tool{
		Name:        "write_file",
		Description: "Writes content to a file at the given path, creating it if it doesn't exist. Refuses a file that belongs to the project's author, and says so.",
		Parameters: jsonschema.Reflect(struct {
			Path    string `json:"path" jsonschema:"description=The absolute path to the file"`
			Content string `json:"content" jsonschema:"description=The content to write"`
		}{}),
		Handler: func(_ context.Context, args json.RawMessage) (any, error) {
			var params struct {
				Path    string `json:"path"`
				Content string `json:"content"`
			}
			if err := json.Unmarshal(args, &params); err != nil {
				return nil, errors.Wrap(err, "invalid arguments")
			}

			resolvedPath, err := ensurePathAllowed(afs, basePath, params.Path)
			if err != nil {
				return nil, err
			}

			relPath, err := relativeToBase(afs, basePath, resolvedPath)
			if err != nil {
				return nil, err
			}

			if err := write(relPath, []byte(params.Content)); err != nil {
				return nil, errors.Wrap(err, "failed to write file")
			}

			return fmt.Sprintf("Successfully wrote to %s", params.Path), nil
		},
	}
}

// ListDirTool returns a tool for listing directory contents.
func ListDirTool(afs afero.Fs, basePath string) gochat.Tool {
	return gochat.Tool{
		Name:        "list_dir",
		Description: "Lists the files and subdirectories in a given directory.",
		Parameters: jsonschema.Reflect(struct {
			Path string `json:"path" jsonschema:"description=The absolute path to the directory"`
		}{}),
		Handler: func(_ context.Context, args json.RawMessage) (any, error) {
			var params struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(args, &params); err != nil {
				return nil, errors.Wrap(err, "invalid arguments")
			}

			resolvedPath, err := ensurePathAllowed(afs, basePath, params.Path)
			if err != nil {
				return nil, err
			}

			entries, err := afero.ReadDir(afs, resolvedPath)
			if err != nil {
				return nil, errors.Wrap(err, "failed to list directory")
			}

			var result []string

			for _, entry := range entries {
				name := entry.Name()
				if entry.IsDir() {
					name += "/"
				}

				result = append(result, name)
			}

			return strings.Join(result, "\n"), nil
		},
	}
}

// ReadFilesTool returns a tool for reading several files in a single call, so
// the agent doesn't spend a round-trip per file. Each file's content is
// returned under a header; a path that can't be read is reported inline rather
// than failing the whole batch.
func ReadFilesTool(afs afero.Fs, basePath string) gochat.Tool {
	return gochat.Tool{
		Name:        "read_files",
		Description: "Reads the contents of several files in one call, each under a '===== <path> =====' header. Prefer this over multiple read_file calls when you need more than one file.",
		Parameters: jsonschema.Reflect(struct {
			Paths []string `json:"paths" jsonschema:"description=The absolute paths of the files to read"`
		}{}),
		Handler: func(_ context.Context, args json.RawMessage) (any, error) {
			var params struct {
				Paths []string `json:"paths"`
			}
			if err := json.Unmarshal(args, &params); err != nil {
				return nil, errors.Wrap(err, "invalid arguments")
			}

			var sb strings.Builder

			for _, p := range params.Paths {
				resolvedPath, err := ensurePathAllowed(afs, basePath, p)
				if err != nil {
					fmt.Fprintf(&sb, "===== %s =====\nerror: %v\n\n", p, err)

					continue
				}

				content, err := afero.ReadFile(afs, resolvedPath)
				if err != nil {
					fmt.Fprintf(&sb, "===== %s =====\nerror: %v\n\n", p, err)

					continue
				}

				fmt.Fprintf(&sb, "===== %s =====\n%s\n\n", p, content)
			}

			return sb.String(), nil
		},
	}
}

// maxTreeEntries caps the tree tool's output so a large directory can't flood
// the AI context.
const maxTreeEntries = 500

// TreeTool returns a tool that lists a directory and all its subdirectories
// recursively in a single call, as sorted relative paths. It saves the agent
// from walking the layout one folder at a time with list_dir.
func TreeTool(afs afero.Fs, basePath string) gochat.Tool {
	return gochat.Tool{
		Name:        "tree",
		Description: "Lists a directory and all its subdirectories recursively, as sorted relative paths (directories end with '/'), in one call. Prefer this over repeated list_dir calls to learn the project layout.",
		Parameters: jsonschema.Reflect(struct {
			Path string `json:"path" jsonschema:"description=The absolute path to the directory to walk"`
		}{}),
		Handler: func(_ context.Context, args json.RawMessage) (any, error) {
			var params struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(args, &params); err != nil {
				return nil, errors.Wrap(err, "invalid arguments")
			}

			resolvedPath, err := ensurePathAllowed(afs, basePath, params.Path)
			if err != nil {
				return nil, err
			}

			var paths []string

			walkErr := afero.Walk(afs, resolvedPath, func(p string, info fs.FileInfo, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}

				rel, relErr := filepath.Rel(resolvedPath, p)
				if relErr != nil {
					return relErr
				}

				if rel == "." {
					return nil
				}

				if info.IsDir() {
					rel += "/"
				}

				paths = append(paths, rel)

				return nil
			})
			if walkErr != nil {
				return nil, errors.Wrap(walkErr, "failed to walk directory")
			}

			sort.Strings(paths)

			truncated := false

			if len(paths) > maxTreeEntries {
				paths = paths[:maxTreeEntries]
				truncated = true
			}

			out := strings.Join(paths, "\n")
			if truncated {
				out += fmt.Sprintf("\n… [truncated at %d entries] …", maxTreeEntries)
			}

			return out, nil
		},
	}
}

// GoBuildTool returns a tool for running 'go build ./...'.
func GoBuildTool(afs afero.Fs, basePath string) gochat.Tool {
	return createSingleDirTool(
		"go_build",
		"Runs 'go build ./...' in the specified directory to check for compilation errors.",
		"Build successful",
		[]string{"go", "build", "./..."},
		ErrBuildFailed,
		afs,
		basePath,
		nil,
	)
}

// GoTestTool returns a tool for running 'go test ./...'.
func GoTestTool(afs afero.Fs, basePath string) gochat.Tool {
	return createSingleDirTool(
		"go_test",
		"Runs 'go test ./...' in the specified directory to check for test failures.",
		"Tests passed",
		[]string{"go", "test", "./..."},
		ErrTestFailed,
		afs,
		basePath,
		nil,
	)
}

// GoGetTool returns a tool for running 'go get' where allowed lets it.
func GoGetTool(afs afero.Fs, basePath string, allowed ModuleCheck) gochat.Tool {
	return gochat.Tool{
		Name:        "go_get",
		Description: "Runs 'go get <package>' to add or update dependencies.",
		Parameters: jsonschema.Reflect(struct {
			Package string `json:"package" jsonschema:"description=The package to get (e.g. github.com/spf13/cobra)"`
			Dir     string `json:"dir" jsonschema:"description=The directory to run the command in"`
		}{}),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var params struct {
				Package string `json:"package"`
				Dir     string `json:"dir"`
			}
			if err := json.Unmarshal(args, &params); err != nil {
				return nil, errors.Wrap(err, "invalid arguments")
			}

			resolvedDir, err := ensurePathAllowed(afs, basePath, params.Dir)
			if err != nil {
				return nil, err
			}

			if err := checkModule(afs, basePath, resolvedDir, allowed); err != nil {
				return nil, err
			}

			// Validate params.Package to prevent command injection. A
			// leading '-' is rejected explicitly so the argument cannot
			// be mistaken for a flag and injected into the `go get`
			// subprocess (e.g. "-modcacherw" or a future value-carrying
			// flag), even though the character class would otherwise
			// permit it.
			if !goGetPackagePattern.MatchString(params.Package) {
				return nil, errors.Wrap(ErrInvalidPackageName, params.Package)
			}

			//nolint:gosec // G204: fixed "go get" argv plus a validated package arg (no leading '-', restricted char class), never raw model output
			cmd := exec.CommandContext(ctx, "go", "get", params.Package)
			cmd.Dir = resolvedDir

			output, err := cmd.CombinedOutput()
			if err != nil {
				return nil, errors.Wrapf(ErrGoGetFailed, "%s\nOutput: %s", err, truncateOutput(output))
			}

			return fmt.Sprintf("Successfully got %s", params.Package), nil
		},
	}
}

// LinterTool returns a tool for running 'golangci-lint run'. It never fixes,
// because --fix would rewrite files past the write tool's checks.
func LinterTool(afs afero.Fs, basePath string) gochat.Tool {
	return createSingleDirTool(
		"golangci_lint",
		"Runs 'golangci-lint run' in the specified directory to report lint issues. It changes nothing.",
		"Linting passed (no issues)",
		[]string{"golangci-lint", "run"},
		ErrLinterFailed,
		afs,
		basePath,
		nil,
	)
}

// GoModTidyTool returns a tool for running 'go mod tidy' where allowed lets it.
func GoModTidyTool(afs afero.Fs, basePath string, allowed ModuleCheck) gochat.Tool {
	return createSingleDirTool(
		"go_mod_tidy",
		"Runs 'go mod tidy' in the specified directory to clean up go.mod and go.sum.",
		"Go mod tidy successful",
		[]string{"go", "mod", "tidy"},
		ErrGoModTidyFailed,
		afs,
		basePath,
		allowed,
	)
}
