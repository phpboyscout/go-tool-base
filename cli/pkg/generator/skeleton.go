package generator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"text/template"
	"time"

	"gitlab.com/phpboyscout/go/errorhandling"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"

	"github.com/dave/jennifer/jen"
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
)

//go:embed assets/skeleton/*
var skeletonAssets embed.FS

//go:embed all:assets/skeleton-github
var skeletonGitHubAssets embed.FS

//go:embed all:assets/skeleton-gitlab
var skeletonGitLabAssets embed.FS

type SkeletonConfig struct {
	Name                  string
	Repo                  string
	Host                  string
	Description           string
	Path                  string
	GoVersion             string // overrides autodetected version when set
	Features              []ManifestFeature
	Private               bool   // true if the repository requires authentication to access
	HelpType              string // "slack", "teams", or ""
	SlackChannel          string
	SlackTeam             string
	TeamsChannel          string
	TeamsTeam             string
	TelemetryEndpoint     string // populated from manifest telemetry.endpoint
	TelemetryOTelEndpoint string // populated from manifest telemetry.otel_endpoint
	EnvPrefix             string // environment variable prefix for config overrides
	// PluginKeys are plugin keys to embed, by file name, when the project
	// hosts plugins (spec 0223 D70).
	PluginKeys map[string][]byte
	// ConfigLayers declares which config-stack layers the project wires. Empty
	// inherits the framework default, which is what every project generated
	// before this field existed does.
	ConfigLayers []string
	// ConfigFormats are the config formats the tool links; ConfigFormat is its
	// own (spec 0204 D2).
	ConfigFormats []string
	ConfigFormat  string
	// ConfigSources are the declared config source slots (spec 0204 D15).
	ConfigSources []ManifestConfigSource
	// ConfigKeyCase is the config stack's key mode, folded or exact (spec 0209).
	ConfigKeyCase string
	// ConfigDir is the user directory's style, home or xdg (spec 0221).
	ConfigDir string
	// ConfigFileOnly are the keys no prefixed environment variable may set (spec 0214).
	ConfigFileOnly []string
	// ConfigNotFromProject are the keys no project-local config file may set (spec 0231).
	ConfigNotFromProject []string
	Signing              ManifestSigning   // self-update signature-verification posture (disabled by default)
	Chat                 ManifestChat      // chat providers the tool links (cmd/<name>/chat.go)
	Bootstrap            ManifestBootstrap // config-bootstrap lifecycle policy (auto-init / skip-config-check)
	Generator            ManifestGenerator // how gtb itself may work on the project (spec 0211)
	Homebrew             ManifestHomebrew  // the tap a release publishes its cask to (spec 0212)
	// MCPWithhold is the command paths the tool never publishes over MCP. It
	// has no flag or wizard page: gtb disable mcp <path> writes it (spec 0213).
	MCPWithhold []string
	// MCPEnable is the command paths gtb did not generate that the tool
	// publishes over MCP (spec 0232 D4).
	MCPEnable []string
	// UpdatePolicy is the generated tool's self-update posture baseline
	// (disabled / prompt / enabled). Empty leaves it unset so the framework
	// default (disabled) applies; wired into the generated root command's
	// props.Tool.UpdatePolicy. See https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0087-forced-update-feature.
	UpdatePolicy string
	// UpdateCheckInterval is the generated tool's baseline self-update-check
	// throttle as a Go duration string (e.g. "24h"). Empty leaves it unset so
	// the framework default (24h) applies; wired into the generated root
	// command's props.Tool.UpdateCheckInterval.
	UpdateCheckInterval string
	// CIComponentSource overrides the phpboyscout/cicd include base in the
	// scaffolded GitLab pipeline. Empty falls back to
	// DefaultCICDComponentSource. GitLab-only; ignored for GitHub projects.
	CIComponentSource string
	// Templates carries the custom template-overlay sources (in layer order)
	// through generation. The wizard/flags populate it and
	// writeSkeletonManifest persists it.
	Templates []TemplateSource
	// ForgeBackend is the forge the project is hosted on (spec 0195 D2 and
	// D4). Empty means not hosted: no forge feature, adapter or credential
	// wizard, and ModulePath must be given.
	ForgeBackend props.FeatureID
	// ForgeCredentials are further forges enabled for credential capture and
	// their adapter, without affecting the release source (spec 0195 D6).
	ForgeCredentials []props.FeatureID
	// ModulePath is the Go module path; empty derives <host>/<repo> for a
	// hosted project (spec 0195 D5).
	ModulePath string
	// ReleaseChannel is forge or static when the update feature is enabled
	// (spec 0195 D7, spec 0203 D1); empty falls back to the backend's source
	// type.
	ReleaseChannel string
	// ReleaseBaseURL is the static channel's location (spec 0203 D1), read
	// only when ReleaseChannel is static.
	ReleaseBaseURL string
}

// splitRepoPath splits a repository path on the last '/', returning the org
// (everything before) and repo name (everything after). This supports both
// simple GitHub paths ("org/repo") and deeply-nested GitLab group paths
// ("group/subgroup/repo").
func splitRepoPath(repo string) (org, repoName string, err error) {
	i := strings.LastIndex(repo, "/")
	if i <= 0 {
		return "", "", errors.Newf("invalid repository format: path must contain '/' with a non-empty org (e.g. org/repo)")
	}

	if i == len(repo)-1 {
		return "", "", errors.Newf("invalid repository format: repository name must not be empty (e.g. org/repo)")
	}

	return repo[:i], repo[i+1:], nil
}

// skeletonGenerateFile creates the pkg/cmd/root/generate.go file with the
// generate directives that fill the root's embedded assets: the docs tree
// the docs command reads from assets/docs, and CHANGELOG.md for the changelog
// command. Each is omitted when its feature is disabled. The paths are
// relative to the package directory, the way go generate runs them; the docs
// tool takes the project root and the assets directory relative to it.
func skeletonGenerateFile(disabledFeatures []string) *jen.File {
	f := jen.NewFile("root")
	f.HeaderComment("Code generated by gtb. DO NOT EDIT.")

	if !slices.Contains(disabledFeatures, "docs") {
		f.Comment("//go:generate go tool docs --project-root ../../.. --target-dir pkg/cmd/root/assets")
	}

	if !slices.Contains(disabledFeatures, "changelog") {
		f.Comment("//go:generate go tool changelog generate --output assets/CHANGELOG.md")
	}

	return f
}

func releaseProviderForHost(host string) string {
	if strings.Contains(host, "gitlab") {
		return "gitlab"
	}

	return "github"
}

// releaseProviderAccessor is a narrow interface for extracting the release
// provider from template data structs without brittle full-struct type assertions.
type releaseProviderAccessor interface {
	GetReleaseProvider() string
}

// forgeBackendAccessor is the sibling of releaseProviderAccessor for the
// backend, which chooses the CI skeleton (spec 0195 D8).
type forgeBackendAccessor interface {
	GetForgeBackend() props.FeatureID
}

// extractForgeBackend reads the backend from a data struct that carries one;
// a data type without it (a template contract) yields "" and the release
// provider decides the CI skeleton as before.
func extractForgeBackend(data any) props.FeatureID {
	if fb, ok := data.(forgeBackendAccessor); ok {
		return fb.GetForgeBackend()
	}

	return ""
}

// extractReleaseProvider reads the release provider from the data struct via
// the releaseProviderAccessor interface. Every caller passes a named type that
// implements it (skeletonTemplateData, TemplateContractData), so a non-matching
// value simply yields "".
func extractReleaseProvider(data any) string {
	if rp, ok := data.(releaseProviderAccessor); ok {
		return rp.GetReleaseProvider()
	}

	return ""
}

func (g *Generator) currentVersion() string {
	return g.props.Version.GetVersion()
}

// FrameworkReplaceEnv names a go-tool-base working tree the generated go.mod
// should replace the module with. Development only: the e2e suite sets it so a
// scaffold that references framework API newer than the latest release still
// tidies, and a developer sets it to test templates against a branch (the
// generator manual-test skill did this by hand). Never set it for a project
// you intend to publish; the directive says so in the file.
const FrameworkReplaceEnv = "GTB_FRAMEWORK_REPLACE"

func frameworkReplace() string {
	return os.Getenv(FrameworkReplaceEnv)
}

func resolveGoVersion(configured string) string {
	if configured != "" {
		return configured
	}

	return goVersionNumber(runtime.Version())
}

// goVersionNumber drops what a toolchain built with experiments adds after a
// space or a hyphen, which go.mod refuses.
func goVersionNumber(toolchain string) string {
	version := strings.TrimPrefix(toolchain, "go")
	if i := strings.IndexAny(version, " -"); i >= 0 {
		return version[:i]
	}

	return version
}

