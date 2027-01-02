package generator

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/afero"
	gochat "gitlab.com/phpboyscout/go/chat"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/gomod"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

const (
	DefaultFileMode = 0o644
	DefaultDirMode  = 0o755

	executableFileMode = 0o755
)

// CICD component pins for the scaffolded GitLab pipeline.
//
// These are kept in LOCKSTEP with the framework's own root .gitlab-ci.yml
// (resolved O2 of the 2026-06-15 generator-gitlab-ci-refresh spec): when the
// framework upgrades its phpboyscout/cicd component pins, bump these in the
// same change. The scaffolded renovate config (extending the cicd preset)
// then keeps the pins current for the downstream tool.
//
// Releases go through colophon (#110): on GitLab it is the phpboyscout/cicd
// colophon component and rides this pin; a GitHub workflow cannot include a
// component, so it installs colophon itself at ColophonVersion.
const (
	// DefaultCICDComponentSource is the default include base for the
	// phpboyscout/cicd components. It is overridable via the manifest
	// `ci.component_source` value (O1) so a mirrored/self-hosted downstream
	// can repoint the include base; the default works out-of-the-box.
	DefaultCICDComponentSource = "gitlab.com/phpboyscout/cicd"

	// CICDComponentVersion is the phpboyscout/cicd component version the
	// scaffold pins (go-lint, go-test, go-security, goreleaser,
	// zensical-pages, colophon). Mirrors the framework's own pin; kept
	// current automatically by the Renovate customManager in renovate.json5
	// (do not hand-bump — let Renovate propose it).
	CICDComponentVersion = "v0.72.3"

	// ColophonVersion is the colophon release the scaffolded GitHub release
	// workflow installs. Kept current by the Renovate customManager in
	// renovate.json5.
	ColophonVersion = "v0.23.0"

	// SigillumVersion is the signer the scaffolded GitHub release workflow
	// installs. On GitLab the goreleaser component's image carries it. Kept
	// current by the Renovate customManager in renovate.json5.
	SigillumVersion = "v0.9.4"
)

type Config struct {
	// NoVerify skips the post-processing steps (go mod tidy, golangci-lint)
	// after generate project and regenerate project, for a caller who knows
	// the tree cannot be verified here (offline, pre-tag). The run then exits
	// 0 having emitted files it did not verify (spec 0197 D10).
	NoVerify bool

	// AI and NoAI are the run's own answer on calling a model (spec 0211 D4);
	// without either, the manifest and then the person's config decide.
	AI         bool
	NoAI       bool
	AIModel    string
	AIProvider string
	// MaxSteps bounds the autonomous repair agent's ReAct loop. Zero uses the
	// framework default (gochat.DefaultMaxSteps). Raise it for complex commands
	// the agent cannot finish within the default budget.
	MaxSteps int
	// NonInteractive withholds the repair agent's query_user tool so a
	// generation never blocks for input (CI / --non-interactive).
	NonInteractive bool
	Aliases        []string
	Args           string
	// ArgNames label the positional arguments in the usage line, in order.
	// Left empty, a command keeps the labels its manifest entry has.
	ArgNames []string
	// ClearArgNames drops the recorded labels.
	ClearArgNames bool
	DryRun        bool
	// GitInit controls the post-generation git step on `generate project`
	// (init + stage + initial commit). It is opt-out: the CLI sets it true by
	// default and false under --no-git. Only honoured by GenerateSkeleton.
	GitInit bool
	// GitPush, when true (--push), adds the derived remote as origin and pushes
	// the initial commit. Opt-in; requires GitInit. Push failures are non-fatal.
	GitPush bool
	// GitBranch is the default branch the initial commit lands on (default
	// "main", overridable via --git-branch).
	GitBranch        string
	Flags            []string
	Force            bool
	Hidden           bool
	Overwrite        OverwriteMode // default ask
	Long             string
	Name             string
	Parent           string
	Path             string
	PersistentPreRun bool
	PreRun           bool
	FlagsHook        bool
	Prompt           string
	Protected        *bool
	MCPEnabled       *bool // tri-state MCP exposure
	MCPHints         setup.MCPHints
	ScriptPath       string
	Short            string
	UpdateDocs       bool
	// PublicAPI marks the module as publicly published (the --public-api flag),
	// so generated package docs defer their API reference to pkg.go.dev. Default
	// false: the reference is stubbed to a local `go doc` hint (no dead links for
	// a private/unpublished module). The manifest module_published property is the
	// persistent equivalent.
	PublicAPI bool
	// NoAIAttribution, when true (the --no-ai-attribution flag on `generate
	// docs`), flips the documentation system prompt so the frontmatter `authors:`
	// field carries the project's human author(s) only — the model is instructed
	// to add no AI/model/assistant identity. Default false: AI attribution is
	// additive (existing human authors preserved, AI model appended as a
	// co-author). See docs.go authorsDirectives and issue #7.
	NoAIAttribution      bool
	WithAssets           bool
	WithConfigValidation bool
	WithInitializer      bool
}

