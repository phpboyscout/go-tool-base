package steps_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/cli/test/e2e/support"
)

type generatorWorldKey struct{}

type generatorWorld struct {
	binaryPath string
	projectDir string
	stdout     string
	stderr     string
	exitCode   int
	// snapshot is the recorded project tree, relative path → SHA256, taken by
	// the "I record the state of the generated project" step.
	snapshot map[string]string
	// remembered holds file contents taken by "I remember the generated file".
	remembered map[string][]byte
	// existingDir is a directory holding files before generation, the way an
	// estate repository is created before a tool is scaffolded into it (#113).
	existingDir string
	// toolPath is the generated project's own binary, once built.
	toolPath string
	// templates is the scenario's git template server, if it has one.
	templates *templateGitServer
}

// isolatedEnv returns the environment for a gtb invocation: the real
// environment with HOME redirected at the scenario's own directory.
//
// Without this the generator steps resolve the *developer's* gtb config, and
// that silently changes which code path runs. `GenerateDocs` branches on
// whether an AI chat provider is configured: with none (CI) it writes
// boilerplate through writeDocFile and updates the commands index; with one
// configured but unreachable (a dev machine) the AI call fails and the legacy
// fallback runs instead, writing elsewhere and never touching the index. A
// defect on the first path is then invisible locally and red in CI — which is
// exactly how the commands-index hash bug reached a green `just ci` and failed
// the pipeline (!371). The cli and signal steps have always isolated HOME; the
// generator steps had not.
//
// Only gtb's *configuration* is isolated. Every build cache is pinned back to
// the real one, because they all live under HOME and letting them move makes
// each scenario pay for a cold cache:
//
//   - GOMODCACHE — every scaffolded project re-downloads its dependencies;
//   - GOCACHE — every compile starts from nothing;
//   - GOLANGCI_LINT_CACHE — the generator runs `golangci-lint run --fix` as
//     post-processing, and a cold lint cache costs ~11s *per scenario*. This one
//     is easy to miss: the Go caches are obvious, and lint is invisible until
//     the suite quietly takes four times as long.
//
// Measured: isolating HOME without pinning these took the generator suite from
// 193s to 809s, and the cost landed on every scenario that regenerates and none
// of the pure-CLI ones.
func (w *generatorWorld) isolatedEnv() []string {
	env := append(os.Environ(),
		"HOME="+isolatedHome(),
		// The scaffold tidies against this working tree, not the latest
		// release, so a template may reference framework API in the same MR
		// that adds it.
		generator.FrameworkReplaceEnv+"="+support.FrameworkRoot(),
	)

	for name, value := range sharedCaches() {
		env = append(env, name+"="+value)
	}

	if w.templates != nil {
		env = append(env, w.templates.env()...)
	}

	return env
}

// isolatedHome is created once per test binary and shared by every scenario.
//
// Per-scenario homes were the obvious first shape and cost about 11% of the
// suite's wall clock on CI, because a home accumulates warm state that a
// scaffold depends on and a fresh one throws away — the pinned caches above
// cover the expensive ones, but enumerating every cache a toolchain might keep
// under HOME is a losing game. Sharing one home warms that state exactly once,
// as the real HOME used to, while still keeping the developer's gtb config out
// of the run.
//
// Sharing is safe here because gtb writes a generated project's state into the
// project itself (.gtb/), not into HOME. The cli and signal steps keep a home
// per scenario, because those exercise commands that deliberately persist to
// ~/.<tool>/ and would leak across scenarios.
var isolatedHome = sync.OnceValue(func() string {
	dir, err := os.MkdirTemp("", "gtb-e2e-home-*")
	if err != nil {
		// Fall back to the real HOME rather than failing the suite; the run is
		// then less hermetic but still correct.
		return os.Getenv("HOME")
	}

	return dir
})

// sharedCaches resolves the cache locations once per test binary; resolving them
// per invocation would spawn `go env` for every gtb command the suite runs.
var sharedCaches = sync.OnceValue(func() map[string]string {
	resolved := map[string]string{}

	for _, name := range []string{"GOMODCACHE", "GOCACHE"} {
		out, err := exec.Command("go", "env", name).Output()
		if err != nil {
			continue
		}

		if v := strings.TrimSpace(string(out)); v != "" {
			resolved[name] = v
		}
	}

	// golangci-lint has no `go env` equivalent: honour an explicit override,
	// otherwise its documented default under the real HOME.
	if v := os.Getenv("GOLANGCI_LINT_CACHE"); v != "" {
		resolved["GOLANGCI_LINT_CACHE"] = v
	} else if home, err := os.UserHomeDir(); err == nil {
		resolved["GOLANGCI_LINT_CACHE"] = filepath.Join(home, ".cache", "golangci-lint")
	}

	// Skip the generator's golangci-lint pass by default.
	//
	// 38 of this suite's scenarios scaffold or regenerate a project, and each
	// paid a full cold lint: golangci-lint keys findings on absolute paths, and
	// every scenario generates into a fresh os.MkdirTemp, so sharing the cache
	// directory above warms nothing. That one step dominated the suite and is
	// what took it past the 25-minute CI ceiling.
	//
	// Nothing is lost by skipping it, and that is worth stating precisely: the
	// generator treats the pass as best-effort and only logs a Warn if it
	// fails, so no scenario has ever asserted the result. The 38 runs were cost
	// without signal. That generated output lints clean is a real property, and
	// one nothing currently holds — see the follow-up issue rather than
	// assuming this switch dropped it.
	if _, set := os.LookupEnv(generator.SkipLintEnv); !set {
		resolved[generator.SkipLintEnv] = "true"
	}

	return resolved
})