// resolveCIComponentSource returns the configured phpboyscout/cicd include
// base, falling back to the framework default when unset so a manifest with no
// ci block (or a hand-written one) still renders a complete pipeline.
func resolveCIComponentSource(configured string) string {
	if configured != "" {
		return configured
	}

	return DefaultCICDComponentSource
}

// SkipLintEnv opts a generation out of the golangci-lint pass.
//
// The pass is best-effort already — a failure is logged and generation
// continues — so skipping it changes no outcome a caller can observe, only how
// long a generation takes. That matters because it is by far the most expensive
// step: a full lint of a real Go project, and golangci-lint keys its findings
// cache on ABSOLUTE paths, so a project generated into a fresh directory is a
// cold cache however the cache directory is shared.
//
// It exists for the e2e suite, which scaffolds or regenerates a project in 38 of
// its scenarios and is asserting what the generator WRITES, not that
// golangci-lint approves of it. Lint-cleanliness of generated output is a
// property worth holding, but it is one scenario's job rather than every
// scenario's tax.
//
// Deliberately an environment variable and not a flag: the seven code paths that
// lint are reached from as many commands, and a switch for a test concern does
// not belong in a user's --help. It follows GTB_NON_INTERACTIVE's convention —
// the literal string "true", nothing else.
const SkipLintEnv = "GTB_SKIP_LINT"

// lintMode says whether the lint pass may rewrite files.
type lintMode int

const (
	// lintVerify runs golangci-lint and reports; nothing is rewritten. Every
	// verb that edits an existing project uses it, because --fix rewrites the
	// author's files as readily as gtb's (spec 0234 D8).
	lintVerify lintMode = iota
	// lintFix runs golangci-lint --fix, for a project generated into a new
	// folder, where gtb wrote every file.
	lintFix
)

func (m lintMode) args() []string {
	if m == lintFix {
		return []string{"run", "--fix"}
	}

	return []string{"run"}
}

// ErrLintLocked reports golangci-lint refusing to start because another
// instance holds its lock (two gtb runs at once, or a lint in another shell).
// It is not a finding about the project.
var ErrLintLocked = errors.NewSentinel("gtb.generator.lint_locked", "another golangci-lint is running; rerun when it has finished")

// lintLockMessage is the text golangci-lint prints when its lock is held.
const lintLockMessage = "parallel golangci-lint is running"

// defaultLintRetryDelay is how long the pass waits before its one retry when
// another lint holds the lock.
const defaultLintRetryDelay = 3 * time.Second

// runLinter runs golangci-lint over a generated project in the given mode
// unless [SkipLintEnv] says otherwise. Another lint holding the lock earns one
// retry after a short wait; a second collision is reported as ErrLintLocked
// rather than as a verification failure.
//
// Shared by generation and regeneration, which each carried their own copy of
// this block and would each have needed the same gate.
func (g *Generator) runLinter(ctx context.Context, path string, mode lintMode) error {
	if os.Getenv(SkipLintEnv) == "true" {
		g.props.Logger.Debug("Skipping golangci-lint pass", "reason", SkipLintEnv+"=true")

		return nil
	}

	g.props.Logger.Info("Running golangci-lint " + strings.Join(mode.args(), " ") + "...")

	out, err := g.runCapturedCommand(ctx, path, "golangci-lint", mode.args()...)
	if err == nil {
		return nil
	}

	if !strings.Contains(out, lintLockMessage) {
		g.props.Logger.Warn("Failed to run golangci-lint", "error", err)

		return err
	}

	delay := defaultLintRetryDelay
	if g.lintRetryDelay != nil {
		delay = *g.lintRetryDelay
	}

	g.props.Logger.Warn("another golangci-lint is running; waiting before one retry", "wait", delay)

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
	}

	out, err = g.runCapturedCommand(ctx, path, "golangci-lint", mode.args()...)
	if err == nil {
		return nil
	}

	if strings.Contains(out, lintLockMessage) {
		return errors.WithStack(ErrLintLocked)
	}

	g.props.Logger.Warn("Failed to run golangci-lint", "error", err)

	return err
}