type CommandFlag struct {
	Default       string
	DefaultIsCode bool
	Description   string
	Hidden        bool
	Name          string
	Persistent    bool
	Required      bool
	Shorthand     string
	Type          string
}

type Generator struct {
	props      *props.Props
	config     *Config
	chatClient gochat.ChatClient
	aiOnce     sync.Once
	ai         aiDecision
	runCommand func(ctx context.Context, dir, name string, args ...string) ([]byte, error)
	// versions answers the module versions the go.mod seed pins (spec 0200
	// D4): the running binary's build info unless a test installs a map.
	versions gomod.VersionSource
	// lookPath says whether a verification tool is on PATH (spec 0200 D5).
	// Unset, it follows runCommand: the real PATH for the real runner, and
	// every tool present for a stubbed one, which runs none.
	lookPath func(name string) (string, error)
	// cloneTemplate fetches a git custom-template source into a staging dir
	// and returns the resolved commit SHA. nil means "no clone available"
	// (offline): a cold cache for a git source then errors clearly rather
	// than silently restoring a suppressed embedded scaffold. Tests inject a
	// local-remote/fake; production wires the real provider-aware clone via
	// withTemplateClone / EnableRealTemplateClone.
	cloneTemplate templateCloneFunc
	// cacheFS holds the template cache. It stays put when a run swaps
	// props.FS for a buffer, because the cache is not the project's output.
	cacheFS afero.Fs
	// lastCommit says what git could give back; nil asks git itself.
	lastCommit committedFunc
	// rules caches the project's .gtb/ignore for the run, so both write paths
	// resolve against the same set. Loaded lazily by ignoreRules.
	rules *IgnoreRules
	// rulesErr is why .gtb/ignore could not be read. Every write returns it.
	rulesErr error
	// conflicts accumulates the files this run left alone, for the
	// end-of-run summary. Reset at the start of each regeneration.
	conflicts conflictLog

	// written are the files this run wrote whole, by project path.
	written map[string]bool

	// editingCommand is set while RegenerateEditedCommand re-renders a command.
	editingCommand bool
	// frameworkWarned is set once a run has said the version went unchecked.
	frameworkWarned bool

	// lintRetryDelay overrides the wait before the lint pass's one retry when
	// another golangci-lint holds the lock; nil means the default. Tests set
	// zero.
	lintRetryDelay *time.Duration
}

// withTemplateClone injects the git template-source clone implementation.
// Primarily for tests (a local bare remote or a fake); production code calls
// EnableRealTemplateClone to wire the provider-aware pkg/vcs/repo clone.
func (g *Generator) withTemplateClone(fn templateCloneFunc) {
	g.cloneTemplate = fn
}

func New(p *props.Props, cfg *Config) *Generator {
	return &Generator{
		props:    readOnlyProps(p),
		config:   cfg,
		versions: gomod.BuildInfoSource(),
		cacheFS:  withoutGuard(p.FS),
	}
}

// SetMCPEnabled records a command's MCP-exposure decision in the manifest and
// re-renders that single command's cmd.go so its setup.IncludeInMCP marker
// matches. It is the engine
// behind `gtb enable mcp` (enabled=true) and `gtb disable mcp` (enabled=false).
// A cmd.go that is kept leaves the decision recorded, and is ErrCommandFileKept.
func (g *Generator) SetMCPEnabled(ctx context.Context, commandPath string, enabled bool) error {
	verb := "disable"
	if enabled {
		verb = "enable"
	}

	edit := CommandEdit{
		Unchanged: "its MCP exposure",
		Apply:     fmt.Sprintf("gtb %s mcp %s --overwrite allow", verb, commandPath),
	}

	return g.editManifestCommand(ctx, commandPath, edit, func(cmd *ManifestCommand) {
		cmd.MCPEnabled = &enabled
	})
}