func getGeneratorWorld(ctx context.Context) *generatorWorld {
	return ctx.Value(generatorWorldKey{}).(*generatorWorld)
}

func initGeneratorSteps(ctx *godog.ScenarioContext) {
	ctx.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		return context.WithValue(ctx, generatorWorldKey{}, &generatorWorld{}), nil
	})

	ctx.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		w := getGeneratorWorld(ctx)
		if w.projectDir != "" {
			_ = os.RemoveAll(w.projectDir)
		}

		if w.templates != nil {
			w.templates.close()
		}

		return ctx, nil
	})

	ctx.Step(`^a gtb project with a "([^"]*)" command that has aliases, a required shorthand flag, and a pre-run hook$`,
		aGTBProjectWithACommandWithMetadata)
	ctx.Step(`^a freshly generated gtb project$`, aFreshlyGeneratedGTBProject)
	ctx.Step(`^I generate a gtb project with features "([^"]*)"$`, iGenerateAGTBProjectWithFeatures)
	ctx.Step(`^an existing repository holding "([^"]*)" with "([^"]*)"$`, anExistingRepositoryHolding)
	ctx.Step(`^I generate a gtb project with the flags "([^"]*)"$`, iGenerateAGTBProjectWithTheFlags)
	ctx.Step(`^I remember the generated "([^"]*)" file$`, iRememberTheGeneratedFile)
	ctx.Step(`^the generated "([^"]*)" file is unchanged$`, theGeneratedFileIsUnchanged)
	ctx.Step(`^I generate a gtb project with forge backend "([^"]*)" on host "([^"]*)"$`, iGenerateAGTBProjectWithForgeBackendOnHost)
	ctx.Step(`^I generate a gtb project with forge backend "([^"]*)" and no host$`, iGenerateAGTBProjectWithForgeBackendAndNoHost)
	ctx.Step(`^I generate a gtb project with forge backend "([^"]*)" and forge credentials "([^"]*)"$`, iGenerateAGTBProjectWithForgeBackendAndCredentials)
	ctx.Step(`^I generate a gtb project with features "([^"]*)" and chat providers "([^"]*)"$`, iGenerateAGTBProjectWithFeaturesAndChatProviders)
	ctx.Step(`^I generate a gtb project with features "([^"]*)", chat providers "([^"]*)" and chat default "([^"]*)"$`, iGenerateAGTBProjectWithFeaturesChatProvidersAndDefault)
	ctx.Step(`^I generate a gtb project with features "([^"]*)", chat providers "([^"]*)" and chat base URL "([^"]*)"$`, iGenerateAGTBProjectWithFeaturesChatProvidersAndBaseURL)
	ctx.Step(`^a gtb project with a "([^"]*)" command$`, aGTBProjectWithACommand)
	ctx.Step(`^I run gtb in the project with "([^"]*)"$`, iRunGTBInTheProjectWith)
	ctx.Step(`^I run gtb in the project with "([^"]*)" and no Go toolchain on PATH$`, iRunGTBInTheProjectWithoutAGoToolchain)
	ctx.Step(`^the project exit code is (\d+)$`, theProjectExitCodeIs)
	ctx.Step(`^the project exit code is not zero$`, theProjectExitCodeIsNotZero)
	ctx.Step(`^the generated "([^"]*)" file contains "([^"]*)"$`, theGeneratedFileContains)
	ctx.Step(`^the generated "([^"]*)" file sets "([^"]*)" to "([^"]*)"$`, theGeneratedFileSets)
	ctx.Step(`^the generated "([^"]*)" file does not contain "([^"]*)"$`, theGeneratedFileDoesNotContain)
	// The single-quoted forms take an expectation that itself carries double
	// quotes, such as a Go call with string arguments.
	ctx.Step(`^the generated "([^"]*)" file contains '([^']*)'$`, theGeneratedFileContains)
	ctx.Step(`^the generated "([^"]*)" file does not contain '([^']*)'$`, theGeneratedFileDoesNotContain)
	ctx.Step(`^the generated "([^"]*)" file exists$`, theGeneratedFileExists)
	ctx.Step(`^the generated "([^"]*)" file does not exist$`, theGeneratedFileDoesNotExist)
	ctx.Step(`^the project output contains "([^"]*)"$`, theProjectOutputContains)
	ctx.Step(`^the project output does not contain "([^"]*)"$`, theProjectOutputDoesNotContain)
	ctx.Step(`^the project manifest contains "([^"]*)"$`, theProjectManifestContains)
	ctx.Step(`^the project has a file "([^"]*)"$`, theProjectHasAFile)
	ctx.Step(`^the project's go\.mod requires go-tool-base "([^"]*)"$`, theProjectRequiresGoToolBase)
	ctx.Step(`^the project has a file "([^"]*)" holding '([^']*)'$`, theProjectHasAFileHolding)
	ctx.Step(`^I set the project manifest chat providers to none$`, iSetTheProjectManifestChatProvidersToNone)
	ctx.Step(`^I remove the line "([^"]*)" from the project manifest$`, iRemoveTheLineFromTheProjectManifest)
	ctx.Step(`^the project manifest sets the old properties\.mcp\.mode to "([^"]*)"$`, theProjectManifestSetsTheOldMCPMode)
	ctx.Step(`^the project manifest does not contain "([^"]*)"$`, theProjectManifestDoesNotContain)
	initTemplateGitSteps(ctx)
	ctx.Step(`^a local template overlay directory "([^"]*)" providing a "([^"]*)" file$`, aLocalTemplateOverlayDirectory)
	ctx.Step(`^I hand-edit the generated "([^"]*)" file$`, iHandEditTheGeneratedFile)
	ctx.Step(`^I break the generated "([^"]*)" file$`, iBreakTheGeneratedFile)
	ctx.Step(`^I give the generated "([^"]*)" command a hand-written run body$`, iGiveTheCommandAHandWrittenRunBody)
	ctx.Step(`^I write a flags hook adding "([^"]*)" with default "([^"]*)" to the generated "([^"]*)" command$`, iWriteAFlagsHook)
	ctx.Step(`^I build the generated project$`, iBuildTheGeneratedProject)
	ctx.Step(`^I run the built tool with "([^"]*)"$`, iRunTheBuiltToolWith)
	ctx.Step(`^I delete the generated "([^"]*)" file$`, iDeleteTheGeneratedFile)
	ctx.Step(`^I commit the generated project$`, iCommitTheGeneratedProject)
	ctx.Step(`^I record the state of the generated project$`, iRecordTheStateOfTheGeneratedProject)
	ctx.Step(`^the generated project is unchanged$`, theGeneratedProjectIsUnchanged)
}