// runCapturedCommand is runSkeletonCommand with the combined output returned
// as well as echoed, so a caller can recognise a message in it.
func (g *Generator) runCapturedCommand(ctx context.Context, dir, name string, args ...string) (string, error) {
	if g.runCommand != nil {
		out, err := g.runCommand(ctx, dir, name, args...)

		return string(out), err
	}

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = commandEnv(name, dir)

	// exec copies stdout and stderr on separate goroutines, so the shared
	// capture is serialised.
	capture := &lockedBuffer{}

	cmd.Stdout = io.MultiWriter(os.Stdout, capture)
	cmd.Stderr = io.MultiWriter(os.Stderr, capture)

	err := cmd.Run()

	return capture.String(), err
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// ErrProjectNotVerified is a generate or regenerate whose files were written
// but whose verification (go mod tidy, golangci-lint) failed. It carries
// ExitCodeNotVerified so a script can tell it from success (0) and from a
// usage error (2), and its message names the step (spec 0197 D10).
var ErrProjectNotVerified = errors.NewSentinel("gtb.generator.project_not_verified", "files were written but a verification step failed")

// ExitCodeNotVerified is the exit code of ErrProjectNotVerified. 2 is
// errorhandling.ExitCodeUsage, which the same commands already return for a
// bare or mistyped invocation.
const ExitCodeNotVerified = 3

// notVerified wraps the failed steps into ErrProjectNotVerified with its
// exit code, or returns nil when every step passed.
func notVerified(failed []string) error {
	if len(failed) == 0 {
		return nil
	}

	return errorhandling.WithExitCode(
		errors.WithHint(errors.Wrapf(ErrProjectNotVerified, "%s", strings.Join(failed, "; ")),
			"The files are in place. Fix the cause and run `go mod tidy` and `golangci-lint run --fix` yourself, or pass --no-verify to skip verification on a machine that cannot run it."),
		ExitCodeNotVerified)
}

// toolOnPath reports whether a verification tool can be run.
func (g *Generator) toolOnPath(name string) bool {
	lookPath := g.lookPath
	if lookPath == nil {
		if g.runCommand != nil {
			return true
		}

		lookPath = exec.LookPath
	}

	_, err := lookPath(name)

	return err == nil
}

// verifyTree runs go mod tidy and golangci-lint over the tree and
// returns the steps that failed, each with its reason. A tool that is not on
// PATH is a declined step with its reason, never an exec error: the tree is
// correct as emitted, and go.mod carries its direct requirements without tidy
// (spec 0200 D5). Nor is a tidy the author's own sealed rule rules out.
func (g *Generator) verifyTree(ctx context.Context, path string, mode lintMode) []string {
	failed := g.tidyModule(ctx, path)

	if !g.toolOnPath("golangci-lint") {
		g.props.Logger.Warn("not verified: golangci-lint not on PATH")

		return append(failed, "not verified: golangci-lint not on PATH")
	}

	if err := g.runLinter(ctx, path, mode); err != nil {
		failed = append(failed, "golangci-lint "+strings.Join(mode.args(), " ")+" failed: "+err.Error())
	}

	return failed
}

// tidyModule runs go mod tidy and returns why it failed, if it did.
func (g *Generator) tidyModule(ctx context.Context, path string) []string {
	if sealed := g.sealedModuleFile(); sealed != "" {
		g.props.Logger.Warn("go mod tidy was not run, because the file is sealed by .gtb/ignore; run it by hand if the project does not build", "path", sealed)

		return nil
	}

	if !g.toolOnPath("go") {
		g.props.Logger.Warn("not verified: no Go toolchain on PATH; go.mod carries its direct requirements, run go mod tidy where Go is installed")

		return []string{"not verified: no Go toolchain on PATH"}
	}

	g.props.Logger.Info("Running go mod tidy...")

	if err := g.runSkeletonCommand(ctx, path, "go", "mod", "tidy"); err != nil {
		g.props.Logger.Warn("Failed to run go mod tidy", "error", err)

		return []string{"go mod tidy failed: " + err.Error()}
	}

	return nil
}

// sealedModuleFile is the module file a sealed rule covers, or empty. A plain
// rule does not stop go get or go mod tidy, because they are wiring: a project
// without its dependencies does not build (spec 0234 D8).
func (g *Generator) sealedModuleFile() string { return g.sealedModuleFileFor(".") }

// sealedModuleFileFor answers for the module a folder is in, which a nested
// go.mod decides.
func (g *Generator) sealedModuleFileFor(dir string) string {
	for dir != "." {
		if exists, _ := afero.Exists(g.props.FS, filepath.Join(g.config.Path, dir, "go.mod")); exists {
			break
		}

		dir = path.Dir(dir)
	}

	for _, name := range []string{"go.mod", "go.sum"} {
		if file := path.Join(dir, name); g.ignoreRules().IsSealed(file) {
			return file
		}
	}

	return ""
}

// lintModeFor is lintFix for a folder holding nothing of the author's. It has
// to be asked before the run writes there.
func (g *Generator) lintModeFor(path string) lintMode {
	entries, err := afero.ReadDir(g.props.FS, path)
	if err != nil && !os.IsNotExist(err) {
		return lintVerify
	}

	for _, entry := range entries {
		if entry.Name() != ".git" {
			return lintVerify
		}
	}

	return lintFix
}

// dryRunChecks are the commands verifyTree would run, for a preview.
func (g *Generator) dryRunChecks(mode lintMode) *dryRunPostProcess {
	checks := &dryRunPostProcess{}

	if g.sealedModuleFile() == "" {
		checks.commands = append(checks.commands, []string{"go", "mod", "tidy"})
	}

	checks.commands = append(checks.commands, append([]string{"golangci-lint"}, mode.args()...))

	return checks
}

// runSkeletonPostProcessing tidies, lints and refreshes hashes, and returns
// the steps that failed, each with its reason; the caller decides whether
// that is a warning (an edit to an existing project) or the run's result (a
// generate or regenerate, spec 0197 D10). Nothing runs under NoVerify.
func (g *Generator) runSkeletonPostProcessing(ctx context.Context, path string, mode lintMode) []string {
	if g.config.NoVerify {
		g.props.Logger.Warn("verification skipped (--no-verify): the tree was emitted, not verified")

		return nil
	}

	// Before the lint, so a difference is an edit made by hand and not the lint's.
	edited := g.editedCommandFiles(path)

	failed := g.verifyTree(ctx, path, mode)

	// The lint pass rewrites command files as readily as skeleton ones, so the
	// command-hash refresh belongs to the shared post-processing step rather
	// than to each of its callers. Every path that lints — skeleton generation,
	// external templates, feature toggles, signing scaffolds — is then correct
	// by construction, instead of correct only where somebody remembered
	// (issue #14). Callers refresh the project namespace themselves, because
	// only they know which files this run actually wrote.
	if err := g.refreshCommandFileHashes(path, edited); err != nil {
		g.props.Logger.Warn("Failed to refresh command file hashes after post-processing", "error", err)
	}

	return failed
}

func (g *Generator) GenerateSkeleton(ctx context.Context, config SkeletonConfig) error {
	if g.config.DryRun {
		result, err := g.GenerateSkeletonDryRun(ctx, config)
		if err != nil {
			return err
		}

		result.Print(g.props.GetIO().Out())

		return nil
	}

	return g.generateSkeleton(ctx, config)
}

// GenerateSkeletonDryRun previews what GenerateSkeleton would do without writing to disk.
func (g *Generator) GenerateSkeletonDryRun(ctx context.Context, config SkeletonConfig) (*DryRunResult, error) {
	g.props.Logger.Info("dry run: previewing skeleton", "name", config.Name, "path", config.Path)

	if err := g.checkFrameworkIn(config.Path, raisesFramework); err != nil {
		return nil, err
	}

	result, err := g.withDryRunOverlay(ctx, config.Path, func() error {
		return g.generateSkeletonFiles(config)
	}, g.dryRunChecks(g.lintModeFor(config.Path)))
	if err != nil {
		return nil, err
	}

	result.Actions = append(result.Actions, g.describeGitInit(config)...)

	return result, nil
}

// describeGitInit returns the would-be git side effects for the dry-run
// preview, mirroring the gating runSkeletonGitInit applies at write time.
func (g *Generator) describeGitInit(config SkeletonConfig) []string {
	if !g.config.GitInit {
		return nil
	}

	if found, err := repoDiscover(config.Path); err == nil && found {
		return []string{fmt.Sprintf("would skip git init: %s is already inside a git repository", config.Path)}
	}

	branch := g.config.GitBranch
	if branch == "" {
		branch = defaultGitBranch
	}

	actions := []string{fmt.Sprintf("would git init on branch %q and commit %q", branch, initialCommitSubject(config.Name))}

	if g.config.GitPush {
		if url, err := remoteURLFromConfig(config); err == nil {
			actions = append(actions, fmt.Sprintf("would push branch %q to %s", branch, url))
		}
	}

	return actions
}

// useProjectPath points the generator at the project being generated, which the
// caller may have named only in the skeleton's own config. The config is copied,
// because it is the caller's.
func (g *Generator) useProjectPath(path string) {
	if g.config.Path == path {
		return
	}

	cfg := *g.config
	cfg.Path = path
	g.config = &cfg
	g.rules, g.rulesErr = nil, nil
}

func (g *Generator) generateSkeleton(ctx context.Context, config SkeletonConfig) error {
	g.props.Logger.Info("generating skeleton", "name", config.Name, "path", config.Path)
	g.useProjectPath(config.Path)

	if err := g.checkIgnoreRules(); err != nil {
		return err
	}

	if err := g.checkFramework(raisesFramework); err != nil {
		return err
	}

	mode := g.lintModeFor(config.Path)

	pluginKeys, err := g.planSkeletonPluginKeys(config)
	if err != nil {
		return err
	}

	if err := g.generateSkeletonFiles(config); err != nil {
		return err
	}

	if err := pluginKeys.Write(); err != nil {
		return err
	}

	var failed []string

	if g.onDisk() {
		failed = g.runSkeletonPostProcessing(ctx, config.Path, mode)

		// Post-processing tools (go mod tidy, golangci-lint) may have modified
		// tracked files. Refresh their hashes so the next run does not flag
		// post-processing changes as user customisations.
		storedHashes := g.loadProjectFileHashes(config.Path)
		if err := g.refreshProjectFileHashes(config.Path, storedHashes); err != nil {
			g.props.Logger.Warn("Failed to refresh project file hashes after post-processing", "error", err)
		}

		// The initial commit captures the fully-settled tree (post-tidy,
		// post-lint-fix, final manifest hashes). Best-effort: any git failure is
		// a warning, never a generation error.
		g.runSkeletonGitInit(ctx, config)
	}

	g.reportConflicts()

	g.hintRequireSignature(config.Signing)

	if err := notVerified(failed); err != nil {
		g.props.Logger.Warn("generated skeleton, not verified", "path", config.Path)

		return err
	}

	g.props.Logger.Info("successfully generated skeleton", "path", config.Path)

	return nil
}

// resolveSkeletonConfig fills what the author left to the generator: the
// forge's default host, the forge and sources their choices imply, and a
// description.
func resolveSkeletonConfig(config SkeletonConfig) (SkeletonConfig, error) {
	if config.Host == "" && config.hosted() {
		config.Host = DefaultHost(config.ForgeBackend)
		if config.Host == "" {
			return config, HostRequired(forgeLabel(config.ForgeBackend))
		}
	}

	config = withImpliedForge(config)
	config = withSourceImplications(config)

	if config.Description == "" {
		config.Description = fmt.Sprintf("%s utility", config.Name)
	}

	return config, nil
}

// generateSkeletonFiles performs the core skeleton file generation: Go files,
// template files, and manifest. It does not run post-processing shell commands.
func (g *Generator) generateSkeletonFiles(config SkeletonConfig) error {
	g.useProjectPath(config.Path)

	org, repoName, err := repoParts(config)
	if err != nil {
		return err
	}

	config, err = resolveSkeletonConfig(config)
	if err != nil {
		return err
	}

	data := skeletonTemplateData{
		RotationAuthority:     g.rotationAuthorityWired(config.Path),
		Name:                  config.Name,
		Repo:                  config.Repo,
		Host:                  config.Host,
		ModulePath:            modulePathFor(config),
		Description:           config.Description,
		Org:                   org,
		RepoName:              repoName,
		ReleaseProvider:       releaseSourceTypeFor(config.ForgeBackend, config.ReleaseChannel, config.Host),
		ReleaseBaseURL:        staticBaseURLFor(config),
		ForgeBackend:          config.ForgeBackend,
		GoToolBaseVersion:     g.currentVersion(),
		GoVersion:             resolveGoVersion(config.GoVersion),
		FrameworkReplace:      frameworkReplace(),
		DisabledFeatures:      calculateDisabledFeatures(config.Features),
		EnabledFeatures:       calculateEnabledFeatures(config.Features),
		Links:                 enabledLinks(config.Features),
		ChatModules:           chatModulesFor(config.Chat),
		ChatProviders:         chatProvidersFor(config.Chat.Providers),
		ChatFile:              chatFileWanted(ManifestProperties{Features: config.Features, Chat: config.Chat}),
		ForgeLinks:            enabledForges(config.Features),
		ChatDefault:           chatDefaultsFor(ManifestProperties{Features: config.Features, Chat: config.Chat}),
		ForgeModules:          forgeModules(config.Features),
		Private:               config.Private,
		HelpType:              config.HelpType,
		SlackChannel:          config.SlackChannel,
		SlackTeam:             config.SlackTeam,
		TeamsChannel:          config.TeamsChannel,
		TeamsTeam:             config.TeamsTeam,
		TelemetryEndpoint:     config.TelemetryEndpoint,
		TelemetryOTelEndpoint: config.TelemetryOTelEndpoint,
		EnvPrefix:             config.EnvPrefix,
		ConfigLayers:          config.ConfigLayers,
		ConfigFormat:          normaliseOwnFormat(config.ConfigFormat),
		ConfigFormatModules:   configLinkModules(config.ConfigFormats, config.ConfigSources),
		ConfigSources:         sourceTemplateData(config.ConfigSources),
		ConfigKeyCase:         normaliseKeyCase(config.ConfigKeyCase),
		ConfigDir:             normaliseConfigDir(config.ConfigDir),
		ConfigFileOnly:        config.ConfigFileOnly,
		ConfigNotFromProject:  config.ConfigNotFromProject,
		Signing:               config.Signing,
		Bootstrap:             config.Bootstrap,
		HomebrewTap:           config.Homebrew.Tap,
		UpdatePolicy:          config.UpdatePolicy,
		UpdateCheckInterval:   config.UpdateCheckInterval,
		MCPWithhold:           config.MCPWithhold,
		MCPEnable:             config.MCPEnable,
		CIComponentSource:     resolveCIComponentSource(config.CIComponentSource),
		CICDComponentVersion:  CICDComponentVersion,
		ColophonVersion:       ColophonVersion,
		SigillumVersion:       SigillumVersion,
		CIEnableE2E:           false,
	}

	data.Scaffolds, err = featureSpecs(templates.Descriptions, config.Features)
	if err != nil {
		return err
	}

	// Load existing project-level hashes so we can detect customised files.
	storedHashes := g.loadProjectFileHashes(config.Path)

	if err := g.generateSkeletonGoFiles(config.Path, data); err != nil {
		return err
	}

	if err := g.seedGoMod(config.Path, data.ModulePath, data.GoVersion, data.GoToolBaseVersion, usesReleaseManifestTool(data.ForgeBackend, data.ReleaseProvider, data.Signing, data.RotationAuthority)); err != nil {
		return err
	}

	ignoreRules, err := LoadIgnoreRules(g.props.FS, config.Path)
	if err != nil {
		return err
	}

	writtenHashes, updatedSources, err := g.generateSkeletonTemplateFilesWithSources(config.Path, data, storedHashes, ignoreRules, config.Templates)
	if err != nil {
		return err
	}

	// Persist the resolved pins (SHA/fingerprint) and per-source hashes back
	// onto the manifest entries.
	config.Templates = updatedSources

	// Scaffold a commented, inert .gtb/ignore so the opt-out mechanism is
	// discoverable in a fresh project. It is a no-op when the file already
	// exists, so it never clobbers a user's rules on regenerate.
	if err := ScaffoldIgnoreFile(g.writable(), config.Path); err != nil {
		return err
	}

	// Merge: keep stored hashes for any files the user chose to skip so that
	// subsequent runs can still detect further modifications to those files.
	return g.writeSkeletonManifest(config, mergeHashes(storedHashes, writtenHashes))
}

// refreshProjectFileHashes re-reads the files in writtenKeys and updates
// their stored hashes in Manifest.Hashes to reflect any modifications made by
// post-processing tools (go mod tidy, golangci-lint, gofumpt).
//
// Only files present in writtenKeys are refreshed. Files where the user
// declined an overwrite are intentionally absent from writtenKeys and therefore
// retain their previously stored hash, ensuring the conflict is detected again
// on the next invocation.
func (g *Generator) refreshProjectFileHashes(projectPath string, writtenKeys map[string]string) error {
	if len(writtenKeys) == 0 {
		return nil
	}

	g.props.Logger.Debug("refreshing hashes for project files after post-processing", "files", len(writtenKeys))

	manifestPath := ManifestPathFor(projectPath)

	m, err := g.decodeManifestFile(manifestPath)
	if err != nil {
		return err
	}

	if m.Hashes == nil {
		m.Hashes = make(map[string]string)
	}

	for relPath := range writtenKeys {
		// A file the developer kept was never written, so re-hashing it here
		// would adopt their edit as the new baseline: the divergence would be
		// forgotten and the next run would overwrite it without asking —
		// precisely what preserving the stored hash exists to prevent (0187 D3).
		// writtenKeys is the manifest's whole skeleton map, not just this run's
		// writes, so the kept paths have to be excluded explicitly.
		if g.conflicts.wasKept(relPath) || g.ignoreRules().IsIgnored(relPath) {
			g.props.Logger.Debug("not refreshing hash for a file you kept or ignored", "path", relPath)

			continue
		}

		content, readErr := afero.ReadFile(g.props.FS, filepath.Join(projectPath, relPath))
		if readErr != nil {
			// File removed by post-processing; drop it from tracking.
			delete(m.Hashes, relPath)

			continue
		}

		m.Hashes[relPath] = calculateHash(content)
	}

	return g.marshalManifestFile(manifestPath, m)
}

// refreshCommandFileHashes re-reads every manifest-tracked command file and
// records the hash of the bytes now on disk. It is the command-namespace
// counterpart to refreshProjectFileHashes, and both are needed: a project
// file's hash lives in Manifest.Hashes, a command's in ManifestCommand.Hashes,
// and post-processing rewrites files in both.
//
// Refreshing only the project namespace is what stopped a regenerated project
// converging (issue #14). A command's cmd.go is hashed at render time and a
// later pass in the same run rewrote it — on keryx, 17 files ended the run
// recorded at a hash matching their content minus a whitespace-only edit that
// arrived after hashing. Nothing re-recorded them, so every later run raised a
// conflict on gtb's own output and doctor reported permanent drift.
//
// Which pass wrote last is deliberately NOT encoded here. It was not
// established on keryx and did not reproduce on a fresh scaffold, and this
// refresh does not need to know: it records what is on disk when the run ends,
// so it is correct for any writer that runs before it. Resist narrowing this to
// a specific pass without evidence — a targeted fix would silently stop
// covering the next one.
//
// edited are the files to leave recorded as they are: this run did not write
// them, so their bytes are the developer's and not a new baseline.
func (g *Generator) refreshCommandFileHashes(projectPath string, edited map[string]bool) error {
	manifestPath := ManifestPathFor(projectPath)

	// Post-processing also runs on paths that have no manifest yet. Nothing to
	// refresh is not a failure, and warning about it would be noise on every
	// scaffold.
	if exists, _ := afero.Exists(g.props.FS, manifestPath); !exists {
		return nil
	}

	m, err := g.decodeManifestFile(manifestPath)
	if err != nil {
		return err
	}

	if !g.refreshCommandTree(m.Commands, nil, edited) {
		return nil
	}

	return g.marshalManifestFile(manifestPath, m)
}

// editedCommandFiles are the command files that differ from their recorded hash,
// by project path.
func (g *Generator) editedCommandFiles(projectPath string) map[string]bool {
	m, err := g.decodeManifestFile(ManifestPathFor(projectPath))
	if err != nil {
		return nil
	}

	recorded := map[string]string{}
	g.collectCommandHashes(m.Commands, nil, recorded)

	edited := map[string]bool{}

	for relPath, hash := range recorded {
		content, err := afero.ReadFile(g.props.FS, filepath.Join(projectPath, relPath))
		if err == nil && calculateHash(content) != hash {
			edited[relPath] = true
		}
	}

	return edited
}

// collectCommandHashes adds each command file's recorded hash, by project path.
func (g *Generator) collectCommandHashes(cmds []ManifestCommand, parents []string, into map[string]string) {
	for _, cmd := range cmds {
		path := append(slices.Clone(parents), cmd.Name)

		if cmdDir, err := g.containedCommandPath(filepath.Join(path...)); err == nil {
			for filename, hash := range cmd.Hashes {
				into[g.relProjectPath(filepath.Join(cmdDir, filename))] = hash
			}
		}

		g.collectCommandHashes(cmd.Commands, path, into)
	}
}

// refreshCommandTree walks the manifest command tree depth-first, refreshing
// each command's tracked files, and reports whether any hash changed. Commands
// are addressed by index so the refresh mutates the manifest in place rather
// than a copy.
func (g *Generator) refreshCommandTree(cmds []ManifestCommand, parents []string, edited map[string]bool) bool {
	changed := false

	for i := range cmds {
		cmd := &cmds[i]

		path := make([]string, 0, len(parents)+1)
		path = append(path, parents...)
		path = append(path, cmd.Name)

		if g.refreshOneCommandFiles(cmd, path, edited) {
			changed = true
		}

		if g.refreshCommandTree(cmd.Commands, path, edited) {
			changed = true
		}
	}

	return changed
}

// refreshOneCommandFiles re-hashes the files already tracked for a single
// command, reporting whether any recorded hash changed. It adds nothing to the
// tracked set: a file the manifest does not describe is not this function's to
// start tracking.
func (g *Generator) refreshOneCommandFiles(cmd *ManifestCommand, path []string, edited map[string]bool) bool {
	if len(cmd.Hashes) == 0 {
		return false
	}

	cmdDir, err := g.containedCommandPath(filepath.Join(path...))
	if err != nil {
		g.props.Logger.Debug("not refreshing hashes for a command outside pkg/cmd",
			"command", strings.Join(path, "/"), "error", err)

		return false
	}

	changed := false

	for filename := range cmd.Hashes {
		fullPath := filepath.Join(cmdDir, filename)
		relPath := g.relProjectPath(fullPath)

		// The same rule refreshProjectFileHashes states: a file the developer
		// kept was never written this run, so adopting its bytes as the new
		// baseline would forget the divergence and overwrite it next run with
		// no prompt (0187 D3). An ignored or sealed path is likewise not ours
		// to re-baseline.
		if edited[relPath] || g.conflicts.wasKept(relPath) || g.ignoreRules().IsIgnored(relPath) {
			g.props.Logger.Debug("not refreshing hash for a file we did not write", "path", relPath)

			continue
		}

		content, readErr := afero.ReadFile(g.props.FS, fullPath)
		if readErr != nil {
			// Absent, so there is nothing to record. The stored hash is left
			// alone rather than dropped: unlike a project file, a command's
			// entry is keyed by the command that still exists in the manifest,
			// and a missing file is simply written afresh on the next run.
			continue
		}

		if hash := calculateHash(content); hash != cmd.Hashes[filename] {
			cmd.Hashes[filename] = hash
			changed = true
		}
	}

	return changed
}

// loadProjectFileHashes reads the existing manifest at the given path and
// returns the stored project-level file hashes, or an empty map if no
// manifest exists yet.
func (g *Generator) loadProjectFileHashes(projectPath string) map[string]string {
	manifestPath := filepath.Join(projectPath, ".gtb", "manifest.yaml")

	m, err := DecodeManifestFile(g.props.FS, manifestPath)
	if err != nil || m.Hashes == nil {
		return make(map[string]string)
	}

	// go.mod stopped being a rendered, hash-compared file (spec 0200 D1); a
	// manifest from before carries its hash, which nothing reads now.
	delete(m.Hashes, "go.mod")

	return m.Hashes
}

func (g *Generator) generateSkeletonGoFiles(destPath string, data skeletonTemplateData) error {
	goFiles := map[string]*jen.File{
		filepath.Join("cmd", data.Name, "main.go"): templates.SkeletonMain(data.ModulePath, packageComment(data.Description)),
		"internal/version/version.go":              templates.SkeletonInternalVersion(),
		"pkg/cmd/root/generate.go":                 skeletonGenerateFile(data.DisabledFeatures),
		"pkg/cmd/root/cmd.go": templates.SkeletonRoot(templates.SkeletonRootData{
			Name:                      data.Name,
			Description:               data.Description,
			ReleaseProvider:           data.ReleaseProvider,
			ReleaseBaseURL:            data.ReleaseBaseURL,
			Host:                      data.Host,
			Org:                       data.Org,
			RepoName:                  data.RepoName,
			Private:                   data.Private,
			DisabledFeatures:          data.DisabledFeatures,
			EnabledFeatures:           data.EnabledFeatures,
			HelpType:                  data.HelpType,
			SlackChannel:              data.SlackChannel,
			SlackTeam:                 data.SlackTeam,
			TeamsChannel:              data.TeamsChannel,
			TeamsTeam:                 data.TeamsTeam,
			TelemetryEndpoint:         data.TelemetryEndpoint,
			TelemetryOTelEndpoint:     data.TelemetryOTelEndpoint,
			EnvPrefix:                 data.EnvPrefix,
			ConfigLayers:              data.ConfigLayers,
			ConfigFormat:              data.ConfigFormat,
			ConfigSources:             data.ConfigSources,
			ConfigKeyCase:             data.ConfigKeyCase,
			ConfigDir:                 data.ConfigDir,
			ConfigFileOnly:            data.ConfigFileOnly,
			ConfigNotFromProject:      data.ConfigNotFromProject,
			UpdatePolicy:              data.UpdatePolicy,
			UpdateCheckInterval:       data.UpdateCheckInterval,
			MCPWithhold:               data.MCPWithhold,
			MCPEnable:                 data.MCPEnable,
			SigningEnabled:            data.Signing.Enabled,
			RotationAuthority:         data.RotationAuthority,
			ModulePath:                data.ModulePath,
			AutoInitialise:            data.Bootstrap.AutoInitialise,
			SkipConfigCheck:           data.Bootstrap.SkipConfigCheck,
			AuxiliaryCommands:         data.Bootstrap.AuxiliaryCommands,
			RequireChecksum:           data.Signing.RequireChecksum,
			RequireSignature:          data.Signing.RequireSignature,
			KeySource:                 data.Signing.KeySource,
			RequireExternalCrosscheck: data.Signing.RequireExternalCrosscheck,
			ExternalKeyEmail:          data.Signing.ExternalKeyEmail,
			Scaffolds:                 data.Scaffolds,
		}),
	}

	// Signing is disabled by default. When enabled, scaffold the
	// internal/trustkeys embed package beside the Signing: wiring in cmd.go,
	// which carries the enforcement baseline (spec 0225 D4).
	// The keys/.gitkeep is written separately as a raw file below.
	if data.Signing.Enabled {
		if err := g.addSigningGoFiles(goFiles, destPath, data.RotationAuthority); err != nil {
			return err
		}
	}

	// A framework link (keychain, mcp) is its file: cmd/<name>/<id.go> blank
	// imports the package that declares the feature, and a build without the
	// file carries nothing that package reaches. The manifest's entry is the
	// record (spec 0197 D8, spec 0202 D6).
	for _, d := range data.Links {
		goFiles[linkFile(data.Name, d)] = templates.SkeletonLink(d)
	}

	// An adapter file exists only for what the tool uses: chat.go while a
	// provider is linked or the ai feature is on, forge.go while a forge
	// feature is enabled (spec 0197 D8). Under ai an empty selection is still
	// a file, so shipping no provider is a manifest field (chat.providers:
	// []), never a deleted file (D9).
	if data.ChatFile {
		goFiles[filepath.Join("cmd", data.Name, "chat.go")] = templates.SkeletonChatProviders(data.ChatProviders, data.ChatModules, !data.ChatDefault.IsZero())
	}

	if len(data.ForgeLinks) > 0 {
		goFiles[filepath.Join("cmd", data.Name, "forge.go")] = templates.SkeletonForgeAdapters(data.ForgeLinks, data.ForgeModules)
	}

	if len(data.ConfigFormatModules) > 0 {
		goFiles[configFormatsFile(data.Name)] = templates.SkeletonConfigFormats(data.ConfigFormatModules)
	}

	if err := g.renderGoFiles(goFiles); err != nil {
		return err
	}

	if err := g.writeSkeletonExtras(data); err != nil {
		return err
	}

	return g.syncChatDefaultsBundle(data.Name, data.ChatDefault)
}

// writeSkeletonExtras writes what sits beside the Go sources: the signing key
// directories and the enabled described features' files.
func (g *Generator) writeSkeletonExtras(data skeletonTemplateData) error {
	if data.Signing.Enabled {
		if err := g.writeSigningKeyDirs(data.RotationAuthority); err != nil {
			return err
		}
	}

	return g.writeFeatureFiles(scaffold.Vars{Name: data.Name, ModulePath: data.ModulePath}, data.Scaffolds)
}

// addSigningGoFiles adds the trustkeys package, and its test unless the author
// holds that file.
func (g *Generator) addSigningGoFiles(goFiles map[string]*jen.File, destPath string, rotation bool) error {
	goFiles[signingTrustKeysPath] = templates.SkeletonTrustKeys(rotation)

	held, err := g.trustKeysTestHeldByAuthor(destPath)
	if err != nil {
		return err
	}

	if !held {
		goFiles[signingTrustKeysTestPath] = templates.SkeletonTrustKeysTest()
	}

	return nil
}

// renderGoFiles writes each jennifer file, keyed by project-relative path.
func (g *Generator) renderGoFiles(goFiles map[string]*jen.File) error {
	for _, rel := range slices.Sorted(maps.Keys(goFiles)) {
		if err := g.writeGeneratedGoFile(rel, goFiles[rel]); err != nil {
			return err
		}
	}

	return nil
}

// writeGitkeep ensures dir exists by giving it a .gitkeep.
func (g *Generator) writeGitkeep(dir string) error {
	_, err := g.files().render(filepath.Join(dir, ".gitkeep"), starterFile, nil)

	return err
}

// generateSkeletonTemplateFilesWithSources renders the embedded skeleton
// template files and then layers the custom template overlays on top
// (D1/D6/D3). It resolves every source first so any gtb-template.yaml
// `replaces:` suppression is applied to the embedded walk before the overlay
// renders, then renders the sources in manifest order with last-writer-wins.
// It returns the collected embedded+overlay hashes and the updated source
// entries (with resolved SHA/fingerprint and per-source hashes).
func (g *Generator) generateSkeletonTemplateFilesWithSources(destPath string, data any, storedHashes map[string]string, rules *IgnoreRules, sources []TemplateSource) (map[string]string, []TemplateSource, error) {
	collectedHashes := make(map[string]string)

	// Resolve sources up-front so descriptor `replaces:` suppression is known
	// before the embedded walk runs.
	resolved, err := g.resolveAllSources(sources)
	if err != nil {
		return nil, nil, err
	}

	// go.mod is not rendered here: it is edited in place by seedGoMod and never
	// hash-compared, so a project's own requirements survive (spec 0200 D1).
	suppressed := collectSuppressedPrefixes(resolved)

	overlays, err := g.renderOverlays(destPath, data, rules, sources, resolved)
	if err != nil {
		return nil, nil, err
	}

	g.renderInitConfig(destPath, data, storedHashes, collectedHashes, rules, overlays)

	roots := skeletonRoots(data)
	if len(roots) == 1 {
		g.props.Logger.Info("no CI skeleton for this backend; no CI files written", "backend", extractForgeBackend(data))
	}

	for _, root := range roots {
		if err := g.walkSkeletonAssets(root.fsys, root.root, destPath, data, storedHashes, collectedHashes, rules, suppressed, overlays); err != nil {
			return nil, nil, err
		}
	}

	// Layer the custom template overlays on top of the embedded base.
	updatedSources := g.applyOverlays(destPath, storedHashes, collectedHashes, sources, resolved, overlays)

	if err := g.removeStrandedSuppressed(suppressed, storedHashes, collectedHashes); err != nil {
		return nil, nil, err
	}

	return collectedHashes, updatedSources, nil
}

// initConfigPath is the one skeleton file rendered from a constant and not from
// the embedded trees.
const initConfigPath = "pkg/cmd/root/assets/init/config.yaml"

// renderInitConfig renders the init config seed. A failure is a warning, as it
// is for a file of the embedded trees.
func (g *Generator) renderInitConfig(destPath string, data any, storedHashes, collectedHashes map[string]string, rules *IgnoreRules, overlays overlayRender) {
	switch {
	case overlays.supplies(initConfigPath):
		return
	case rules.IsIgnored(initConfigPath):
		g.hashIgnoredFile(initConfigPath)

		return
	}

	hash, err := g.renderAndHashSkeletonTemplate(filepath.Join(destPath, initConfigPath), initConfigPath, templates.SkeletonConfig, data, storedHashes)
	if err != nil {
		g.props.Logger.Warn("skipped file", "path", initConfigPath, "error", err)

		return
	}

	recordSkeletonHash(collectedHashes, initConfigPath, hash)
}

// skeletonRoots are the embedded trees a project's skeleton renders from: the
// common assets, then the CI assets its backend has, if any (spec 0195 D8).
func skeletonRoots(data any) []ciSkeleton {
	roots := []ciSkeleton{{root: "assets/skeleton", fsys: skeletonAssets}}
	if ci := ciSkeletonFor(extractForgeBackend(data), extractReleaseProvider(data)); ci.root != "" {
		roots = append(roots, ci)
	}

	return roots
}

// walkSkeletonAssets walks an embedded filesystem rooted at assetRoot,
// rendering each file as a template and collecting its hash. Skipped files
// (e.g. user declined overwrite) are logged as warnings and the walk continues.
// A relPath matched by suppressed (a `replaces:` descriptor) is dropped from
// the walk entirely: it is not written and not hashed, so the overlay can
// supply the complete replacement with no stranded embedded files (D3).
func (g *Generator) walkSkeletonAssets(fsys fs.FS, assetRoot, destPath string, data any, storedHashes, collectedHashes map[string]string, rules *IgnoreRules, suppressed []string, overlays overlayRender) error {
	return fs.WalkDir(fsys, assetRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		relPath, err := filepath.Rel(assetRoot, path)
		if err != nil {
			return errors.Newf("failed to get relative path: %w", err)
		}

		relPath = filepath.ToSlash(relPath)

		if overlays.supplies(relPath) {
			g.props.Logger.Info("overlay source overrides the embedded skeleton (user wins)", "path", relPath)

			return nil
		}

		// A file that belongs to a release channel the project is not on
		// is not rendered, and removed if an earlier channel left it.
		if omittedReleaseAsset(relPath, data) {
			return g.dropSkeletonFile(relPath, storedHashes, "this release configuration does not call it")
		}

		// A `replaces:` descriptor suppresses this embedded scaffold path
		// before the overlay renders — skip it entirely.
		if isSuppressed(relPath, suppressed) {
			g.props.Logger.Debug("suppressed by template replaces", "path", relPath)

			return nil
		}

		// Ignored: skip generation and note it in the conflict log
		if rules.IsIgnored(relPath) {
			g.props.Logger.Debug("ignored by .gtb/ignore", "path", relPath)
			g.hashIgnoredFile(relPath)

			return nil
		}

		content, err := fs.ReadFile(fsys, path)
		if err != nil {
			return errors.Newf("failed to read embedded file %s: %w", path, err)
		}

		hash, err := g.renderAndHashSkeletonTemplate(filepath.Join(destPath, relPath), relPath, string(content), data, storedHashes)
		if err != nil {
			g.props.Logger.Warn("skipped file", "path", relPath, "error", err)

			return nil // non-fatal, continue walk
		}

		recordSkeletonHash(collectedHashes, relPath, hash)

		return nil
	})
}