// SetMCPHints records a command's MCP hints in the manifest and re-renders
// its cmd.go so the generated setup.AnnotateMCP call matches. It is the engine
// behind `gtb annotate`: a set field replaces the recorded one, an unset field
// leaves it alone, and clear drops the block entirely. A cmd.go that is kept
// leaves the hints recorded, and is ErrCommandFileKept.
func (g *Generator) SetMCPHints(ctx context.Context, commandPath string, hints setup.MCPHints, clear bool) error {
	if err := ValidateMCPTitle(hints.Title); err != nil {
		return err
	}

	edit := CommandEdit{
		Unchanged: "its MCP annotations",
		Apply:     fmt.Sprintf("the same gtb annotate %s with --overwrite allow", commandPath),
	}

	return g.editManifestCommand(ctx, commandPath, edit, func(cmd *ManifestCommand) {
		if clear {
			cmd.MCPHints = nil

			return
		}

		cmd.MCPHints = ManifestMCPHintsFrom(mergeMCPHints(cmd.MCPHints.Setup(), hints))
	})
}

// ErrCommandFileKept is a change recorded in the manifest that did not reach the
// command, because its cmd.go was kept.
var ErrCommandFileKept = errors.NewSentinel("gtb.generator.command_file_kept",
	"recorded in the manifest but not applied, because cmd.go was kept")

// CommandEdit words the warning for an edit whose cmd.go was kept: what of the
// command did not change, and the command line that applies it.
type CommandEdit struct {
	Unchanged string
	Apply     string
}

// editManifestCommand applies mutate to one manifest command and re-renders
// that command's cmd.go through the targeted RegenerateCommand path. Unlike
// SetProtection (manifest-only) this changes generated code, so a protected
// command is refused with ErrCommandProtected rather than silently rewritten.
//
// The manifest is written before the regeneration, fatally: the pipeline
// re-writes it too, but that write is advisory, and writing first guarantees
// the decision is durable before cmd.go changes, so a failure cannot leave the
// two disagreeing.
func (g *Generator) editManifestCommand(ctx context.Context, commandPath string, edit CommandEdit, mutate func(*ManifestCommand)) error {
	pathParts := strings.Split(commandPath, "/")
	name := pathParts[len(pathParts)-1]
	parentPath := pathParts[:len(pathParts)-1]

	manifestPath := ManifestPathFor(g.config.Path)

	m, err := g.decodeManifestFile(manifestPath)
	if err != nil {
		return err
	}

	cmd := findCommandAt(m.Commands, parentPath, name)
	if cmd == nil {
		return errors.Newf("command %s not found in manifest", commandPath)
	}

	if err := g.CheckCommandEditable(commandPath); err != nil {
		return err
	}

	if err := ValidateArgs(cmd.Args); err != nil {
		return err
	}

	if err := ValidateArgNames(cmd.ArgNames, cmd.Args); err != nil {
		return err
	}

	mutate(cmd)

	if err := g.marshalManifestFile(manifestPath, m); err != nil {
		return err
	}

	return g.RegenerateEditedCommand(ctx, *cmd, parentPath, edit)
}

// RegenerateEditedCommand re-renders the cmd.go of a command whose manifest
// record has just been changed. A cmd.go that is kept is one warning and
// ErrCommandFileKept.
func (g *Generator) RegenerateEditedCommand(ctx context.Context, cmd ManifestCommand, parentPath []string, edit CommandEdit) error {
	g.editingCommand = true
	defer func() { g.editingCommand = false }()

	data, err := g.regenerateCommand(ctx, cmd, parentPath)
	if err != nil {
		return err
	}

	if !data.RegistrationKept {
		return nil
	}

	commandPath := path.Join(append(slices.Clone(parentPath), cmd.Name)...)
	g.warnEditKept(commandPath, edit)

	return errors.Wrap(ErrCommandFileKept, commandPath)
}