// snapshotProject hashes every file in the project tree, keyed by its
// project-relative path. `.git` is skipped: the git-init step commits during
// scaffolding, and index/log churn is not the project's own state.
func snapshotProject(root string) (map[string]string, error) {
	files := map[string]string{}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}

		if d.IsDir() {
			if rel == ".git" {
				return filepath.SkipDir
			}

			return nil
		}

		content, readErr := os.ReadFile(path) //nolint:gosec // test-only: path is inside the scenario's temp project
		if readErr != nil {
			return readErr
		}

		files[filepath.ToSlash(rel)] = fmt.Sprintf("%x", sha256.Sum256(content))

		return nil
	})

	return files, err
}

func iRecordTheStateOfTheGeneratedProject(ctx context.Context) error {
	w := getGeneratorWorld(ctx)

	snapshot, err := snapshotProject(w.projectDir)
	if err != nil {
		return fmt.Errorf("snapshot project: %w", err)
	}

	w.snapshot = snapshot

	return nil
}

// theGeneratedProjectIsUnchanged compares the tree against the recorded
// snapshot and reports every difference, so a failure names the files rather
// than only that a count differed.
func theGeneratedProjectIsUnchanged(ctx context.Context) error {
	w := getGeneratorWorld(ctx)

	if w.snapshot == nil {
		return errors.New("no snapshot recorded: the scenario must record the project state first")
	}

	now, err := snapshotProject(w.projectDir)
	if err != nil {
		return fmt.Errorf("snapshot project: %w", err)
	}

	var changes []string

	for rel, before := range w.snapshot {
		switch after, present := now[rel]; {
		case !present:
			changes = append(changes, "removed: "+rel)
		case after != before:
			changes = append(changes, "rewritten: "+rel)
		}
	}

	for rel := range now {
		if _, present := w.snapshot[rel]; !present {
			changes = append(changes, "added: "+rel)
		}
	}

	if len(changes) > 0 {
		sort.Strings(changes)

		return fmt.Errorf("the project changed on a repeat run:\n  %s", strings.Join(changes, "\n  "))
	}

	return nil
}