// releaseAssets are the scaffold scripts a release configuration calls only
// in some projects, each with the condition that keeps it: the static
// channel's pointer move (spec 0203 D5).
var releaseAssets = map[string]func(skeletonTemplateData) bool{
	"scripts/move-pointer.sh": skeletonTemplateData.StaticChannel,
}

// omittedReleaseAsset reports whether relPath is a release script the
// project's release configuration does not call. Data without a release
// configuration (a template contract) omits nothing.
func omittedReleaseAsset(relPath string, data any) bool {
	d, ok := data.(skeletonTemplateData)
	if !ok {
		return false
	}

	keep, conditional := releaseAssets[filepath.ToSlash(relPath)]

	return conditional && !keep(d)
}

// hashIgnoredFile notes an ignored file in the run's conflict log. These
// skeleton paths are skipped before the template renders, so they never reach
// the shared resolver — without this the end-of-run "N files ignored" count
// silently omitted every one of them.
//
// It deliberately does NOT refresh the stored hash from disk (spec 0188 D9).
// Doing so made this sequence destroy work silently:
//
//	edit a generated file → gtb ignore add <path> → regenerate
//	→ gtb ignore remove <path> → regenerate      # the edit is gone
//
// because on un-ignoring the recorded hash equalled the on-disk content, so the
// file looked unmodified and was rewritten with no conflict and no prompt. That
// is the same failure 0187 D3 forbids for kept files. The stored hash is left
// exactly as it was, so un-ignoring raises a conflict and the developer is asked.
//
// A path ignored before it was ever tracked still has no hash; there is no
// baseline to conflict against and inventing one would be a guess.
func (g *Generator) hashIgnoredFile(relPath string) {
	g.conflicts.recordIgnored(relPath)
}