func (g *Generator) warnEditKept(commandPath string, edit CommandEdit) {
	relPath := path.Join("pkg/cmd", commandPath, "cmd.go")
	reason, fix := g.conflicts.keptReason(relPath), "To apply it and lose the edits in that file, run "

	g.props.Logger.Warn(fmt.Sprintf("%s: kept %s (%s), so %s did not change. The manifest records the change. %s%s.",
		commandPath, relPath, reason, edit.Unchanged, fix, edit.Apply))
}

// mergeMCPHints overlays the set fields of update onto base.
func mergeMCPHints(base, update setup.MCPHints) setup.MCPHints {
	if update.Title != "" {
		base.Title = update.Title
	}

	if update.ReadOnly != nil {
		base.ReadOnly = update.ReadOnly
	}

	if update.Destructive != nil {
		base.Destructive = update.Destructive
	}

	if update.Idempotent != nil {
		base.Idempotent = update.Idempotent
	}

	if update.OpenWorld != nil {
		base.OpenWorld = update.OpenWorld
	}

	return base
}

func PascalCase(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == '_' || r == ' '
	})
	for i, part := range parts {
		if len(part) > 0 {
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}

	return strings.Join(parts, "")
}

func (g *Generator) verifyProject() error {
	return g.verify(raisesFramework)
}

// verifyProjectAsIs is verifyProject for a run that leaves go.mod alone.
func (g *Generator) verifyProjectAsIs() error {
	return g.verify(leavesFramework)
}

func (g *Generator) verify(framework frameworkWrite) error {
	manifestPath := filepath.Join(g.config.Path, ".gtb", "manifest.yaml")

	if _, err := g.props.FS.Stat(manifestPath); os.IsNotExist(err) {
		return errors.Wrapf(ErrNotGoToolBaseProject, "at %q; run 'generate skeleton' first", g.config.Path)
	}

	// The manifest file is present (Stat above), so a load failure here is a
	// corrupt/undecodable manifest — surface it rather than silently passing
	// verification and skipping the version-compatibility gate.
	m, err := g.loadManifest()
	if err != nil {
		return err
	}

	if err := g.checkIgnoreRules(); err != nil {
		return err
	}

	if err := g.checkManifestVersion(m); err != nil {
		return err
	}

	return g.checkFramework(framework)
}

func (g *Generator) checkManifestVersion(m *Manifest) error {
	cliVer := g.props.Version.GetVersion()

	// Dev builds bypass checks
	if cliVer == "" || g.props.Version.IsDevelopment() {
		return nil
	}

	manifestVer := m.Version.GoToolBase

	// A dev-build (or version-less) manifest is refused by a released CLI with a
	// message naming the real condition — "generated by a dev build" — rather
	// than the misleading "your gtb is older than the manifest" wording, which
	// sent operators to upgrade a CLI that is already current.
	if manifestVer == "dev" {
		return errors.Newf("this project's manifest was generated by a development build of gtb; regenerate it with a released gtb (current: %s) before continuing", cliVer)
	}

	if manifestVer == "" {
		return errors.Newf("this project's manifest does not record the gtb version it was generated with; regenerate it with a released gtb (current: %s) before continuing", cliVer)
	}

	if version.CompareVersions(cliVer, manifestVer) < 0 {
		return errors.Newf("current gtb version (%s) is lower than the version specified in the manifest (%s). Please update gtb: gtb update, or gtb update --version %s", cliVer, manifestVer, manifestVer)
	}

	if version.CompareVersions(cliVer, manifestVer) > 0 {
		g.checkBreakingChanges(manifestVer, cliVer)
	}

	return nil
}

func (g *Generator) checkBreakingChanges(manifestVer, cliVer string) {
	for ver, msg := range BreakingChanges {
		// If version is newer than manifest AND older than or equal to current CLI
		// using > and <= comparisons
		if version.CompareVersions(ver, manifestVer) > 0 && version.CompareVersions(ver, cliVer) <= 0 {
			g.props.Logger.Warn("project update required", "version", ver, "message", msg)
		}
	}
}

func (g *Generator) getImportPath() (string, error) {
	moduleName, err := g.getModuleName()
	if err != nil {
		return "", err
	}

	cmdSubPath, err := g.getCommandPath()
	if err != nil {
		return "", err
	}

	relCmdPath, err := filepath.Rel(g.config.Path, cmdSubPath)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s/%s", moduleName, relCmdPath), nil
}