// aGTBProjectWithACommandWithMetadata scaffolds a minimal-but-valid gtb
// project on disk whose `.gtb/manifest.yaml` describes a `deploy` command
// carrying aliases, a required shorthand flag, and a persistent pre-run hook.
// A deliberately stale cmd.go hash lets the scenario assert the hash is
// rewritten after add-flag regeneration.
func aGTBProjectWithACommandWithMetadata(ctx context.Context, command string) (context.Context, error) {
	w := getGeneratorWorld(ctx)

	dir, err := os.MkdirTemp("", "gtb-e2e-gen-*")
	if err != nil {
		return ctx, fmt.Errorf("create project dir: %w", err)
	}

	w.projectDir = dir

	if err := os.WriteFile(filepath.Join(dir, "go.mod"),
		[]byte("module example.com/test-project\n\ngo 1.24\n\nrequire gitlab.com/phpboyscout/go-tool-base v0.59.0\n"), 0o644); err != nil {
		return ctx, fmt.Errorf("write go.mod: %w", err)
	}

	if err := os.MkdirAll(filepath.Join(dir, "pkg", "cmd", "root"), 0o755); err != nil {
		return ctx, fmt.Errorf("mkdir root: %w", err)
	}

	rootCmd := `package root

import (
	"github.com/spf13/cobra"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func NewCmdRoot(props *props.Props) *cobra.Command {
	return &cobra.Command{Use: "test-project"}
}
`
	if err := os.WriteFile(filepath.Join(dir, "pkg", "cmd", "root", "cmd.go"), []byte(rootCmd), 0o644); err != nil {
		return ctx, fmt.Errorf("write root cmd.go: %w", err)
	}

	if err := os.MkdirAll(filepath.Join(dir, ".gtb"), 0o755); err != nil {
		return ctx, fmt.Errorf("mkdir .gtb: %w", err)
	}

	manifest := fmt.Sprintf(`properties:
  name: test-project
github:
  org: test-org
  repo: test-project
version:
  gtb: v0.0.0
commands:
- name: %s
  description: Deploy command
  aliases:
  - dep
  - ship
  persistent_pre_run: true
  hashes:
    cmd.go: stalehash
  flags:
  - name: target
    type: string
    description: Deployment target
    shorthand: t
    required: true
`, command)

	if err := os.WriteFile(filepath.Join(dir, ".gtb", "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		return ctx, fmt.Errorf("write manifest: %w", err)
	}

	// Generator scenarios drive the real gtb binary (./cmd/gtb), which disables
	// InitCmd and therefore runs generate/add-flag without an external config
	// file — unlike the InitCmd-enabled e2e framework binary.
	path, err := support.GeneratorBinaryPath()
	if err != nil {
		return ctx, fmt.Errorf("build gtb binary: %w", err)
	}

	w.binaryPath = path

	return ctx, nil
}

// aFreshlyGeneratedGTBProject scaffolds a real project with the gtb generator
// (the same binary the enable/disable verbs run against), so the manifest and
// generated root command are exactly what a user starts from.
func aFreshlyGeneratedGTBProject(ctx context.Context) (context.Context, error) {
	if err := scaffoldProject(ctx, "gtb-e2e-feat-*"); err != nil {
		return ctx, err
	}

	w := getGeneratorWorld(ctx)
	if w.exitCode != 0 {
		return ctx, fmt.Errorf("generate project exited %d\nstdout: %s\nstderr: %s", w.exitCode, w.stdout, w.stderr)
	}

	return ctx, nil
}

// iGenerateAGTBProjectWithFeatures scaffolds into a fresh directory with an
// explicit --features set, leaving the exit code for the scenario to assert.
// Unlike aFreshlyGeneratedGTBProject this is a When, not a Given: the generate
// invocation is the behaviour under test, so a rejected feature set has to reach
// the exit-code assertion instead of aborting the scenario.
func iGenerateAGTBProjectWithFeatures(ctx context.Context, features string) (context.Context, error) {
	return ctx, scaffoldProject(ctx, "gtb-e2e-featsel-*", "--features", features)
}

func iRememberTheGeneratedFile(ctx context.Context, relPath string) error {
	w := getGeneratorWorld(ctx)

	content, err := os.ReadFile(filepath.Join(w.projectDir, relPath))
	if err != nil {
		return fmt.Errorf("read %s: %w", relPath, err)
	}

	if w.remembered == nil {
		w.remembered = map[string][]byte{}
	}

	w.remembered[relPath] = content

	return nil
}

func theGeneratedFileIsUnchanged(ctx context.Context, relPath string) error {
	w := getGeneratorWorld(ctx)

	before, ok := w.remembered[relPath]
	if !ok {
		return fmt.Errorf("%s was not remembered", relPath)
	}

	after, err := os.ReadFile(filepath.Join(w.projectDir, relPath))
	if err != nil {
		return fmt.Errorf("read %s: %w", relPath, err)
	}

	if string(before) != string(after) {
		return fmt.Errorf("%s changed:\n--- before\n%s\n--- after\n%s", relPath, before, after)
	}

	return nil
}

// iGenerateAGTBProjectWithTheFlags passes any author-setting flags through,
// space separated, so a scenario can exercise a flag without a step per flag.
func iGenerateAGTBProjectWithTheFlags(ctx context.Context, flags string) (context.Context, error) {
	return ctx, scaffoldProject(ctx, "gtb-e2e-settings-*", strings.Fields(flags)...)
}

func iGenerateAGTBProjectWithForgeBackendOnHost(ctx context.Context, backend, host string) (context.Context, error) {
	return ctx, scaffoldProject(ctx, "gtb-e2e-backend-*", "--forge-backend", backend, "--host", host)
}

func iGenerateAGTBProjectWithForgeBackendAndNoHost(ctx context.Context, backend string) (context.Context, error) {
	return ctx, scaffoldProject(ctx, "gtb-e2e-backend-*", "--forge-backend", backend)
}

func iGenerateAGTBProjectWithForgeBackendAndCredentials(ctx context.Context, backend, credentials string) (context.Context, error) {
	return ctx, scaffoldProject(ctx, "gtb-e2e-backend-*", "--forge-backend", backend, "--forge-credentials", credentials)
}

func iGenerateAGTBProjectWithFeaturesAndChatProviders(ctx context.Context, features, providers string) (context.Context, error) {
	return ctx, scaffoldProject(ctx, "gtb-e2e-adapters-*", "--features", features, "--chat-providers="+providers)
}

func iGenerateAGTBProjectWithFeaturesChatProvidersAndDefault(ctx context.Context, features, providers, def string) (context.Context, error) {
	return ctx, scaffoldProject(ctx, "gtb-e2e-adapters-*", "--features", features, "--chat-providers="+providers, "--chat-default-provider", def)
}

func iGenerateAGTBProjectWithFeaturesChatProvidersAndBaseURL(ctx context.Context, features, providers, baseURL string) (context.Context, error) {
	return ctx, scaffoldProject(ctx, "gtb-e2e-adapters-*", "--features", features, "--chat-providers="+providers, "--chat-base-url", baseURL)
}

// scaffoldProject runs `generate project` into a fresh temp directory and
// records the binary path, project dir, output and exit code on the world. It
// returns an error only for a harness failure (binary build, temp dir) — a
// non-zero generate exit is recorded, not raised, so a caller can either assert
// on it or treat it as fatal.
func scaffoldProject(ctx context.Context, dirPattern string, extraArgs ...string) error {
	w := getGeneratorWorld(ctx)

	path, err := support.GeneratorBinaryPath()
	if err != nil {
		return fmt.Errorf("build gtb binary: %w", err)
	}

	w.binaryPath = path

	dir := w.existingDir
	if dir == "" {
		var err error

		if dir, err = os.MkdirTemp("", dirPattern); err != nil {
			return fmt.Errorf("create project dir: %w", err)
		}
	}

	w.projectDir = dir

	args := append([]string{
		"generate", "project",
		"--name", "feattool",
		"--repo", "acme/feattool",
		"--path", dir,
		"--no-git",
		"--ci",
	}, extraArgs...)

	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = w.isolatedEnv()

	recordRun(w, cmd)

	return nil
}

// anExistingRepositoryHolding writes a file into the directory the next
// generate runs in, so a scenario can generate into a repository that already
// has content.
func anExistingRepositoryHolding(ctx context.Context, relPath, content string) (context.Context, error) {
	w := getGeneratorWorld(ctx)

	if w.existingDir == "" {
		dir, err := os.MkdirTemp("", "gtb-e2e-existing-*")
		if err != nil {
			return ctx, fmt.Errorf("create existing repository dir: %w", err)
		}

		w.existingDir = dir
	}

	full := filepath.Join(w.existingDir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return ctx, fmt.Errorf("mkdir for %s: %w", relPath, err)
	}

	if err := os.WriteFile(full, []byte(content+"\n"), 0o644); err != nil {
		return ctx, fmt.Errorf("write %s: %w", relPath, err)
	}

	return ctx, nil
}

// recordRun executes cmd and folds its result onto the world: stdout, stderr and
// an exit code (-1 for a failure that carries none, e.g. the binary not running
// at all).
func recordRun(w *generatorWorld, cmd *exec.Cmd) {
	var stdout, stderr strings.Builder

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	w.stdout = stdout.String()
	w.stderr = stderr.String()

	var exitErr *exec.ExitError

	switch {
	case err == nil:
		w.exitCode = 0
	case errors.As(err, &exitErr):
		w.exitCode = exitErr.ExitCode()
	default:
		w.exitCode = -1
	}
}

// aGTBProjectWithACommand scaffolds a minimal-but-valid gtb project whose
// manifest describes a single, plain command (no aliases/flags/hooks). It is
// the lightweight fixture for MCP-exposure scenarios, which only need a command
// to gate and re-render.
func aGTBProjectWithACommand(ctx context.Context, command string) (context.Context, error) {
	w := getGeneratorWorld(ctx)

	dir, err := os.MkdirTemp("", "gtb-e2e-gen-*")
	if err != nil {
		return ctx, fmt.Errorf("create project dir: %w", err)
	}

	w.projectDir = dir

	if err := os.WriteFile(filepath.Join(dir, "go.mod"),
		[]byte("module example.com/test-project\n\ngo 1.24\n\nrequire gitlab.com/phpboyscout/go-tool-base v0.59.0\n"), 0o644); err != nil {
		return ctx, fmt.Errorf("write go.mod: %w", err)
	}

	if err := os.MkdirAll(filepath.Join(dir, "pkg", "cmd", "root"), 0o755); err != nil {
		return ctx, fmt.Errorf("mkdir root: %w", err)
	}

	rootCmd := `package root

import (
	"github.com/spf13/cobra"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func NewCmdRoot(props *props.Props) *cobra.Command {
	return &cobra.Command{Use: "test-project"}
}
`
	if err := os.WriteFile(filepath.Join(dir, "pkg", "cmd", "root", "cmd.go"), []byte(rootCmd), 0o644); err != nil {
		return ctx, fmt.Errorf("write root cmd.go: %w", err)
	}

	if err := os.MkdirAll(filepath.Join(dir, ".gtb"), 0o755); err != nil {
		return ctx, fmt.Errorf("mkdir .gtb: %w", err)
	}

	manifest := fmt.Sprintf(`properties:
  name: test-project
github:
  org: test-org
  repo: test-project
version:
  gtb: v0.0.0
commands:
- name: %s
  description: Publish command
`, command)

	if err := os.WriteFile(filepath.Join(dir, ".gtb", "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		return ctx, fmt.Errorf("write manifest: %w", err)
	}

	path, err := support.GeneratorBinaryPath()
	if err != nil {
		return ctx, fmt.Errorf("build gtb binary: %w", err)
	}

	w.binaryPath = path

	return ctx, nil
}

// iHandEditTheGeneratedFile appends a marker comment to a generated file so its
// on-disk content no longer matches the hash the manifest recorded — the drift
// that used to make `regenerate project` unable to finish (issue #13).
func iHandEditTheGeneratedFile(ctx context.Context, relPath string) error {
	return appendToGeneratedFile(ctx, relPath, "\n// hand-edited, do not clobber\n")
}

// iBreakTheGeneratedFile leaves the file invalid Go.
func iBreakTheGeneratedFile(ctx context.Context, relPath string) error {
	return appendToGeneratedFile(ctx, relPath, "\nfunc {\n")
}

func appendToGeneratedFile(ctx context.Context, relPath, text string) error {
	w := getGeneratorWorld(ctx)

	full := filepath.Join(w.projectDir, relPath)

	content, err := os.ReadFile(full)
	if err != nil {
		return fmt.Errorf("read %s: %w", relPath, err)
	}

	//nolint:gosec // test-only: full is derived from the scenario's own temp project dir
	return os.WriteFile(full, append(content, text...), 0o644)
}

// iGiveTheCommandAHandWrittenRunBody replaces the generated sentinel return in a
// command's main.go with real logic, which is how a developer turns a group from
// PURE into WORKING (spec 0190 D2).
//
// It is a distinct step from hand-editing a file because the distinction is the
// point: appending a comment leaves the run body untouched, so the group stays
// pure. Only a body expresses intent.
func iGiveTheCommandAHandWrittenRunBody(ctx context.Context, command string) error {
	w := getGeneratorWorld(ctx)

	relPath := filepath.Join("pkg", "cmd", command, "main.go")
	full := filepath.Join(w.projectDir, relPath)

	content, err := os.ReadFile(full)
	if err != nil {
		return fmt.Errorf("read %s: %w", relPath, err)
	}

	body := regexp.MustCompile(`return errorhandling\.Err\w+`)
	if !body.Match(content) {
		return fmt.Errorf("%s has no generated sentinel return to replace", relPath)
	}

	updated := body.ReplaceAll(content, []byte(`props.Logger.Info("my own implementation")

	return nil`))

	//nolint:gosec // test-only: full is derived from the scenario's own temp project dir
	return os.WriteFile(full, updated, 0o644)
}

func iWriteAFlagsHook(ctx context.Context, flag, value, command string) error {
	w := getGeneratorWorld(ctx)
	relPath := filepath.Join("pkg", "cmd", command, "main.go")
	full := filepath.Join(w.projectDir, relPath)

	content, err := os.ReadFile(full)
	if err != nil {
		return fmt.Errorf("read %s: %w", relPath, err)
	}

	src := string(content)

	for old, replacement := range map[string]string{
		"flags *pflag.FlagSet) {\n": fmt.Sprintf("flags *pflag.FlagSet) {\n\tflags.String(%q, %q, \"\")\n", flag, value),
		"return errorhandling.ErrNotImplemented": fmt.Sprintf(`value, err := opts.FlagSet.GetString(%q)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(props.GetIO().Out(), "%s=%%s changed=%%t\n", value, opts.FlagSet.Changed(%q))

	return err`, flag, flag, flag),
		"\t\"gitlab.com/phpboyscout/go/errorhandling\"\n": "",
		"\t\"context\"\n": "\t\"context\"\n\t\"fmt\"\n",
	} {
		if !strings.Contains(src, old) {
			return fmt.Errorf("%s has no %q to replace:\n%s", relPath, old, src)
		}

		src = strings.Replace(src, old, replacement, 1)
	}

	//nolint:gosec // test-only: full is derived from the scenario's own temp project dir
	return os.WriteFile(full, []byte(src), 0o644)
}

// iBuildTheGeneratedProject builds the scaffold against this working tree,
// which isolatedEnv has generation write into its go.mod as a replace.
func iBuildTheGeneratedProject(ctx context.Context) error {
	w := getGeneratorWorld(ctx)
	w.toolPath = filepath.Join(w.projectDir, "bin", "feattool")

	for _, args := range [][]string{
		{"mod", "tidy"},
		{"build", "-buildvcs=false", "-o", w.toolPath, "./cmd/feattool"},
	} {
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = w.projectDir
		cmd.Env = w.isolatedEnv()

		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, out)
		}
	}

	return nil
}