// renderAndHashSkeletonTemplate renders a template to disk, checking the
// stored hash first so customised files are not silently overwritten.
// It returns the SHA256 hash of the content that was written.
func (g *Generator) renderAndHashSkeletonTemplate(fullPath, relPath, tmplStr string, data any, storedHashes map[string]string) (string, error) {
	g.props.Logger.Debug("rendering skeleton template", "path", relPath)

	content, err := renderSkeletonBytes(fullPath, tmplStr, data)
	if err != nil {
		return "", err
	}

	return g.writeRenderedSkeletonFile(fullPath, relPath, content, storedHashes)
}

// renderSkeletonBytes renders one skeleton template named name with the
// skeleton's func map.
func renderSkeletonBytes(name, tmplStr string, data any) ([]byte, error) {
	tmpl, err := template.New(name).Funcs(templateFuncMap).Parse(tmplStr)
	if err != nil {
		return nil, errors.Newf("failed to parse template %s: %w", name, err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, errors.Newf("failed to execute template %s: %w", name, err)
	}

	return buf.Bytes(), nil
}

// renderPreRenderedSkeletonFile writes already-rendered content (e.g. a custom
// template overlay file, rendered through the restricted overlay engine) to
// disk via the same conflict-checked write path the embedded templates use, so
// a user-edited overlay output is protected identically (D8). It returns the
// written content hash.
func (g *Generator) renderPreRenderedSkeletonFile(fullPath, relPath string, content []byte, storedHashes map[string]string) (string, error) {
	return g.writeRenderedSkeletonFile(fullPath, relPath, content, storedHashes)
}

// writeRenderedSkeletonFile is the shared write+conflict-check+hash tail used
// by both the embedded template render and the pre-rendered overlay write.
func (g *Generator) writeRenderedSkeletonFile(fullPath, relPath string, newContent []byte, storedHashes map[string]string) (string, error) {
	exists, _ := afero.Exists(g.props.FS, fullPath)

	// A project already configured for Renovate under another name keeps that
	// config: a second one would leave Renovate's own precedence to decide
	// which applies (#113).
	if !exists {
		if other := g.otherRenovateConfig(fullPath, relPath); other != "" {
			g.conflicts.recordKeep(relPath, "Renovate is already configured by "+other)

			return "", nil
		}
	}

	// Operator-owned seed files (the init assets the operator fills in, the
	// README, the docs landing page, the justfile) are scaffolded once and then
	// belong to the developer. On a re-run they are preserved unconditionally —
	// even under --overwrite allow, which otherwise auto-approves overwriting a
	// modified file — so regenerate never destroys developer content (keryx
	// defect C). The stored hash is kept in sync with what is actually on disk.
	//
	// An index page is likewise left alone: gtb manages only its table, through
	// updateSectionIndex. Comparing the whole page conflicted on the prose around
	// the table every run, or overwrote it once a rehash adopted it (#161).
	if exists {
		if hash, kept, err := g.preservedPageHash(fullPath, relPath, storedHashes[relPath]); err != nil || kept {
			return hash, err
		}
	}

	decision, err := g.files().renderTracked(fullPath, storedHashes[relPath], newContent)
	if err != nil {
		return "", errors.Newf("failed to write file %s: %w", fullPath, err)
	}

	if !decision.Write() {
		return decision.RecordHash, nil
	}

	hash := calculateHash(newContent)

	g.props.Logger.Debug("wrote skeleton file", "path", relPath, "bytes", len(newContent), "hash", hash)

	return hash, nil
}

// preservedPageHash reports whether an existing file is one regenerate leaves
// as it stands (an operator-owned seed file, or an index page gtb keeps only a
// table of), and if so the hash to record for it. Ignored paths never get
// here: the skeleton walk skips them first.
func (g *Generator) preservedPageHash(fullPath, relPath, storedHash string) (string, bool, error) {
	seed := isUserOwnedSeedFile(relPath)

	index, isIndex := sectionIndexAt(relPath)
	if !seed && !isIndex {
		return "", false, nil
	}

	existing, err := afero.ReadFile(g.props.FS, fullPath)
	if err != nil {
		return "", false, errors.Newf("failed to read existing file %s: %w", fullPath, err)
	}

	hash := calculateHash(existing)

	if seed || index.marked(string(existing)) || index.generated(string(existing)) {
		g.props.Logger.Debug("leaving the page as it stands", "path", relPath)

		return hash, true, nil
	}

	// The recorded hash stays, because adopting a page someone wrote would let
	// the next run take it for gtb's own.
	return storedHash, hash != storedHash, nil
}

// recordSkeletonHash records the hash a write returned. An empty hash is a
// file gtb never created and kept, which must stay unrecorded so it is never
// mistaken for gtb's on a later run (#113).
func recordSkeletonHash(hashes map[string]string, relPath, hash string) {
	if hash != "" {
		hashes[relPath] = hash
	}
}

// otherRenovateConfig names the Renovate config a project already has under
// another name when relPath is one, warning that a second is not written:
// Renovate's own precedence would decide which applies (#113).
func (g *Generator) otherRenovateConfig(fullPath, relPath string) string {
	if !slices.Contains(renovateConfigPaths, relPath) {
		return ""
	}

	root := strings.TrimSuffix(fullPath, filepath.FromSlash(relPath))

	other := g.existingRenovateConfig(root, relPath)
	if other != "" {
		g.props.Logger.Warn("not writing a second Renovate config", "path", relPath, "existing", other)
	}

	return other
}

// renovateConfigPaths are the files Renovate reads its configuration from, in
// the order it looks for them.
var renovateConfigPaths = []string{
	"renovate.json", "renovate.json5",
	".github/renovate.json", ".github/renovate.json5",
	".gitlab/renovate.json", ".gitlab/renovate.json5",
	".renovaterc", ".renovaterc.json", ".renovaterc.json5",
}

// existingRenovateConfig names a Renovate config the project already has under
// a path other than target, or "" when there is none.
func (g *Generator) existingRenovateConfig(root, target string) string {
	for _, rel := range renovateConfigPaths {
		if rel == target {
			continue
		}

		if exists, _ := afero.Exists(g.props.FS, joinProjectPath(root, rel)); exists {
			return rel
		}
	}

	return ""
}

// joinProjectPath joins a project root and a clean slash-separated relative
// path into an OS path.
func joinProjectPath(destPath, relPath string) string {
	return filepath.Join(destPath, filepath.FromSlash(relPath))
}

// isUserOwnedSeedFile reports whether relPath (slash-separated, project-root
// relative) is a file gtb scaffolds once and then hands to the developer:
// operator-filled config and other assets under a command's assets/ directory,
// the project README, the docs landing page, and the justfile. These are
// preserved on every regenerate so developer content is never clobbered.
// Framework-structural files (CI pipelines, .goreleaser.yaml, go.mod, the
// generated DO-NOT-EDIT cmd.go) are deliberately NOT in this set — they remain
// gtb-managed and continue to update.
func isUserOwnedSeedFile(relPath string) bool {
	rel := filepath.ToSlash(relPath)

	switch rel {
	case "README.md", "docs/index.md", "justfile":
		return true
	}

	// Seeded assets the operator fills in, e.g. pkg/cmd/root/assets/init/config.yaml.
	return strings.HasPrefix(rel, "pkg/cmd/") && strings.Contains(rel, "/assets/")
}

func (g *Generator) writeSkeletonManifest(config SkeletonConfig, fileHashes map[string]string) error {
	g.props.Logger.Debug("writing skeleton manifest", "hashes", len(fileHashes))

	if _, _, err := repoParts(config); err != nil {
		return err
	}

	manifest := manifestFromSkeletonConfig(config, fileHashes, g.props.Version.GetVersion())
	g.warnAboutManifest(&manifest)

	manifestDir := filepath.Join(config.Path, ".gtb")
	if err := g.writable().MkdirAll(manifestDir, os.ModePerm); err != nil {
		return errors.Newf("failed to create manifest directory: %w", err)
	}

	return g.marshalManifestFile(filepath.Join(manifestDir, "manifest.yaml"), &manifest)
}

// manifestFromSkeletonConfig is the one place a generation writes author
// settings into the manifest. Regenerate reads the same manifest back, so a
// field rendered here but not persisted is deleted by the first regenerate;
// TestSkeletonConfig_RoundTripsThroughTheManifest holds the table.
func manifestFromSkeletonConfig(config SkeletonConfig, fileHashes map[string]string, gtbVersion string) Manifest {
	// Validated by the caller; a malformed repo cannot reach here.
	org, repoName, _ := repoParts(config)

	return Manifest{
		Properties: ManifestProperties{
			Name:        config.Name,
			Description: MultilineString(config.Description),
			Features:    normaliseManifestFeatures(config.Features),
			EnvPrefix:   config.EnvPrefix,
			Config: ManifestConfig{
				Layers:         config.ConfigLayers,
				Formats:        normaliseConfigFormats(config.ConfigFormats),
				Format:         normaliseOwnFormat(config.ConfigFormat),
				Sources:        config.ConfigSources,
				KeyCase:        normaliseKeyCase(config.ConfigKeyCase),
				Dir:            normaliseConfigDir(config.ConfigDir),
				FileOnly:       config.ConfigFileOnly,
				NotFromProject: config.ConfigNotFromProject,
			},
			UpdatePolicy:        config.UpdatePolicy,
			UpdateCheckInterval: config.UpdateCheckInterval,
			MCP:                 ManifestMCP{Withhold: config.MCPWithhold, Enable: config.MCPEnable},
			DocsLayout:          DocsLayoutDiataxis,
			Help: ManifestHelp{
				Type:         config.HelpType,
				SlackChannel: config.SlackChannel,
				SlackTeam:    config.SlackTeam,
				TeamsChannel: config.TeamsChannel,
				TeamsTeam:    config.TeamsTeam,
			},
			Telemetry: ManifestTelemetry{
				Endpoint:     config.TelemetryEndpoint,
				OTelEndpoint: config.TelemetryOTelEndpoint,
			},
			Signing:   config.Signing,
			Chat:      config.Chat,
			Bootstrap: config.Bootstrap,
			Generator: config.Generator,
			Homebrew:  config.Homebrew,
			CI: ManifestCI{
				// Persist only an explicit non-default source so the manifest
				// stays minimal; an absent ci block defaults on render.
				ComponentSource: config.CIComponentSource,
			},
			Templates:        config.Templates,
			ModulePath:       modulePathFor(config),
			ForgeCredentials: config.ForgeCredentials,
		},
		ReleaseSource: ManifestReleaseSource{
			Type:    releaseSourceTypeFor(config.ForgeBackend, config.ReleaseChannel, config.Host),
			Backend: config.ForgeBackend,
			Host:    config.Host,
			Owner:   org,
			Repo:    repoName,
			Private: config.Private,
			Static:  ManifestStaticSource{BaseURL: staticBaseURLFor(config)},
		},
		Version: ManifestVersion{
			GoToolBase: gtbVersion,
			Go:         resolveGoVersion(config.GoVersion),
		},
		Hashes: fileHashes,
	}
}

// withImpliedForge applies spec 0195 D1 at the library seam, the way the CLI
// does before calling it: a hosted project with no backend takes the one its
// host names, and the backend's forge feature is enabled unless the caller
// already chose a forge. Without this a library caller that set only a host
// produced the pre-0195 shape (backend, no forge feature) that the first
// regenerate then had to repair.
func withImpliedForge(c SkeletonConfig) SkeletonConfig {
	if !c.hosted() {
		return c
	}

	if c.ForgeBackend == "" {
		c.ForgeBackend = forgeBackendNamed(releaseProviderForHost(c.Host))
	}

	if c.ForgeBackend != "" && len(enabledForgeFeatures(c.Features)) == 0 {
		c.Features = append(slices.Clone(c.Features), ManifestFeature{Name: string(c.ForgeBackend), Enabled: true})
	}

	return c
}

// staticBaseURLFor is the base URL the manifest records: only on the static
// channel, so a channel change never leaves a stale location behind.
func staticBaseURLFor(c SkeletonConfig) string {
	if c.ReleaseChannel != ReleaseChannelStatic {
		return ""
	}

	return c.ReleaseBaseURL
}

// hosted reports whether the project lives on a forge (spec 0195 D3): a
// backend, or a repository from before the backend field existed.
func (c SkeletonConfig) hosted() bool {
	return c.ForgeBackend != "" || c.Repo != ""
}

// repoParts splits the repository for a hosted project and is empty for one
// that is not, which has no org or repo to render.
func repoParts(config SkeletonConfig) (org, repoName string, err error) {
	if !config.hosted() {
		return "", "", nil
	}

	return splitRepoPath(config.Repo)
}

// modulePathFor is the Go module path a generation records: the one given, or
// <host>/<repo> for a hosted project (spec 0195 D5).
func modulePathFor(config SkeletonConfig) string {
	if config.ModulePath != "" {
		return config.ModulePath
	}

	if config.Host == "" || config.Repo == "" {
		return config.Name
	}

	return fmt.Sprintf("%s/%s", config.Host, config.Repo)
}

func (g *Generator) runSkeletonCommand(ctx context.Context, dir, name string, args ...string) error {
	if g.runCommand != nil {
		_, err := g.runCommand(ctx, dir, name, args...)

		return err
	}

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = commandEnv(name, dir)

	return cmd.Run()
}

// commandEnv returns the environment for a post-processing subprocess.
//
// It exists for one command: golangci-lint gets a cache keyed to the directory
// being linted.
//
// golangci-lint caches findings against ABSOLUTE paths, and returns them from a
// later run in a different directory. Run under `--fix` from a git worktree of
// a repo that has been linted elsewhere, it then writes to the paths in the
// cache — which are files in the OTHER checkout. That is issue #15: a user's
// working tree quietly rewritten by a regeneration they ran in a worktree
// precisely to avoid touching it.
//
// The reproduction is unambiguous. Same worktree, same command, same moment:
// with a fresh cache the reported paths are clean; with the machine's shared
// cache they point at a scratchpad worktree that no longer exists.
//
// Keying the cache to the linted directory removes the class: a worktree can
// never inherit entries keyed to another checkout, while repeat runs in the
// same directory still hit a warm cache. An operator who has set
// GOLANGCI_LINT_CACHE themselves keeps it — that is an explicit choice, and
// overriding it would be worse than the risk it carries.
func commandEnv(name, dir string) []string {
	env := os.Environ()

	if name != "golangci-lint" || os.Getenv("GOLANGCI_LINT_CACHE") != "" {
		return env
	}

	cache, err := lintCacheDir(dir)
	if err != nil {
		return env
	}

	return append(env, "GOLANGCI_LINT_CACHE="+cache)
}

// lintCacheDir returns a cache directory unique to the linted path.
//
// Hashed rather than embedded: the path is long, may contain characters a
// directory name cannot carry, and only needs to be distinct — not readable.
func lintCacheDir(dir string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}

	sum := sha256.Sum256([]byte(abs))

	return filepath.Join(base, "gtb", "golangci-lint", hex.EncodeToString(sum[:])[:16]), nil
}