func iRunTheBuiltToolWith(ctx context.Context, args string) {
	w := getGeneratorWorld(ctx)

	cmd := exec.CommandContext(ctx, w.toolPath, append(strings.Fields(args), "--ci")...) //nolint:gosec // test-only: args from Gherkin steps
	cmd.Dir = w.projectDir
	cmd.Env = w.isolatedEnv()

	recordRun(w, cmd)
}

func iDeleteTheGeneratedFile(ctx context.Context, relPath string) error {
	w := getGeneratorWorld(ctx)

	return os.Remove(filepath.Join(w.projectDir, relPath))
}

func iCommitTheGeneratedProject(ctx context.Context) error {
	w := getGeneratorWorld(ctx)

	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "."},
		{"-c", "user.name=e2e", "-c", "user.email=e2e@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "test: commit"},
	} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = w.projectDir
		cmd.Env = w.isolatedEnv()

		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w\n%s", args[0], err, out)
		}
	}

	return nil
}

func iRunGTBInTheProjectWith(ctx context.Context, args string) context.Context {
	w := getGeneratorWorld(ctx)

	parts := strings.Fields(args)
	parts = append(parts, "--ci")

	cmd := exec.CommandContext(ctx, w.binaryPath, parts...) //nolint:gosec // test-only: args from Gherkin steps
	cmd.Dir = w.projectDir
	cmd.Env = w.isolatedEnv()

	recordRun(w, cmd)

	return ctx
}