// calculateDisabledFeatures returns the default-on features whose effective
// state is off — the ones the rendered SetFeatures must Disable. Derived from
// the catalogue (templates.Catalogue), so it stays complete
// as features are added and is correct whether the manifest is delta-normalised
// or lists every feature explicitly.
func calculateDisabledFeatures(features []ManifestFeature) []string {
	disabled := []string{}

	for _, d := range templates.Catalogue() {
		// A link kind is its file, not a SetFeatures toggle.
		if d.Kind == props.KindLink {
			continue
		}

		name := string(d.ID)
		if d.Default && !featureEnabledIn(features, name) {
			disabled = append(disabled, name)
		}
	}

	return disabled
}

// calculateEnabledFeatures returns the opt-in (default-off) features whose
// effective state is on — the ones the rendered SetFeatures must Enable. Derived
// from the catalogue for the same reasons as calculateDisabledFeatures.
func calculateEnabledFeatures(features []ManifestFeature) []string {
	enabled := []string{}

	for _, d := range templates.Catalogue() {
		// A link kind is its file, not a SetFeatures toggle.
		if d.Kind == props.KindLink {
			continue
		}

		name := string(d.ID)
		if !d.Default && featureEnabledIn(features, name) {
			enabled = append(enabled, name)
		}
	}

	return enabled
}

// normaliseManifestFeatures drops any feature entry that matches its framework
// default, so the manifest carries only the delta. This mirrors the
// enable/disable path (upsertOrClearFeature) and keeps generate's manifest in
// the same canonical form the scanner reconstructs, so a from-scratch rebuild
// reproduces it. A link kind (keychain) has no default and is retained.
func normaliseManifestFeatures(features []ManifestFeature) []ManifestFeature {
	out := make([]ManifestFeature, 0, len(features))

	for _, f := range features {
		f.Options = nonDefaultOptions(f.Name, f.Options)
		if f.Enabled != featureDefaultEnabled(f.Name) || len(f.Options) > 0 {
			out = append(out, f)
		}
	}

	return sortManifestFeatures(out)
}

// sortManifestFeatures orders feature entries by name so the manifest form is
// canonical regardless of how the entries were produced (generate's requested
// order vs the scanner's catalogue order plus keychain), making a from-scratch
// rebuild reproduce the exact bytes.
func sortManifestFeatures(features []ManifestFeature) []ManifestFeature {
	slices.SortStableFunc(features, func(a, b ManifestFeature) int {
		return strings.Compare(a.Name, b.Name)
	})

	return features
}