// iRunGTBInTheProjectWithoutAGoToolchain runs gtb with a PATH that holds
// neither go nor golangci-lint: what a docs-only CI job or an image that only
// carries gtb looks like (spec 0200 D5).
func iRunGTBInTheProjectWithoutAGoToolchain(ctx context.Context, args string) context.Context {
	w := getGeneratorWorld(ctx)

	parts := strings.Fields(args)
	parts = append(parts, "--ci")

	cmd := exec.CommandContext(ctx, w.binaryPath, parts...) //nolint:gosec // test-only: args from Gherkin steps
	cmd.Dir = w.projectDir

	for _, kv := range w.isolatedEnv() {
		if !strings.HasPrefix(kv, "PATH=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}

	cmd.Env = append(cmd.Env, "PATH="+w.projectDir+"/no-tools")

	recordRun(w, cmd)

	return ctx
}

func theProjectExitCodeIs(ctx context.Context, expected int) error {
	w := getGeneratorWorld(ctx)
	if w.exitCode != expected {
		return fmt.Errorf("expected exit code %d, got %d\nstdout: %s\nstderr: %s",
			expected, w.exitCode, w.stdout, w.stderr)
	}

	return nil
}

func theProjectExitCodeIsNotZero(ctx context.Context) error {
	w := getGeneratorWorld(ctx)
	if w.exitCode == 0 {
		return fmt.Errorf("expected non-zero exit code, got 0\nstdout: %s\nstderr: %s", w.stdout, w.stderr)
	}

	return nil
}

func theGeneratedFileContains(ctx context.Context, relPath, substr string) error {
	w := getGeneratorWorld(ctx)

	content, err := os.ReadFile(filepath.Join(w.projectDir, relPath))
	if err != nil {
		return fmt.Errorf("read %s: %w", relPath, err)
	}

	if !strings.Contains(string(content), substr) {
		return fmt.Errorf("generated %q does not contain %q\ncontent:\n%s", relPath, substr, content)
	}

	return nil
}

// theGeneratedFileSets matches a struct field and its value on one line,
// whatever whitespace gofmt aligns between them.
func theGeneratedFileSets(ctx context.Context, relPath, field, value string) error {
	w := getGeneratorWorld(ctx)

	content, err := os.ReadFile(filepath.Join(w.projectDir, relPath))
	if err != nil {
		return fmt.Errorf("read %s: %w", relPath, err)
	}

	pattern := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(field) + `[ \t]+` + regexp.QuoteMeta(value) + `,?\s*$`)
	if !pattern.Match(content) {
		return fmt.Errorf("generated %q does not set %s to %s\ncontent:\n%s", relPath, field, value, content)
	}

	return nil
}

func theGeneratedFileDoesNotContain(ctx context.Context, relPath, substr string) error {
	w := getGeneratorWorld(ctx)

	content, err := os.ReadFile(filepath.Join(w.projectDir, relPath))
	if err != nil {
		return fmt.Errorf("read %s: %w", relPath, err)
	}

	if strings.Contains(string(content), substr) {
		return fmt.Errorf("generated %q unexpectedly contains %q\ncontent:\n%s", relPath, substr, content)
	}

	return nil
}

func theGeneratedFileExists(ctx context.Context, relPath string) error {
	w := getGeneratorWorld(ctx)

	if _, err := os.Stat(filepath.Join(w.projectDir, relPath)); err != nil {
		return fmt.Errorf("expected generated %q to exist: %w", relPath, err)
	}

	return nil
}

func theGeneratedFileDoesNotExist(ctx context.Context, relPath string) error {
	w := getGeneratorWorld(ctx)

	_, err := os.Stat(filepath.Join(w.projectDir, relPath))
	if err == nil {
		return fmt.Errorf("expected generated %q not to exist, but it does", relPath)
	}

	if !os.IsNotExist(err) {
		return fmt.Errorf("stat %s: %w", relPath, err)
	}

	return nil
}

func theProjectOutputContains(ctx context.Context, substr string) error {
	w := getGeneratorWorld(ctx)

	if !strings.Contains(w.stdout, substr) && !strings.Contains(w.stderr, substr) {
		return fmt.Errorf("expected project output to contain %q\nstdout: %s\nstderr: %s", substr, w.stdout, w.stderr)
	}

	return nil
}

func theProjectOutputDoesNotContain(ctx context.Context, substr string) error {
	w := getGeneratorWorld(ctx)

	if strings.Contains(w.stdout, substr) || strings.Contains(w.stderr, substr) {
		return fmt.Errorf("expected project output not to contain %q\nstdout: %s\nstderr: %s", substr, w.stdout, w.stderr)
	}

	return nil
}

// aLocalTemplateOverlayDirectory writes a bare local template-overlay folder
// (no gtb-template.yaml needed) inside the project at the given relative dir,
// containing a single templated file. The project can then add it as a
// local-folder source via `template add ./<dir>`.
func aLocalTemplateOverlayDirectory(ctx context.Context, dir, file string) error {
	w := getGeneratorWorld(ctx)

	overlayDir := filepath.Join(w.projectDir, dir)
	if err := os.MkdirAll(overlayDir, 0o755); err != nil {
		return fmt.Errorf("mkdir overlay %s: %w", dir, err)
	}

	if err := os.WriteFile(filepath.Join(overlayDir, file), []byte("overlay for {{ .Name }}\n"), 0o644); err != nil {
		return fmt.Errorf("write overlay file %s: %w", file, err)
	}

	return nil
}

func theProjectManifestContains(ctx context.Context, substr string) error {
	return manifestContains(ctx, substr, true)
}

// theProjectHasAFile stands in for a file the author commits by hand, such as
// a release key gtb checks for but never writes.
func theProjectHasAFile(ctx context.Context, rel string) error {
	return theProjectHasAFileHolding(ctx, rel, "placeholder")
}

func theProjectHasAFileHolding(ctx context.Context, rel, content string) error {
	path := filepath.Join(getGeneratorWorld(ctx).projectDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(rel), err)
	}

	return os.WriteFile(path, []byte(content+"\n"), 0o600)
}

func theProjectManifestDoesNotContain(ctx context.Context, substr string) error {
	return manifestContains(ctx, substr, false)
}

// iSetTheProjectManifestChatProvidersToNone rewrites the manifest's chat
// block to an explicit empty list, the way an author declaring "ai, but link
// no provider" would by hand.
func iSetTheProjectManifestChatProvidersToNone(ctx context.Context) error {
	w := getGeneratorWorld(ctx)
	path := filepath.Join(w.projectDir, ".gtb", "manifest.yaml")

	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}

	// "None" means no provider and, with it, no default: a default names one
	// of the linked providers, so the author's edit removes both (spec 0196 D3).
	block := regexp.MustCompile(`(?m)^  chat:\n    providers:\n(      - .*\n)+(    default:\n(      .*\n)+)?`)
	if !block.Match(content) {
		return fmt.Errorf("manifest has no chat.providers list to replace:\n%s", content)
	}

	rewritten := block.ReplaceAll(content, []byte("  chat:\n    providers: []\n"))

	return os.WriteFile(path, rewritten, 0o600) //nolint:gosec // G703: the path is the scenario's own scratch project
}

// theProjectManifestSetsTheOldMCPMode writes the field spec 0227 D8 moved
// onto the mcp feature, as a manifest from before the move carries it.
func theProjectManifestSetsTheOldMCPMode(ctx context.Context, mode string) error {
	project, err := os.OpenRoot(getGeneratorWorld(ctx).projectDir)
	if err != nil {
		return fmt.Errorf("open project: %w", err)
	}

	defer func() { _ = project.Close() }()

	const manifest = ".gtb/manifest.yaml"

	content, err := project.ReadFile(manifest)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}

	old := strings.Replace(string(content), "properties:\n", "properties:\n  mcp:\n    mode: "+mode+"\n", 1)
	if old == string(content) {
		return fmt.Errorf("no properties block in the manifest:\n%s", content)
	}

	return project.WriteFile(manifest, []byte(old), 0o600)
}

func iRemoveTheLineFromTheProjectManifest(ctx context.Context, line string) error {
	project, err := os.OpenRoot(getGeneratorWorld(ctx).projectDir)
	if err != nil {
		return fmt.Errorf("open project: %w", err)
	}

	defer func() { _ = project.Close() }()

	const manifest = ".gtb/manifest.yaml"

	content, err := project.ReadFile(manifest)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}

	lines := strings.Split(string(content), "\n")
	kept := slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.TrimSpace(l) == line })

	if len(kept) != len(lines)-1 {
		return fmt.Errorf("want one line %q in the manifest, found %d:\n%s", line, len(lines)-len(kept), content)
	}

	return project.WriteFile(manifest, []byte(strings.Join(kept, "\n")), 0o600)
}

func manifestContains(ctx context.Context, substr string, want bool) error {
	w := getGeneratorWorld(ctx)

	content, err := os.ReadFile(filepath.Join(w.projectDir, ".gtb", "manifest.yaml"))
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}

	got := strings.Contains(string(content), substr)
	if got != want {
		return fmt.Errorf("manifest contains(%q)=%v, want %v\nmanifest:\n%s", substr, got, want, content)
	}

	return nil
}

func theProjectRequiresGoToolBase(ctx context.Context, version string) error {
	return theProjectHasAFileHolding(ctx, "go.mod",
		"module example.com/test-project\n\ngo 1.24\n\nrequire gitlab.com/phpboyscout/go-tool-base "+version)
}
