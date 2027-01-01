package root

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/spf13/afero"
	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/config/cliflags"
	"gitlab.com/phpboyscout/go/errorhandling"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go/output"

	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/internal/pkgmanager"
	cmdchangelog "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/changelog"
	cmdconfig "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/config"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/docs"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/doctor"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/initialise"
	cmdman "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/man"
	cmdtelemetry "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/telemetry"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/update"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/version"
	"gitlab.com/phpboyscout/go-tool-base/pkg/credentialposture"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/forge"
	setuptelemetry "gitlab.com/phpboyscout/go-tool-base/pkg/setup/telemetry"
	"gitlab.com/phpboyscout/go-tool-base/pkg/telemetry"
	ver "gitlab.com/phpboyscout/go-tool-base/pkg/version"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
)

// Compile-time check: *telemetry.Collector implements props.TelemetryCollector.
var _ p.TelemetryCollector = (*telemetry.Collector)(nil)

// ErrUpdateComplete is returned by PersistentPreRunE when a self-update has
// completed successfully.
//
// It is terminal AND successful, which is why it carries an Outcome rather than
// a special case in Execute. Everything about how it should be reported — exit
// zero, say so at warn level, and say this instead of the error's own text —
// travels with the sentinel that means it, so Execute needs no branch and a
// downstream tool can declare its own terminal errors the same way. See spec
// 0002 D10 in the errorhandling wiki.
//
// NewSentinel rather than New: a package-level New captures its stack at
// package initialisation, which points at runtime.doInit rather than anywhere
// the error was returned from.
var ErrUpdateComplete = errorhandling.WithOutcome(
	errors.NewSentinel("gtb.update_complete", "update complete — restart required"),
	errorhandling.Outcome{
		Code:    0,
		Level:   slog.LevelWarn,
		Message: "update complete — please run the command again",
	},
)

// rootState holds per-command mutable state, avoiding package-level variables
// that would be shared across multiple NewCmdRoot calls in the same process.
type rootState struct {
	cfgPaths            []string
	redirectingToUpdate bool
	watching            bool
	// watchStop tears down the config watcher started by startConfigWatch.
	// Retained (rather than discarded) so shutdown is deterministic instead of
	// purely contextual — an embedder driving the tree with a background
	// context could otherwise never stop the fsnotify/poll goroutines. See the
	// config-family follow-ups spec (F10).
	watchStop func()
	// watchOpts are passed to Store.Watch. Nil in production (the store picks
	// its own defaults); a test seam for injecting a config.WithWatcher fake.
	watchOpts []config.WatchOption
	// detector finds the package manager that owns this binary. Nil in
	// production (pkgmanager.New); a test seam.
	detector packageDetector
	packaged *bool
}

type packageDetector interface {
	Detect(ctx context.Context, exe string) (pkgmanager.Install, bool)
}

// packageManaged reports whether a package manager owns the running binary. It
// may run that manager's query, so ask it only before acting on the answer
// (spec 0097 D7). One run asks once.
func (s *rootState) packageManaged(ctx context.Context, props *p.Props) bool {
	if s.packaged != nil {
		return *s.packaged
	}

	detector := s.detector
	if detector == nil {
		detector = pkgmanager.New()
	}

	var (
		install pkgmanager.Install
		owned   bool
	)

	if exe, err := os.Executable(); err == nil {
		install, owned = detector.Detect(ctx, exe)
	}

	if owned {
		props.Logger.Debug("update check skipped: package manager", "manager", install.Manager, "package", install.Package)
	}

	s.packaged = &owned

	return owned
}

func newRootState() *rootState {
	return &rootState{}
}

// FlagValues holds the command-line flag values extracted from cobra command.
type FlagValues struct {
	Debug bool
}

// ConfigLoadOptions holds the options needed for loading configuration.
type ConfigLoadOptions struct {
	CfgPaths    []string
	ConfigPaths []string
	Props       *p.Props
	AllowEmpty  bool

	// bootstrap marks a bootstrap pass, which decodes the same files the
	// full store does and so leaves the multi-document warning to it.
	bootstrap bool

	// SourcesOptional treats every config source as optional, for a command
	// that opts out of the config check: doctor and config convert must run
	// on a tool whose required source is missing, since they are how the
	// user finds out and puts it right.
	SourcesOptional bool

	// ProjectConfigPath is the discovered project-local ".<tool>.yaml" (a
	// repo-root config layer), or "" when none applies (no file, or an
	// explicit --config suppressed it). When set it is layered as the
	// highest-precedence file — but a hostile clone must not be able to
	// downgrade security posture through it, so unless the directory is
	// trusted (setup.IsProjectConfigTrusted) its security-sensitive keys are
	// stripped and it is read-only. See projectLayerBackend.
	ProjectConfigPath string

	// Flags is the dispatched command's full flag set (local + inherited).
	// Changed flags become the store's highest-precedence layer; nil skips
	// the layer (reload paths that outlive the invocation's flag values).
	Flags *pflag.FlagSet
	// BoundFlags maps config keys to author-declared flags whose names do
	// not follow the hyphen-to-dot convention (WithBoundFlags).
	BoundFlags map[string]*pflag.Flag

	// trusting is the project-local file the command is about to trust.
	trusting string

	droppedProject *droppedKeys
}

func (opts ConfigLoadOptions) notFromProject() notFromProject {
	return notFromProject{spec: opts.Props.Tool.Config, dropped: opts.droppedProject}
}

// extractFlags extracts and validates command-line flags from cobra command.
// Only --debug needs pre-config extraction (it steers logging before the
// store exists); every other flag reaches configuration through the flags
// layer bound at store construction.
func extractFlags(cmd *cobra.Command) (*FlagValues, error) {
	debug, err := cmd.Flags().GetBool("debug")
	if err != nil {
		return nil, errors.Wrap(err, "failed to get debug flag")
	}

	return &FlagValues{Debug: debug}, nil
}

// projectConfigLayer returns the discovered project-local ".<tool>.yaml", or
// ".<tool>" in any linked format (a repo-root config layer, found by walking
// up from the working directory), or "" when none applies. Two candidates in
// one directory are an error (spec 0204 D16). It is layered as the highest-precedence file so it
// deep-merges over the default config paths (env + flags still override it). A
// convention like .editorconfig — a tool opts out by not having the file.
//
// An explicit --config suppresses the layer entirely. That flag replaces the
// default paths rather than adding to them, which is the whole reason it is
// declared with the defaults as its default value: naming a config file means
// "use this one". A project-local file the caller did not name — and may not
// know is there — must not override files they did name, because nothing on the
// command line would explain the resulting settings.
//
// The returned path is handled specially at store construction: unless the
// directory is trusted, its security-sensitive keys are stripped so a hostile
// clone cannot downgrade update verification or telemetry consent (see
// projectLayerBackend and setup.IsProjectConfigTrusted).
func projectConfigLayer(props *p.Props, cmd *cobra.Command) (string, error) {
	if cmd.Flags().Changed("config") {
		return "", nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		return "", nil //nolint:nilerr // no working directory means no project file to find, as it always has
	}

	found, err := setup.FindProjectConfig(props.FS, props.Tool, cwd, setup.ConfigCodecsIn(props.GetFeatures()))
	warnIgnoredProjectConfig(props, slices.DeleteFunc(found.Ignored, func(file setup.IgnoredProjectConfig) bool {
		return file.Trustable && file.Path == cmdconfig.AboutToTrust(cmd, found)
	}))

	if err != nil || found.Path == "" {
		return "", err
	}

	props.Logger.Debug("project config layer found", "file", found.Path)

	return found.Path, nil
}

func warnIgnoredProjectConfig(props *p.Props, ignored []setup.IgnoredProjectConfig) {
	for _, file := range ignored {
		use := fmt.Sprintf("--config %s", file.Path)
		if file.Trustable && props.GetFeatures().Enabled(p.ConfigCmd) {
			use = fmt.Sprintf("%s config trust %s", props.Tool.Name, file.Path)
		}

		props.Logger.Warn("ignoring a project-local config file: "+file.Reason, "file", file.Path, "to use it", use)
	}
}

// ErrNoConfigFile reports that none of the candidate config files exist.
//
// config v0.2.0 supplied this as ErrNoFilesFound. The Store does not: a missing
// file is an empty layer, not an error, because in a layered model there is
// nothing unusual about a layer being absent. GTB still needs the distinction —
// it is what gates auto-initialise — so the sentinel is owned here.
var ErrNoConfigFile = errors.NewSentinel("gtb.root.no_config_file", "no config file found")

// buildConfigStore constructs the configuration store for a command.
//
// The layers are the tool's declared stack (props.Tool.ResolveConfigLayers),
// appended lowest precedence first, so the declaration is the precedence
// (spec 0204 D1). Undeclared, the order is:
//
//  1. defaults: assets/config.yaml merged across every registered bundle, then
//     the tool's explicit ConfigPaths embedded assets. A user file that omits a
//     key resolves to the shipped default (segregated-default-config spec, D4).
//  2. files: --config paths if given, otherwise the defaults
//  3. project: a discovered project-local .<tool>.yaml, trust-filtered
//  4. env: environment variables under the tool's prefix
//  5. flags: changed CLI flags
func buildConfigStore(ctx context.Context, opts ConfigLoadOptions) (*config.Store, error) {
	spec := opts.Props.Tool.ResolvedConfigSpec()
	if err := p.ValidateConfigSpec(spec); err != nil {
		return nil, err
	}

	opts.droppedProject = &droppedKeys{}

	byLayer, env, err := configLayerOpts(opts)
	if err != nil {
		return nil, err
	}

	if len(spec.Sources) > 0 {
		if err := addSourceLayers(ctx, opts, spec, byLayer); err != nil {
			return nil, err
		}
	}

	storeOpts := []config.StoreOption{}
	for _, layer := range spec.Layers {
		storeOpts = append(storeOpts, byLayer[layer]...)
	}

	store, err := config.NewStore(ctx, spec.WithKeyCase(storeOpts)...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to load config")
	}

	reportWithheldEnv(opts.Props, slices.Sorted(slices.Values(append(env.withheld(store.Snapshot()), withheldByNameEnv(opts.Props)...))))
	opts.Props.DroppedProjectKeys = opts.droppedProject.list()

	return store, nil
}

// configLayerOpts returns the store options each built-in layer contributes,
// and the recorder of the env layer's variables, nil when no key is file-only.
// A layer with nothing to contribute (no prefix, no flags, no project file)
// maps to none.
func configLayerOpts(opts ConfigLoadOptions) (map[p.ConfigLayer][]config.StoreOption, *envRecorder, error) {
	byLayer := map[p.ConfigLayer][]config.StoreOption{}
	codecs := setup.ConfigCodecsIn(opts.Props.GetFeatures())

	if defaults := setup.AssetSource(opts.Props, setup.DefaultsAssetPath); defaults != nil {
		byLayer[p.LayerDefaults] = append(byLayer[p.LayerDefaults], config.WithReaders(*defaults))
	}

	embedded, err := embeddedSources(opts, codecs)
	if err != nil {
		return nil, nil, err
	}

	if len(embedded) > 0 {
		byLayer[p.LayerDefaults] = append(byLayer[p.LayerDefaults], config.WithReaders(embedded...))
	}

	if err := fileLayerOpts(opts.Props.GetConfigFS(), opts, codecs, byLayer); err != nil {
		return nil, nil, err
	}

	var env *envRecorder

	if prefix := opts.Props.Tool.EnvPrefix; prefix != "" {
		var opt config.StoreOption

		opt, env = envLayer(prefix, opts.Props.Tool.Config.EnvDenials())
		byLayer[p.LayerEnv] = []config.StoreOption{opt}
	}

	// Only flags the user actually changed contribute (the backend walks
	// pflag's Visit), so a flag at its default never clobbers configuration.
	if opts.Flags != nil {
		byLayer[p.LayerFlags] = []config.StoreOption{cliflags.With(opts.Flags, flagBindings(opts.BoundFlags)...)}
	}

	return byLayer, env, nil
}

// fileLayerOpts adds the file-backed layers to byLayer: the user's config
// files and, when discovered, the project-local file. It also enforces the
// missing-config gate.
func fileLayerOpts(fsys config.FS, opts ConfigLoadOptions, codecs []setup.ConfigCodec, byLayer map[p.ConfigLayer][]config.StoreOption) error {
	fileCodecs, err := codecsFor(codecs, opts.CfgPaths)
	if err != nil {
		return err
	}

	// Only files that actually exist are declared as layers. A non-existent
	// file contributes nothing to resolution, and declaring it anyway makes it
	// a candidate write target — which is how a write to the user's config
	// wrongly routed to a missing system /etc path. Deciding what is real
	// before the store is constructed is GTB's job, not the store's.
	existing, err := existingConfigPaths(fsys, opts.CfgPaths)
	if err != nil {
		return err
	}

	// A discovered project-local ".<tool>.yaml" counts toward "a config file
	// exists" for the missing-config gate, even though it is layered separately
	// from the user's own config files (it may be the only config a
	// repository-scoped run has).
	projectExists := opts.ProjectConfigPath != "" && projectConfigExists(fsys, opts.ProjectConfigPath)

	// The missing-config gate. auto-initialise depends on the distinction
	// between "no config file exists" and "a file exists but is empty".
	if len(existing) == 0 && !projectExists && !opts.AllowEmpty {
		return ErrNoConfigFile
	}

	// The one deliberate exception to the existence rule: the write target —
	// the highest-precedence path — is always declared so a write has somewhere
	// to land and can create the file. It never triggers the missing-file
	// re-read that other absent layers would, because it is the written
	// backend (staged, not reloaded).
	byLayer[p.LayerFiles] = append(byLayer[p.LayerFiles], userFileBackends(fsys, opts, declaredConfigPaths(existing, opts.CfgPaths), fileCodecs)...)

	// The project-local layer is subject to the trust filter: an untrusted
	// file has its security-sensitive keys stripped and is read-only (writes
	// route to the user's own config instead of the repository file).
	if projectExists {
		codec, err := setup.ConfigCodecFor(codecs, opts.ProjectConfigPath)
		if err != nil {
			return err
		}

		byLayer[p.LayerProject] = []config.StoreOption{config.WithBackend(projectLayerBackend(opts, fsys, opts.documentWarning(codec)))}
	}

	return nil
}

// userFileBackends layers the user's config files, filtering any that sit in a
// config directory inside a git checkout (checkoutHomeFilter).
func userFileBackends(fsys config.FS, opts ConfigLoadOptions, paths []string, codecs map[string]config.Codec) []config.StoreOption {
	inCheckout := userConfigInCheckout(opts.Props)
	out := make([]config.StoreOption, 0, len(paths))

	for _, path := range paths {
		codec := opts.documentWarning(codecs[path])
		if inCheckout(path) {
			codec = checkoutHomeFilter(codec, opts.Props.Logger)
		}

		out = append(out, config.WithBackend(config.NewCodecBackend(fsys, path, codec)))
	}

	return out
}

// codecsFor picks every declared path's codec before anything is read,
// present or not: an absent one may become the write target.
func codecsFor(codecs []setup.ConfigCodec, paths []string) (map[string]config.Codec, error) {
	out := make(map[string]config.Codec, len(paths))

	for _, path := range paths {
		codec, err := setup.ConfigCodecFor(codecs, path)
		if err != nil {
			return nil, err
		}

		out[path] = codec
	}

	return out, nil
}

// flagBindings maps author-declared bound flags (WithBoundFlags) onto flag
// backend options; every other flag maps by the hyphen-to-dot convention.
func flagBindings(boundFlags map[string]*pflag.Flag) []cliflags.Option {
	// --config names the files to read and is never itself configuration.
	// Bound as the key "config" it would sit above every file and hide the
	// config.* subtree, config.sources included (spec 0204). An empty key is
	// how the flag backend is told to skip a flag.
	flagOpts := make([]cliflags.Option, 0, len(boundFlags)+1)
	flagOpts = append(flagOpts, cliflags.Bind("config", ""))

	for key, flag := range boundFlags {
		if flag != nil {
			flagOpts = append(flagOpts, cliflags.Bind(flag.Name, key))
		}
	}

	return flagOpts
}

// existingConfigPaths returns the subset of paths that exist on disk, in the
// same order.
//
// The Store tolerates a missing file silently, and Sources() lists every path
// that was declared whether or not it loaded — so neither answers which files
// are real. Asking the filesystem directly does. A path that exists but cannot
// be read (a permissions problem, a broken mount) is a hard error rather than
// silently dropped: treating it as absent would fall back to defaults and hide
// a real fault.
func existingConfigPaths(fsys config.FS, paths []string) ([]string, error) {
	existing := make([]string, 0, len(paths))

	for _, path := range paths {
		switch _, err := fsys.Stat(path); {
		case err == nil:
			existing = append(existing, path)
		case errors.Is(err, fs.ErrNotExist):
			continue
		default:
			return nil, errors.Wrapf(err, "checking config file %s", path)
		}
	}

	return existing, nil
}

// projectConfigExists reports whether the project-local config file is present
// on disk. A path that exists but cannot be stat'd is treated as absent — the
// project layer is an optional convenience, not a hard dependency, so a broken
// stat degrades to "not layered" rather than failing the whole bootstrap.
func projectConfigExists(fsys config.FS, path string) bool {
	_, err := fsys.Stat(path)

	return err == nil
}

// declaredConfigPaths returns the config files to declare as store layers: every
// file that exists, plus the write target when it does not.
//
// The write target is the highest-precedence declared path (the last in all) —
// where a write lands and, when absent, is created. Keeping it in the list even
// when it does not exist is the sole exception to declaring only real files;
// every other absent path is excluded so it can neither shadow resolution nor
// capture a write. The target keeps its precedence position (last), so it still
// wins on read once written.
func declaredConfigPaths(existing, all []string) []string {
	if len(all) == 0 {
		return existing
	}

	writeTarget := all[len(all)-1]
	if slices.Contains(existing, writeTarget) {
		return existing
	}

	return append(slices.Clone(existing), writeTarget)
}

// embeddedSources reads the tool's explicit embedded config assets into named
// sources.
func embeddedSources(opts ConfigLoadOptions, codecs []setup.ConfigCodec) ([]config.NamedSource, error) {
	sources := make([]config.NamedSource, 0, len(opts.ConfigPaths))

	for _, path := range opts.ConfigPaths {
		codec, err := setup.ConfigCodecFor(codecs, path)
		if err != nil {
			return nil, err
		}

		src := setup.AssetSource(opts.Props, path)
		if src == nil {
			continue
		}

		if src.Content, err = asYAML(codec, path, src.Content); err != nil {
			return nil, errors.Wrapf(err, "decoding embedded %s", path)
		}

		sources = append(sources, *src)
	}

	return sources, nil
}

// asYAML re-encodes an embedded document for the store's in-memory layer,
// which reads only YAML.
func asYAML(codec config.Codec, path string, content []byte) ([]byte, error) {
	if _, ok := codec.(config.YAMLCodec); ok {
		return content, nil
	}

	docs, err := codec.Decode(path, content)
	if err != nil {
		return nil, err
	}

	merged := map[string]any{}
	for _, doc := range docs {
		maps.Copy(merged, doc)
	}

	return yaml.Marshal(merged)
}

// resolveBootstrapConfig loads configuration for cmd, applying the tool's
// bootstrap policy. It relaxes the missing-config gate for commands that opt out
// (Tool.Bootstrap.SkipConfigCheck or the setup.SkipConfigCheck annotation) and
// heals a missing config via a non-interactive init when Tool.Bootstrap.
// AutoInitialise is set and the init feature is enabled. SkipConfigCheck takes
// precedence over AutoInitialise: a command that declared it owns bootstrap is
// never auto-initialised for. Neither branch skips the framework bootstrap
// itself — only the missing-config outcome changes, preserving the
// "bootstrap always runs" invariant (2026-06-12-bootstrap-prerun-traversal).
// Without auto-initialise, an unattended run starts on the defaults instead of
// failing (spec 0208 D8).
func resolveBootstrapConfig(props *p.Props, cmd *cobra.Command, configPaths, cfgPaths []string, boundFlags map[string]*pflag.Flag) (*config.Store, error) {
	initEnabled := props.GetFeatures().Enabled(p.InitCmd)
	skipConfigCheck := setup.SkipsConfigCheck(cmd) ||
		props.Tool.Bootstrap.MatchesSkipList(cmd.Name(), cmd.CommandPath())

	allowEmpty := !initEnabled || skipConfigCheck

	// Before the store, and before auto-initialise could write a fresh file
	// over the question: a tool whose own format changed must not start on
	// nothing (spec 0204 D14). An explicit --config names its own files.
	if !skipConfigCheck && !cmd.Flags().Changed("config") {
		if old, want := setup.StrandedConfig(props.FS, props.Tool, cfgPaths); old != "" {
			return nil, setup.ConfigFormatChangedError(props, old, want)
		}
	}

	projectPath, err := projectConfigLayer(props, cmd)
	if err != nil {
		return nil, err
	}

	loadOpts := ConfigLoadOptions{
		CfgPaths:          cfgPaths,
		ConfigPaths:       configPaths,
		Props:             props,
		AllowEmpty:        allowEmpty,
		SourcesOptional:   skipConfigCheck,
		Flags:             cmd.Flags(),
		BoundFlags:        boundFlags,
		ProjectConfigPath: projectPath,
		trusting:          cmdconfig.AboutToTrust(cmd, setup.ProjectConfig{Path: projectPath}),
	}

	cfg, err := buildConfigStore(cmd.Context(), loadOpts)
	if err != nil {
		// Auto-initialise heals a genuinely missing config: run a
		// non-interactive init (no credential wizards) to write the default
		// localised config, then load it for real. ErrNoConfigFile is only
		// returned when AllowEmpty is false — i.e. init is enabled and the
		// command did not opt out — so the gate needs no further conjuncts.
		if errors.Is(err, ErrNoConfigFile) {
			if props.Tool.Bootstrap.AutoInitialise {
				return autoInitialiseConfig(cmd.Context(), props, loadOpts)
			}

			return loadUnattendedWithoutConfig(cmd.Context(), props, loadOpts, err)
		}

		return nil, err
	}

	return cfg, nil
}

// loadUnattendedWithoutConfig starts a run with no config file on the defaults,
// the environment and the flags when nobody is there to run init (spec 0208
// D8); a person keeps noFile and its hint. Whether the run is unattended is
// read from the source-free bootstrap store, so deciding builds no config
// source.
func loadUnattendedWithoutConfig(ctx context.Context, props *p.Props, opts ConfigLoadOptions, noFile error) (*config.Store, error) {
	opts.AllowEmpty = true

	probe, err := bootstrapStore(ctx, opts, props.Tool.ResolvedConfigSpec().Layers)
	if err != nil {
		return nil, err
	}

	reason := unattendedReason(props, probe.View())
	if reason == "" {
		return nil, noFile
	}

	props.Logger.Info("no config file found; starting on the defaults, the environment and the flags", "reason", reason)

	return buildConfigStore(ctx, opts)
}

// autoInitialiseConfig heals a missing configuration by running a
// non-interactive init (credential wizards suppressed) to write the default
// localised config, then reloads it. It is invoked by the root pre-run only
// when Tool.Bootstrap.AutoInitialise is set, the init feature is enabled, and
// the initial load failed with ErrNoConfigFile. The reload uses
// AllowEmpty:false so a genuinely broken init surfaces an error rather than
// silently masking it with embedded defaults.
func autoInitialiseConfig(ctx context.Context, props *p.Props, opts ConfigLoadOptions) (*config.Store, error) {
	return autoInitialiseConfigIn(ctx, setup.ConfigDir(props.Tool), props, opts)
}

func autoInitialiseConfigIn(ctx context.Context, dir string, props *p.Props, opts ConfigLoadOptions) (*config.Store, error) {
	if dir == "" {
		return nil, errors.New("auto-initialise: cannot resolve config directory (no home directory from HOME or the user's account)")
	}

	props.Logger.Debug("No config file found; auto-initialising default configuration")

	// With no Initialisers supplied the credential wizards cannot run: only
	// the base configuration is written.
	if _, err := setup.Initialise(ctx, props, setup.InitOptions{Dir: dir}); err != nil {
		return nil, errors.Wrap(err, "auto-initialise failed")
	}

	opts.AllowEmpty = false

	cfg, err := buildConfigStore(ctx, opts)
	if err != nil {
		return nil, errors.Wrap(err, "auto-initialise: reload after init failed")
	}

	return cfg, nil
}

// reloadLoggingObserver returns the config observer that re-applies logging
// configuration on every reload, against the snapshot that triggered it. It is
// the hot-reload half of logging setup: without it a reloaded log.level/log.format
// changes the store but never the logger. The --debug flag still wins (see
// configureLogging), so a reload cannot downgrade an explicit --debug.
func reloadLoggingObserver(props *p.Props, flags *FlagValues) func(config.Observed) error {
	return func(o config.Observed) error {
		configureLogging(props, flags, o)

		return nil
	}
}

// configureLogging sets up logging based on debug flag and config values.
func configureLogging(props *p.Props, flags *FlagValues, cfg config.Reader) {
	// Apply debug flag first. SetLevel/SetFormatter are no-ops for an injected
	// plain *slog.Logger (which owns its own level); they take effect on GTB's
	// default Charm-backed logger, which implements Leveller/Reformatter.
	if flags.Debug {
		logger.SetLevel(props.Logger, slog.LevelDebug)
		props.GetLogLevel().Set(slog.LevelDebug)
	} else if level, err := logger.ParseLevel(cfg.GetString(setup.ConfigKeyLogLevel)); err == nil {
		// Apply config-based log level if debug flag is not set
		logger.SetLevel(props.Logger, mapLogLevel(level))
		props.GetLogLevel().Set(mapLogLevel(level))
	}

	// Apply log format from config
	switch cfg.GetString(setup.ConfigKeyLogFormat) {
	case "json":
		logger.SetFormatter(props.Logger, logger.JSONFormatter)
	case "logfmt":
		logger.SetFormatter(props.Logger, logger.LogfmtFormatter)
	}
}

func mapLogLevel(level logger.Level) slog.Level {
	switch level {
	case logger.DebugLevel:
		return slog.LevelDebug
	case logger.InfoLevel:
		return slog.LevelInfo
	case logger.WarnLevel:
		return slog.LevelWarn
	case logger.FatalLevel, logger.ErrorLevel:
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// UpdateCheckResult holds the result of checking for updates.
type UpdateCheckResult struct {
	HasUpdated bool
	ShouldExit bool
	Error      error
}

// updatesLeftAlone reports whether the installer or the user has already
// taken updates out of the tool's hands: no probe, no reminder, and no
// enabled-policy block. The error is a corrupt pin marker, which reads as no pin
// and is reported only once a check is about to run, so CI, exempt commands
// and throttled runs stay quiet.
func updatesLeftAlone(props *p.Props) (bool, error) {
	// A managed install is quieter than a pin: not even the marker is read
	// (spec 0217 D3).
	if m, ok := setup.ManagedInstallFromEnv(props.Tool.EnvPrefix); ok {
		props.Logger.Debug("update check skipped: managed install", "manager", m.Manager, "variable", m.ManagerVariable)

		return true, nil
	}

	// A pin is a choice the user already made (spec 0104 D6).
	pinned, pinErr := setup.GetPinnedVersion(props.FS, props.Tool)
	if pinned != "" {
		props.Logger.Debug("update check skipped: pinned", "version", pinned)

		return true, nil
	}

	return false, pinErr
}

func logUpdateCheck(props *p.Props, pinErr error) {
	if pinErr != nil {
		props.Logger.Warn(fmt.Sprintf("ignoring the update pin: %v", pinErr))
	}

	if age, ok := setup.TimeSinceLast(props.FS, props.Tool, setup.CheckedKey); ok {
		props.Logger.Debug("time since last update check", "duration", age)
	} else {
		props.Logger.Debug("no update check recorded yet")
	}
}

// checkForUpdates handles the version checking and update prompting logic.
func checkForUpdates(ctx context.Context, cmd *cobra.Command, props *p.Props, state *rootState) *UpdateCheckResult {
	result := &UpdateCheckResult{}

	leftAlone, pinErr := updatesLeftAlone(props)
	if leftAlone {
		return result
	}

	// One pinned view for the whole check, so the policy, CI gate and
	// interval agree with each other even under a mid-sequence reload.
	view := props.Config.View()

	policy := p.ResolveUpdatePolicy(props.Tool.UpdatePolicy, view.GetString(setup.ConfigKeyUpdatePolicy))

	// Persistent out-of-date reminder from the cached latest version: emitted
	// every invocation (even when the network check is throttled below), so a
	// user who declined an update — or runs a disabled-policy tool — keeps
	// being reminded. Suppressed when unattended (CI, or no terminal), where
	// no check runs to keep the cached version current.
	if unattendedReason(props, view) == "" {
		warnIfBehindCached(ctx, props, state)
	}

	if !updateCheckProceeds(ctx, updateCheckSkip(props, view, cmd, state), props, result, state, policy) {
		return result
	}

	if state.packageManaged(ctx, props) {
		return result
	}

	logUpdateCheck(props, pinErr)

	// Started before the updater is built, because a step doesn't need one.
	stepsDone := startUpdateCheckSteps(ctx, props)

	selfUpdater, err := setup.NewUpdater(ctx, props, "", false)
	if err != nil {
		props.Logger.Error("failed to create updater", "error", err)
		stepsDone()
		stampFailedCheck(props)

		return result
	}

	var (
		isLatestVersion bool
		message         string
	)

	// The passive pre-run check must never block a command for long: a captive
	// portal or firewalled release host would otherwise stall every invocation
	// for the download-sized updateTimeout (5m). Bound this probe by the short
	// VersionCheckTimeout; the full budget is reserved for an explicit `update`
	// run (performUpdate below, which uses update.Update's own timeout).
	checkCtx, cancel := context.WithTimeout(ctx, setup.VersionCheckTimeout)
	defer cancel()

	spinErr := output.New().Spin(checkCtx, "Checking for latest version", func(ctx context.Context) error {
		var versionErr error

		isLatestVersion, message, versionErr = selfUpdater.IsLatestVersion(ctx)

		return versionErr
	})

	stepsDone()

	if spinErr != nil {
		props.Logger.Error("failed to check for latest version", "error", spinErr)
		stampFailedCheck(props)

		return result
	}

	props.Logger.Debug("Version check results", "version", props.Version.GetVersion(), "latest", isLatestVersion, "message", message)

	// Record the check time. When behind, the latest version is stored in the
	// last_checked marker body so warnIfBehindCached can remind on later runs
	// without a network call; when up to date, the body is cleared.
	recordCheckedVersion(ctx, props, selfUpdater, isLatestVersion)

	if reportVersionCheck(ctx, props, selfUpdater, isLatestVersion, message) {
		handleOutdatedVersion(ctx, props, result, state, policy)
	}

	return result
}

// reportVersionCheck logs the check's message and reports whether the running
// version is behind. One ahead of the latest release isn't: an update would
// refuse to go back to it.
func reportVersionCheck(ctx context.Context, props *p.Props, updater *setup.SelfUpdater, isLatest bool, message string) (behind bool) {
	if isLatest {
		props.Logger.Info(message)

		return false
	}

	props.Logger.Warn(message)

	latest, err := updater.GetLatestVersionString(ctx)

	return err != nil || ver.CompareVersions(updater.CurrentVersion, latest) <= 0
}

// startUpdateCheckSteps starts every enabled feature's update-check step at
// once, each bounded by VersionCheckTimeout, and returns a wait for them, so
// neither the probe nor a step can starve the other (spec 0223 D76).
func startUpdateCheckSteps(ctx context.Context, props *p.Props) (wait func()) {
	var wg sync.WaitGroup

	for _, d := range props.GetFeatures().EnabledDescriptors() {
		steps, _ := features.ContributionsOf[setup.UpdateCheckStep](props.GetFeatures(), d.FeatureID(), setup.SlotUpdateCheck)
		for _, step := range steps {
			wg.Go(func() {
				stepCtx, cancel := context.WithTimeout(ctx, setup.VersionCheckTimeout)
				defer cancel()

				step(stepCtx, props)
			})
		}
	}

	return wg.Wait
}

// updateCheckProceeds reports whether the release probe runs. A run that skips
// it may still be blocked or warned, by what the last check cached.
func updateCheckProceeds(ctx context.Context, skip updateCheck, props *p.Props, result *UpdateCheckResult, state *rootState, policy p.UpdatePolicy) bool {
	switch skip {
	case updateCheckRuns:
		return true
	case updateThrottled:
		blockWhileBehindCached(ctx, props, result, state, policy)
	case updateSkippedNoTerminal:
		warnPolicyNotEnforced(ctx, props, state, policy)
	case updateSkipped:
	}

	return false
}

// isCIEnvironment reports whether the invocation should be treated as running
// in CI. It agrees with the two ways CI is signalled: the --ci flag / `ci`
// config key (reached through the config layers), and the bare CI=true
// environment variable that the forge initialisers already honour
// (pkg/setup/forge/profile.go). Config-flag and environment detection must not
// diverge — a real CI run that forgets --ci must still be recognised — so both
// the update-check gate and the telemetry-consent gate route through here.
func isCIEnvironment(view *config.View) bool {
	return view.GetBool("ci") || os.Getenv("CI") == "true"
}

// unattendedReason says why nobody can answer a question on this run, or ""
// when someone can: CI, or a stdin that is not a terminal (spec 0208 D1). It is
// Interactive alone, not setup.Promptable: an unsolicited prompt on the start
// path must never read a piped stdin, which under MCP stdio is the protocol.
func unattendedReason(props *p.Props, view *config.View) string {
	switch {
	case isCIEnvironment(view):
		return "CI environment"
	case !props.GetIO().Interactive():
		return "no terminal"
	default:
		return ""
	}
}

// updateCheck is whether the pre-run update check runs, and if not, whether the
// missing terminal was the only reason, or the interval at a terminal.
type updateCheck int

const (
	updateCheckRuns updateCheck = iota
	updateSkipped
	updateSkippedNoTerminal
	updateThrottled
)

// updateCheckSkip decides the pre-run update check. The terminal comes last, so
// updateSkippedNoTerminal means nothing else would have skipped it (spec 0208
// D7).
func updateCheckSkip(props *p.Props, view *config.View, cmd *cobra.Command, state *rootState) updateCheck {
	if !props.GetFeatures().Enabled(p.UpdateCmd) ||
		props.Version.IsDevelopment() ||
		state.redirectingToUpdate ||
		isCIEnvironment(view) {
		return updateSkipped
	}

	if setup.ExemptFromUpdateCheck(cmd) {
		return updateSkipped
	}

	interval := setup.ResolveCheckInterval(props.Tool.UpdateCheckInterval, view.GetString(setup.ConfigKeyUpdateCheckInterval))
	throttled := setup.SkipUpdateCheck(props.FS, props.Tool, cmd, interval)

	switch {
	case throttled && props.GetIO().Interactive():
		return updateThrottled
	case throttled:
		return updateSkipped
	case !props.GetIO().Interactive():
		return updateSkippedNoTerminal
	}

	return updateCheckRuns
}

func shouldSkipUpdateCheck(props *p.Props, view *config.View, cmd *cobra.Command, state *rootState) bool {
	return updateCheckSkip(props, view, cmd, state) != updateCheckRuns
}

// warnPolicyNotEnforced says that an enabled policy, which would block a person
// at a terminal, did not block a run with nobody to update it (spec 0208 D7).
func warnPolicyNotEnforced(ctx context.Context, props *p.Props, state *rootState, policy p.UpdatePolicy) {
	if policy != p.UpdatePolicyEnabled || state.packageManaged(ctx, props) {
		return
	}

	props.Logger.Warn(fmt.Sprintf("the enabled update policy is not enforced without a terminal: keep %s current by redeploying it or running '%s update'",
		props.Tool.Name, props.Tool.Name))
}

func updatePromptForm(runUpdate *bool) *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Key("run-update").
				Title("Do you want to run the update now?").
				Description("using an out of date version may result in incorrect functionality or configuration").
				Affirmative("Yes!").
				Negative("No.").
				Value(runUpdate),
		))
}

func handleOutdatedVersion(ctx context.Context, props *p.Props, result *UpdateCheckResult, state *rootState, policy p.UpdatePolicy) {
	// disabled: log that an update is available and carry on — no prompt, no
	// block. The persistent cached-version WARN keeps reminding on later runs.
	if policy == p.UpdatePolicyDisabled {
		props.Logger.Warn(fmt.Sprintf("a newer version is available — run '%s update' to upgrade when ready", props.Tool.Name))

		return
	}

	// Default to declining: without a usable TTY (cron, CI, piped stdin, MCP
	// stdio) the prompt cannot be answered, so runUpdate must stay false.
	// Defaulting to true here would silently self-update without consent.
	var runUpdate = false

	// Gate the prompt on a terminal rather than relying on the form to error
	// out on a non-terminal stdin — the assumption the MR !157 incident
	// disproved (huh forms hung the e2e suite on piped stdin). An unsolicited
	// prompt on the startup path does not get accessible mode's piped-stdin
	// route either: on MCP stdio that stdin is the protocol. When
	// non-interactive we skip the prompt deterministically without touching
	// stdin; the policy semantics below are unchanged (enabled still blocks with
	// the "update required" error, prompt still warns and continues).
	if props.GetIO().Interactive() {
		if err := setup.RunForm(ctx, props, updatePromptForm(&runUpdate)); err != nil {
			runUpdate = false

			props.Logger.Debug("update prompt unavailable; declining update", "error", err)
		}
	} else {
		props.Logger.Debug("update prompt skipped: non-interactive stdin")
	}

	if runUpdate {
		performUpdate(ctx, props, result, state)

		return
	}

	// Declined, or no usable prompt. enabled blocks: a required update that was
	// not performed is a hard, non-zero failure (never a masked continue).
	// prompt continues with a warning.
	if policy == p.UpdatePolicyEnabled {
		result.Error = errors.WithHintf(
			errors.Newf("an update to %s is required before continuing", props.Tool.Name),
			"Run '%s update' to upgrade.", props.Tool.Name)

		return
	}

	props.Logger.Warn(fmt.Sprintf("Continuing with an out of date version, please run '%s update' ASAP", props.Tool.Name))
}

// performUpdate runs the self-update and records the outcome on result: a
// successful update sets HasUpdated/ShouldExit (the caller exits 0 and asks the
// user to re-run); a failed update sets result.Error so the process exits
// non-zero rather than masking the failure.
func performUpdate(ctx context.Context, props *p.Props, result *UpdateCheckResult, state *rootState) {
	state.redirectingToUpdate = true

	if _, err := update.Update(ctx, props, "", false, props.GetIO().Out()); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			result.Error = errors.WithHint(
				errors.New("update timed out"),
				"Check your internet connection or try again later.")

			return
		}

		result.Error = err

		return
	}

	props.Logger.Warn("update complete please run command again to use the updated version")

	result.HasUpdated = true
	result.ShouldExit = true
}

// warnIfBehindCached emits a single out-of-date warning when the cached latest
// version (from a prior check) is newer than the running binary. It is the
// persistent reminder for users who declined an update or run a disabled-policy
// tool — and costs no network call. Skipped for development builds and for an
// install a package manager owns.
func warnIfBehindCached(ctx context.Context, props *p.Props, state *rootState) {
	if cached, behind := behindCached(props); behind && !state.packageManaged(ctx, props) {
		props.Logger.Warn(fmt.Sprintf("a newer %s is available: %s — run '%s update' to upgrade",
			props.Tool.Name, cached, props.Tool.Name))
	}
}

// behindCached returns the latest version the last check cached, and whether
// the running binary is older than it. A development build is never behind.
func behindCached(props *p.Props) (string, bool) {
	if props.Version.IsDevelopment() {
		return "", false
	}

	cached := setup.GetCheckedVersion(props.FS, props.Tool)

	return cached, cached != "" && ver.CompareVersions(props.Version.GetVersion(), cached) < 0
}

// blockWhileBehindCached keeps the enabled policy's block between checks: until
// the binary reaches the version the last check cached, every command at a
// terminal asks again and is refused if declined (#244). The cached version
// stands in for the release probe, so a throttled run makes no network call.
func blockWhileBehindCached(ctx context.Context, props *p.Props, result *UpdateCheckResult, state *rootState, policy p.UpdatePolicy) {
	if policy != p.UpdatePolicyEnabled {
		return
	}

	if _, behind := behindCached(props); !behind || state.packageManaged(ctx, props) {
		return
	}

	handleOutdatedVersion(ctx, props, result, state, policy)
}

// recordCheckedVersion stamps the last-checked marker. When the binary is not
// the latest it stores the latest release version in the marker body (so
// warnIfBehindCached can remind on later runs without a network round-trip);
// when up to date it clears the body. Best-effort: failures are non-fatal.
func recordCheckedVersion(ctx context.Context, props *p.Props, updater *setup.SelfUpdater, isLatest bool) {
	version := ""

	if !isLatest {
		if latest, err := updater.GetLatestVersionString(ctx); err == nil {
			version = latest
		}
	}

	if err := setup.SetCheckedVersion(props.FS, props.Tool, version); err != nil {
		props.Logger.Warn("unable to set last checked time", "error", err)
	}
}

// stampFailedCheck records that a check ran although it failed, keeping the
// latest version an earlier check cached. Without it a broken release source
// is retried on every invocation, and its credential resolved each time.
func stampFailedCheck(props *p.Props) {
	cached := setup.GetCheckedVersion(props.FS, props.Tool)
	if err := setup.SetCheckedVersion(props.FS, props.Tool, cached); err != nil {
		props.Logger.Warn("unable to set last checked time", "error", err)
	}
}

// NewCmdRoot creates the root command with Props wiring and optional subcommands.
func NewCmdRoot(props *p.Props, subcommands ...*setup.Command) *setup.Command {
	return NewCmdRootWithOptions(props, WithSubcommands(subcommands...))
}

// NewCmdRootWithConfig creates the root command for the CLI application.
// It accepts additional configuration file paths to be considered during initialization.
func NewCmdRootWithConfig(props *p.Props, configPaths []string, subcommands ...*setup.Command) *setup.Command {
	return NewCmdRootWithOptions(props,
		WithConfigPaths(configPaths...),
		WithSubcommands(subcommands...),
	)
}

// NewCmdRootWithOptions creates the root command, configured by the supplied
// [RootOption]s. This is the extensible constructor; [NewCmdRoot] and
// [NewCmdRootWithConfig] are thin wrappers over it. Use [WithBoundFlags] or
// [WithConventionBoundFlags] to wire CLI flags into the configuration
// precedence (flags > env > file > embedded > defaults).
// init enables cobra's root→leaf PersistentPreRunE traversal for the whole
// process. Without it, a downstream subcommand that defines its own
// PersistentPreRunE silently shadows the root bootstrap (config load, telemetry,
// update check) for that subtree; with it set, the framework bootstrap always
// runs first and a child hook runs after it. Cobra exposes this only as a
// package-global, so it is set exactly once here at package initialisation —
// which happens-before any command construction OR execution — rather than on
// every NewCmdRootWithOptions call. Writing it per-construction raced with a
// concurrent ExecuteContext reading the same global (two roots, or a construct
// alongside an execute, in one process). See spec
// 2026-06-12-bootstrap-prerun-traversal.
func init() {
	cobra.EnableTraverseRunHooks = true
}

func NewCmdRootWithOptions(props *p.Props, opts ...RootOption) *setup.Command {
	o := applyRootOptions(opts)

	// Default the required dependencies so the blessed construction path never
	// nil-derefs, even for a hand-built Props (tests, cmd/e2e, downstream tools
	// that skip props.New). A nil Logger/FS is a programmer error, but the root
	// cannot return one, so it fills them rather than panicking deep in a
	// command.
	if props.Logger == nil {
		props.Logger = logger.NewNoop()
	}

	if props.FS == nil {
		props.FS = afero.NewOsFs()
	}

	// Resolve the feature set for a literal Props (props.New has already done
	// it for one built the blessed way), from the registry and resolver the
	// options name, then fill the optional invariants: Collector
	// (NoopCollector), ErrorHandler, Version and Flags. The real
	// *telemetry.Collector is resolved later in the PersistentPreRunE;
	// ErrorHandler and Version must be non-nil before then because the
	// init/help paths return early and the update-check path dereferences
	// Version unconditionally. ApplyDefaults is the same routine props.New
	// uses, so struct-literal and New-built Props converge here (spec 0199 D4).
	resolveRootFeatures(props, o)
	props.ApplyDefaults()

	// Wire the logger into Assets so a malformed embedded bundle surfaces as a
	// WARN during merged structured reads instead of vanishing silently.
	props.Assets.SetLogger(props.Logger)

	// Feature-gated asset bundles: apply every enabled feature's registered
	// bundle before the command tree is built, so the merged defaults and
	// init-template reads include them (segregated-default-config spec, D8).
	registerFeatureAssets(props)

	state := newRootState()

	var rootCmd = &cobra.Command{
		Use:               props.Tool.Name,
		Short:             props.Tool.Summary,
		Long:              props.Tool.Description,
		PersistentPreRunE: newRootPreRunE(props, o.configPaths, state, o.boundFlags),
	}

	setupRootFlags(rootCmd, props, state)

	// Register author-supplied bound flags on the root's persistent flag set so
	// cobra parses them; the pre-run then binds them into the store's flags
	// layer (only changed flags contribute).
	for _, flag := range o.boundFlags {
		if flag != nil && rootCmd.PersistentFlags().Lookup(flag.Name) == nil {
			rootCmd.PersistentFlags().AddFlag(flag)
		}
	}

	wrapped := setup.Wrap("", rootCmd)
	wrapped.UseChain(rootChain(props, o))
	registerFeatureCommands(wrapped, props)

	own := registerToolCommands(wrapped, props, o.subcommands)
	dropTakenAliases(wrapped, props, own)
	registerDiscoveredCommands(wrapped, props)

	// Once the full tree is assembled, warn (once, at debug) if any downstream
	// command defines its own PersistentPreRunE so authors understand it runs
	// AFTER the framework bootstrap rather than instead of it.
	logShadowingPreRunHooks(rootCmd, props.Logger)

	return wrapped
}

// logShadowingPreRunHooks emits a single debug log if any non-root command in
// the tree defines a PersistentPreRunE. EnableTraverseRunHooks guarantees the
// framework bootstrap (the root hook) still runs first, so this is purely an
// ordering note for authors rather than a warning about lost behaviour.
func logShadowingPreRunHooks(root *cobra.Command, l logger.Logger) {
	for _, cmd := range root.Commands() {
		if commandTreeHasPersistentPreRun(cmd) {
			l.Debug("a downstream command defines its own PersistentPreRunE; " +
				"it runs AFTER the framework bootstrap (config load, telemetry, update check), not instead of it")

			return
		}
	}
}

// commandTreeHasPersistentPreRun reports whether cmd or any of its descendants
// defines a PersistentPreRunE hook.
func commandTreeHasPersistentPreRun(cmd *cobra.Command) bool {
	if cmd.PersistentPreRunE != nil || cmd.PersistentPreRun != nil {
		return true
	}

	for _, child := range cmd.Commands() {
		if commandTreeHasPersistentPreRun(child) {
			return true
		}
	}

	return false
}

func skipsBootstrap(props *p.Props, cmd *cobra.Command) bool {
	return isInitFeatureSubtree(cmd) || isAuxiliaryCommand(props, cmd)
}

func newRootPreRunE(props *p.Props, configPaths []string, state *rootState, boundFlags map[string]*pflag.Flag) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		// Execute refuses first. This catches a tool that runs the command itself.
		if err := refuseOldSigningDefaults(currentOldSigningDefaults()); err != nil {
			return err
		}

		// The invocation's streams, from cobra in the one place cobra may touch
		// Props (spec 0198 D1). At execution rather than construction because
		// cobra resolves InOrStdin by walking to the root at call time, so a
		// test's SetIn after construction is honoured; before the fast path so
		// `init <provider>` sees it; only when nothing wired an IO already.
		fillIO(props, cmd)

		// Stamp THIS root's Props onto the command context so the process-global
		// middleware chain resolves the right Props at execution time — a second
		// root in the same process must not report through the first root's
		// logger/collector. Done before the fast path so auxiliary/init commands
		// carry it too.
		cmd.SetContext(setup.ContextWithProps(cmd.Context(), props))

		// Fast path — skip the framework bootstrap entirely (config load,
		// telemetry consent, collector wiring, update check) but still honour
		// --debug so `--debug tool completion bash` stays debuggable:
		//
		//   - the init subtree: init is what CREATES the config, and its
		//     provider subcommands (`init github`, …) must equally run on a
		//     configless machine. Identified by the typed feature annotation
		//     (stamped by setup.Wrap), walking up the tree — never the fragile
		//     Use string, which misfires for any unrelated command literally
		//     named "init" and breaks if Use carries an arg suffix.
		//   - cobra's own generated help/completion/__complete commands: on a
		//     fresh install they must not fail the missing-config gate, and
		//     shell tab-completion must never pay the bootstrap (least of all
		//     the network update check) on every keystroke.
		//   - commands a downstream tool lists in Tool.Bootstrap.
		//     AuxiliaryCommands, so the set is extensible without a framework
		//     release.
		if skipsBootstrap(props, cmd) {
			applyDebugFlag(props, cmd)

			return nil
		}

		// A forge feature enabled without its adapter linked is a build
		// mistake, not a configuration one, so it is reported before any
		// configuration is read (spec 0194 D9). Except for `update` on the
		// static channel, which reads no forge and exists so a broken install
		// can pull its own fix (spec 0203 D10).
		if err := unlinkedForgeGate(props, cmd); err != nil {
			return err
		}

		// Extract and validate flags
		flags, err := extractFlags(cmd)
		if err != nil {
			return errors.Wrap(err, "failed to read command flags")
		}

		// Load configuration, applying the tool's bootstrap policy (skip-config
		// check / auto-initialise). Bootstrap itself always runs — only the
		// missing-config outcome is relaxed. The project-local config layer
		// (projectConfigLayer) is resolved inside resolveBootstrapConfig so it
		// is honoured on both the initial load and any auto-initialise reload.
		cfg, err := resolveBootstrapConfig(props, cmd, configPaths, state.cfgPaths, boundFlags)
		if err != nil {
			return configLoadError(props, err)
		}

		// Set config in props
		props.Config = cfg

		startConfigWatch(props, cfg, cmd, state, flags)

		// One pinned view for the bootstrap reads below.
		view := cfg.View()

		// Validate config for common misconfigurations
		validateConfig(view, props.Logger)

		// Configure logging based on flags and config
		configureLogging(props, flags, view)

		// Prompt for telemetry consent if the feature is enabled but not yet
		// configured. Never under a command whose stdout carries a protocol (an
		// MCP server's JSON-RPC frames): prompt UI must not be rendered there
		// even on an interactive terminal (the update check is exempt through
		// MarkSkipUpdateCheck).
		if !setup.IsProtocolStdout(cmd) {
			promptTelemetryConsent(cmd.Context(), props)
		}

		// Build and wire telemetry collector
		props.Collector = buildTelemetryCollector(cmd.Context(), props)

		// Check for updates
		if !props.GetFeatures().Enabled(p.UpdateCmd) {
			return nil
		}

		updateResult := checkForUpdates(cmd.Context(), cmd, props, state)
		if updateResult.Error != nil {
			return updateResult.Error
		}

		if updateResult.ShouldExit {
			return ErrUpdateComplete
		}

		return nil
	}
}

// configLoadError wraps a bootstrap config-load failure for the user. A
// missing config file is a fresh-install state, not a fault: the error gains a
// hint pointing at the command that creates one. ErrNoConfigFile is only
// returned when the init feature is enabled (otherwise the load tolerates an
// empty config), so the hint is always actionable.
func configLoadError(props *p.Props, err error) error {
	err = errors.Wrap(err, "failed to load configuration")

	if errors.Is(err, ErrNoConfigFile) && props.GetFeatures().Enabled(p.InitCmd) {
		err = errors.WithHintf(err, "Run '%s init' to create a configuration.", props.Tool.Name)
	}

	return err
}

// startConfigWatch wires hot-reload for the loaded store. Watching is explicit
// in config v0.3.x: without this call the code compiles, the tests pass, and
// configuration silently stops reloading (migration spec D6). A filesystem that
// cannot be watched (tests on a MemMapFs, exotic mounts) degrades to a debug
// line rather than an error. Guarded per rootState so a re-entrant pre-run
// (tests executing the same tree twice) does not stack watchers.
//
// The stop func Store.Watch returns is retained on rootState and, when the run
// is framework-driven (Execute), published to the command context's cleanup
// slot so execute can tear the watcher down on shutdown. Context cancellation
// remains the backstop: a raw ExecuteContext embedder has no cleanup slot, so
// the watcher stops when its context is cancelled (config-family spec F10).
//
// A reload observer re-applies logging (flags and the Props log level) so an edited
// log.level/log.format takes effect on a long-running command without a
// restart, with --debug still winning.
func startConfigWatch(props *p.Props, cfg *config.Store, cmd *cobra.Command, state *rootState, flags *FlagValues) {
	if state.watching {
		return
	}

	cfg.OnReloadError(func(err error) {
		props.Logger.Warn("config reload rejected; keeping the last good configuration", "error", err)
	})

	// Re-apply logging on every reload so a long-running command (docs serve,
	// controls-based services) picks up an edited log.level/log.format without a
	// restart — the whole point of hot-reload. configureLogging keeps the
	// --debug flag winning, so a reload can never downgrade an explicit --debug.
	// The observer only mutates the logger (never configuration), so it cannot
	// trip ErrWriteFromObserver.
	cfg.AddObserverFunc(reloadLoggingObserver(props, flags))

	stop, err := cfg.Watch(cmd.Context(), state.watchOpts...)
	if err != nil {
		// With a config source in the stack a failure is a remote refusing,
		// and hot-reload is lost for every layer, so it is not a Debug matter
		// (spec 0204 D11).
		if len(props.Tool.Config.Sources) > 0 {
			props.Logger.Warn("config watching unavailable; changes need a restart", "error", err)
		} else {
			props.Logger.Debug("config watching unavailable", "error", err)
		}

		return
	}

	state.watching = true

	// teardown stops the watcher and clears the guard so a reused command tree
	// re-establishes the watch on its next run rather than silently losing
	// hot-reload after the first teardown. Store.Watch's stop is once-guarded,
	// so a second call (context-cancel backstop plus explicit invoke) is safe.
	teardown := func() {
		stop()

		state.watching = false
	}
	state.watchStop = teardown

	if cleanup := watchCleanupFrom(cmd.Context()); cleanup != nil {
		cleanup.register(teardown)
	}
}

// isInitFeatureSubtree reports whether cmd is the init command or any
// descendant of it, identified by walking up the tree for the InitCmd feature
// annotation stamped by setup.Wrap. The walk is what exempts provider
// subcommands (`init github`, `init bitbucket`), which are wrapped with their
// *provider* feature and would otherwise fail the missing-config gate — the
// one command tree that exists to fix that state.
func isInitFeatureSubtree(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if setup.FeatureOf(c) == p.InitCmd {
			return true
		}
	}

	return false
}

// Cobra's help and completion command names. Unlike the __complete constants
// (cobra.ShellCompRequestCmd et al.) cobra does not export these, but they are
// equally reserved: cobra only generates its help/completion commands when no
// command of that name exists.
const (
	cobraHelpCommandName       = "help"
	cobraCompletionCommandName = "completion"
)

// unlinkedForgeGate is the pre-run's unlinked-forge check, waived for update
// on the static channel.
func unlinkedForgeGate(props *p.Props, cmd *cobra.Command) error {
	if isStaticUpdate(props, cmd) {
		return nil
	}

	return forge.UnlinkedError(forge.Unlinked(props.GetFeatures()))
}

// isStaticUpdate reports whether cmd is the update command of a tool on the
// static release channel (spec 0203 D10): the one command whose gates are
// relaxed because its updater needs nothing those gates protect.
func isStaticUpdate(props *p.Props, cmd *cobra.Command) bool {
	return props.Tool.ReleaseSource.Type == p.ReleaseSourceStatic && setup.FeatureOf(cmd) == p.UpdateCmd
}

// isAuxiliaryCommand reports whether cmd takes the pre-run's auxiliary fast
// path: cobra's own generated help/completion/__complete commands, plus any
// command the tool author listed in Tool.Bootstrap.AuxiliaryCommands.
func isAuxiliaryCommand(props *p.Props, cmd *cobra.Command) bool {
	return isCobraAuxiliaryCommand(cmd) ||
		props.Tool.Bootstrap.MatchesAuxiliaryList(cmd.Name(), cmd.CommandPath())
}

// isCobraAuxiliaryCommand reports whether cmd is one of cobra's own generated
// auxiliary commands: the hidden __complete/__completeNoDesc used by shell
// tab-completion, the help command, or the completion group (including its
// bash/zsh/fish/powershell subcommands, hence the parent walk).
//
// Only cobra's OWN instances are exempted, not any downstream command that
// happens to share a name. The __complete names are cobra-reserved constants;
// for help/completion the discriminator is isCobraGeneratedCommand — cobra's
// generated commands are direct children of the root and carry no annotations,
// whereas every GTB-wrapped command is stamped by setup.Wrap.
func isCobraAuxiliaryCommand(cmd *cobra.Command) bool {
	switch cmd.Name() {
	case cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
		return true
	case cobraHelpCommandName:
		return isCobraGeneratedCommand(cmd)
	}

	for c := cmd; c != nil; c = c.Parent() {
		if c.Name() == cobraCompletionCommandName && isCobraGeneratedCommand(c) {
			return true
		}
	}

	return false
}

// isCobraGeneratedCommand reports whether c looks like a command cobra
// generated itself: a direct child of the root carrying no annotations. GTB
// commands always carry at least the feature annotation stamped by setup.Wrap
// (or a skip-check annotation), so a downstream feature command named "help"
// or "completion" is never mistaken for cobra's.
func isCobraGeneratedCommand(c *cobra.Command) bool {
	return c.Parent() == c.Root() && len(c.Annotations) == 0
}

// applyDebugFlag applies the --debug flag to the logger for fast-path
// commands that skip the config-driven configureLogging. Tolerant of commands
// whose flags are not parsed (cobra's __complete disables flag parsing), where
// the debug flag is simply unavailable.
func applyDebugFlag(props *p.Props, cmd *cobra.Command) {
	flags, err := extractFlags(cmd)
	if err != nil || !flags.Debug {
		return
	}

	logger.SetLevel(props.Logger, slog.LevelDebug)
	props.GetLogLevel().Set(slog.LevelDebug)
}

func setupRootFlags(rootCmd *cobra.Command, props *p.Props, state *rootState) {
	// Precedence is declaration order, lowest first — so the system-wide
	// /etc file is declared before the per-user file, letting the user's
	// config override the machine's. This is the Unix convention (user beats
	// system), and it also makes the user file the highest-precedence writable
	// layer, so set/unset/edit land there rather than in the root-owned /etc
	// path an unprivileged user cannot write. A project-local .<tool>.yaml,
	// when present, is appended after both and wins over each.
	defaultConfigPaths := setup.DefaultConfigPaths(props)

	rootCmd.PersistentFlags().StringArrayVar(&state.cfgPaths, "config", defaultConfigPaths, "config files to use")
	rootCmd.PersistentFlags().Bool("debug", false, "forces debug log output")

	rootCmd.PersistentFlags().Bool("ci", false, "the tool is running in a CI environment: no prompts, no update check, no telemetry consent")
	rootCmd.PersistentFlags().Bool("accessible", false, "run wizards as line prompts rather than a full-screen form (also GTB_ACCESSIBLE=true)")
	rootCmd.PersistentFlags().String("output", "text", "output format (text, json)")
}

// resolveRootFeatures resolves a literal Props' feature set from the
// registry and resolver the root was given, so root.WithRegistry and
// WithResolver reach a Props that skipped props.New. A Props that already
// carries a set (built by New, or handed one through props.WithSet) is left
// alone: the option was the caller's to give New.
func resolveRootFeatures(props *p.Props, o *rootOptions) {
	if props.Features != nil || (o.registry == nil && o.resolver == nil) {
		return
	}

	registry := o.registry
	if registry == nil {
		registry = features.Default()
	}

	resolver := o.resolver
	if resolver == nil {
		resolver = features.DefaultResolver()
	}

	set, err := resolver.Resolve(registry.Snapshot(), p.StatesOf(props.Tool.Features))
	if err != nil {
		props.Logger.Warn("feature set could not be resolved; enabling nothing beyond the defaults", "error", err)

		set, _ = resolver.Resolve(registry.Snapshot(), nil)
	}

	props.Features = set
}

// rootChain is this root's middleware chain (spec 0199 D3): the built-in
// recovery, timing and telemetry middleware closing over this root's Props,
// then the enabled features' contributions. Each root has its own, so two
// roots in one process share nothing and a second root's telemetry reports
// to its own collector.
func rootChain(props *p.Props, o *rootOptions) setup.Chainer {
	if o.chain != nil {
		return o.chain
	}

	return setup.NewMiddlewareChain([]setup.Middleware{
		setup.WithRecovery(props.Logger),
		setup.WithTiming(props.Logger),
		setup.WithTelemetry(props),
	}, props.Features)
}

// registerFeatureAssets applies the asset bundles of enabled features onto
// props.Assets, in deterministic feature order. Non-command feature packages
// (pkg/setup/forge, pkg/setup/ai) announce their bundles via
// setup.RegisterAssets from init(); command-owned bundles register in their
// constructors, which only run for enabled features.
func registerFeatureAssets(props *p.Props) {
	if props.Assets == nil {
		return
	}

	for _, d := range props.GetFeatures().EnabledDescriptors() {
		bundles, _ := features.ContributionsOf[setup.AssetBundle](props.GetFeatures(), d.FeatureID(), setup.SlotAssets)
		for _, bundle := range bundles {
			props.Assets.Register(bundle.Name, bundle.Bundle)
		}
	}
}

func registerFeatureCommands(rootCmd *setup.Command, props *p.Props) {
	// version produces its output from build-time ldflags and embedded assets,
	// so it must run on a fresh install with no config file yet. Relaxing the
	// missing-config gate (rather than erroring) is what lets it.
	rootCmd.Register(skipConfigGate(version.NewCmdVersion(props)))

	// Simple feature-gated commands: register each when its feature is enabled.
	// Constructors with optional variadic options are wrapped in thunks so the
	// table stays a single uniform func() type. skipGate marks the commands
	// that read nothing from config and must work before any config exists.
	simple := []struct {
		feature  p.FeatureID
		build    func() *setup.Command
		skipGate bool
	}{
		// update reads nothing from config that a fresh install lacks when
		// its channel is static (spec 0203 D10), so it must run there too.
		{p.UpdateCmd, func() *setup.Command { return update.NewCmdUpdate(props) }, props.Tool.ReleaseSource.Type == p.ReleaseSourceStatic},
		{p.InitCmd, func() *setup.Command { return initialise.NewCmdInit(props) }, false},
		{p.DoctorCmd, func() *setup.Command { return doctor.NewCmdDoctor(props) }, false},
		{p.ConfigCmd, func() *setup.Command { return cmdconfig.NewCmdConfig(props) }, false},
		{p.TelemetryCmd, func() *setup.Command { return cmdtelemetry.NewCmdTelemetry(props) }, false},
		{p.ChangelogCmd, func() *setup.Command { return cmdchangelog.NewCmdChangelog(props) }, true},
		{p.ManCmd, func() *setup.Command { return cmdman.NewCmdMan(props) }, true},
	}
	for _, c := range simple {
		if props.GetFeatures().Enabled(c.feature) {
			cmd := c.build()
			if c.skipGate {
				skipConfigGate(cmd)
			}

			rootCmd.Register(cmd)
		}
	}

	if props.GetFeatures().Enabled(p.DocsCmd) {
		if docsCmd := docs.NewCmdDocs(props); docsCmd != nil {
			rootCmd.Register(skipConfigGate(docsCmd))
		}
	}

	registerContributedCommands(rootCmd, props)
}

// registerContributedCommands puts every enabled feature's root-command
// contributions on the root (spec 0202 D2). An unstamped command is stamped
// with its contributor; a stamped one keeps its stamp. A name already on the
// root wins: the contribution is skipped at warn rather than shadowing a
// built-in or failing construction over a plugin author's mistake.
func registerContributedCommands(rootCmd *setup.Command, props *p.Props) {
	for _, d := range props.GetFeatures().EnabledDescriptors() {
		providers, _ := features.ContributionsOf[setup.RootCommandProvider](props.GetFeatures(), d.FeatureID(), setup.SlotRootCommand)
		for _, provide := range providers {
			cmd := provide(props)
			if cmd == nil || cmd.Command == nil {
				continue
			}

			if owner := commandNamed(rootCmd, cmd.Name()); owner != "" {
				props.Logger.Warn(fmt.Sprintf("feature %q contributes a %q command, which %s already provides; skipped",
					d.FeatureID(), cmd.Name(), owner))

				continue
			}

			if cmd.Feature == "" {
				cmd = setup.Wrap(d.FeatureID(), cmd.Command)
			}

			rootCmd.Register(cmd)
		}
	}
}

// registerDiscoveredCommands puts the commands features find at run time on
// the root, last, so every name already there wins. Each skip is logged and
// noted on the root for doctor (spec 0223 D26).
func registerDiscoveredCommands(rootCmd *setup.Command, props *p.Props) {
	for _, d := range props.GetFeatures().EnabledDescriptors() {
		providers, _ := features.ContributionsOf[setup.DiscoveredCommandsProvider](props.GetFeatures(), d.FeatureID(), setup.SlotDiscoveredCommands)
		for _, provide := range providers {
			for _, cmd := range provide(props) {
				registerDiscovered(rootCmd, props, d.FeatureID(), cmd)
			}
		}
	}
}

func registerDiscovered(rootCmd *setup.Command, props *p.Props, feature p.FeatureID, cmd *setup.Command) {
	if cmd == nil || cmd.Command == nil {
		return
	}

	if owner := discoveredNameOwner(rootCmd, cmd.Name()); owner != "" {
		note := fmt.Sprintf("feature %q found a %q command, which %s already provides; skipped. Rename or remove the one %q found.",
			feature, cmd.Name(), owner, feature)
		props.Logger.Warn(note)
		setup.NoteSkippedCommand(rootCmd.Command, note)

		return
	}

	if cmd.Feature == "" {
		cmd = setup.Wrap(feature, cmd.Command)
	}

	rootCmd.Register(cmd)
}

// registerToolCommands puts the tool's own commands on the root. A name already
// there wins, as it does for a contribution: with both attached, cobra runs
// whichever its unstable sort puts first (spec 0202, #224). It returns the names
// it attached.
func registerToolCommands(rootCmd *setup.Command, props *p.Props, commands []*setup.Command) map[string]bool {
	own := make(map[string]bool)

	for _, cmd := range commands {
		if cmd == nil || cmd.Command == nil {
			continue
		}

		name := cmd.Name()

		owner := commandNamed(rootCmd, name)
		if owner == "" {
			rootCmd.Register(cmd)

			own[name] = true

			continue
		}

		var reason string

		switch {
		case own[name]:
			reason = "the tool has another of that name; rename one of them"
		case owner == rootOwner:
			reason = "every tool has one; rename yours"
		default:
			reason = owner + " already provides one; rename yours, or disable that feature"
		}

		props.Logger.Warn(fmt.Sprintf("the tool's own %q command is skipped: %s", name, reason))
	}

	return own
}

// dropTakenAliases drops a root command's alias that is another's name, which
// cobra would otherwise run in its place (spec 0202, #224).
func dropTakenAliases(rootCmd *setup.Command, props *p.Props, own map[string]bool) {
	for _, cmd := range rootCmd.Commands() {
		cmd.Aliases = slices.DeleteFunc(slices.Clone(cmd.Aliases), func(alias string) bool {
			owner := commandNamed(rootCmd, alias)
			if owner == "" || alias == cmd.Name() {
				return false
			}

			reason := owner + " provides a command of that name"

			switch {
			case own[alias]:
				reason = "the tool has a command of that name"
			case owner == rootOwner:
				reason = "every tool has a command of that name"
			}

			props.Logger.Warn(fmt.Sprintf("the alias %q of the %q command is dropped: %s", alias, cmd.Name(), reason))

			return true
		})
	}
}

const rootOwner = "the root"

// commandNamed reports who already owns a child of that name on root: the
// feature that wrapped it, or "the root" for one with no feature stamp.
func commandNamed(root *setup.Command, name string) string {
	for _, c := range root.Commands() {
		if c.Name() != name {
			continue
		}

		if f := setup.FeatureOf(c); f != "" {
			return fmt.Sprintf("feature %q", f)
		}

		return rootOwner
	}

	return ""
}

// commandTaking is commandNamed, counting an alias as a taken name too.
func commandTaking(root *setup.Command, name string) string {
	if owner := commandNamed(root, name); owner != "" {
		return owner
	}

	for _, c := range root.Commands() {
		if c.HasAlias(name) {
			return fmt.Sprintf("the %q command's alias", c.Name())
		}
	}

	return ""
}

// discoveredNameOwner is commandTaking, counting the names cobra claims only
// when the tree runs, and only if nothing else holds them.
func discoveredNameOwner(root *setup.Command, name string) string {
	switch name {
	case cobraHelpCommandName, cobraCompletionCommandName, cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
		return "the tool itself"
	}

	return commandTaking(root, name)
}

// skipConfigGate marks a built-in command so the root pre-run relaxes its
// missing-config gate: when no config file exists the framework loads embedded
// defaults instead of erroring, so a command that reads nothing from config
// (version, changelog, man, docs) still runs on a fresh install. props.Config
// stays populated, so any incidental read is safe. A nil command passes
// through unchanged.
func skipConfigGate(cmd *setup.Command) *setup.Command {
	if cmd != nil {
		setup.SkipConfigCheck(cmd.Command)
	}

	return cmd
}

const telemetryFlushTimeout = 2 * time.Second

// consentPromptDeferred reports whether the one-time telemetry consent prompt
// must be skipped without touching stdin, logging the reason when the run is
// unattended. It centralises the guard chain so the prompt body stays simple.
// The order matters: author/config decisions (disabled, force-enabled, env var,
// already-answered) short-circuit before the unattended gate.
func consentPromptDeferred(props *p.Props, view *config.View) bool {
	_, telemetryEnvSet := props.LookupByNameEnv(setup.EnvTelemetryEnabled, setup.ConfigKeyTelemetryEnabled)
	unattended := unattendedReason(props, view)

	switch {
	case !props.GetFeatures().Enabled(p.TelemetryCmd):
		return true
	case props.Tool.Telemetry.ForceEnabled:
		// Tool author has force-enabled telemetry — no prompt, always on.
		return true
	case telemetryEnvSet:
		// TELEMETRY_ENABLED pre-answers the consent question.
		return true
	case view.IsSet(setup.ConfigKeyTelemetryEnabled):
		// Already configured — no prompt needed.
		return true
	case unattended != "":
		// Nobody to ask (CI, cron, piped input, MCP stdio): defer without
		// touching stdin, rather than relying on huh to error out on a
		// non-terminal (the assumption the MR !157 incident disproved). Persist
		// nothing; the opt-in reappears on the next interactive run.
		props.Logger.Debug("telemetry consent deferred: " + unattended)

		return true
	default:
		return false
	}
}

// promptTelemetryConsent shows a one-time opt-in prompt when TelemetryCmd is
// enabled but the user hasn't made a choice yet. Prompting is skipped — without
// ever touching stdin — when telemetry is force-enabled, the TELEMETRY_ENABLED
// env var is set, telemetry.enabled is already present in config, the run is in
// CI (the --ci flag / ci config key or the CI=true environment variable), or
// stdin is not a terminal. A skipped prompt persists nothing: absence of consent
// is not refusal, so the one-time opt-in simply reappears on the next
// interactive run.
func promptTelemetryConsent(ctx context.Context, props *p.Props) {
	view := props.Config.View()

	if consentPromptDeferred(props, view) {
		return
	}

	var optIn bool

	if err := setup.RunForm(ctx, props, setuptelemetry.ConsentForm(props, &optIn)); err != nil {
		props.Logger.Debug("telemetry consent prompt skipped", "error", err)

		return
	}

	// Persist the choice so we don't prompt again. Apply writes only this key
	// and creates a missing file; the default config dir may not exist yet
	// (tools without InitCmd), so ensure it first.
	if _, err := setup.EnsureDefaultConfigDir(props.FS, props.Tool); err != nil {
		props.Logger.Debug("failed to create config directory", "error", err)

		return
	}

	if _, err := props.Config.Apply(ctx, config.Set(setup.ConfigKeyTelemetryEnabled, optIn)); err != nil {
		props.Logger.Debug("failed to persist telemetry consent", "error", err)
	}
}

// buildTelemetryCollector creates the appropriate telemetry collector based on
// feature flags, user config, environment variables, and tool-author settings.
func buildTelemetryCollector(ctx context.Context, props *p.Props) *telemetry.Collector {
	// Version is an interface and may be nil on a hand-constructed Props (the
	// scaffold always sets it, but downstream tools need not). Resolve it once
	// with a nil guard, mirroring shouldSkipUpdateCheck and the doctor command.
	version := props.Version.GetVersion()

	if !props.GetFeatures().Enabled(p.TelemetryCmd) {
		return telemetry.NewCollector(telemetry.Config{}, telemetry.NewNoopBackend(),
			props.Tool.Name, version, nil, logger.ToSlog(props.Logger), "", p.DeliveryAtLeastOnce, false)
	}

	dataDir := setup.TelemetryDir(props.FS, props.Tool)

	view := props.Config.View()
	cfg := telemetry.Config{
		Enabled:   view.GetBool(setup.ConfigKeyTelemetryEnabled),
		LocalOnly: view.GetBool(setup.ConfigKeyTelemetryLocalOnly),
	}

	// Env var override (non-interactive bypass — tool-name-agnostic)
	if val, ok := props.LookupByNameEnv(setup.EnvTelemetryEnabled, setup.ConfigKeyTelemetryEnabled); ok {
		cfg.Enabled, _ = strconv.ParseBool(val)
	}

	// Tool author has force-enabled telemetry — always on, cannot be overridden
	// by config or environment variable. Applied last to ensure it takes precedence.
	if props.Tool.Telemetry.ForceEnabled {
		cfg.Enabled = true
	}

	if val, ok := props.LookupByNameEnv(setup.EnvTelemetryLocal, setup.ConfigKeyTelemetryLocalOnly); ok {
		cfg.LocalOnly, _ = strconv.ParseBool(val)
	}

	if !cfg.Enabled {
		return telemetry.NewCollector(telemetry.Config{}, telemetry.NewNoopBackend(),
			props.Tool.Name, version, nil, logger.ToSlog(props.Logger), dataDir, p.DeliveryAtLeastOnce, false)
	}

	deliveryMode := props.Tool.Telemetry.DeliveryMode
	if deliveryMode == "" {
		deliveryMode = p.DeliveryAtLeastOnce
	}

	backend, backendInfo := selectTelemetryBackend(ctx, props, cfg, dataDir)

	collector := telemetry.NewCollector(cfg, backend, props.Tool.Name, version,
		props.Tool.Telemetry.Metadata, logger.ToSlog(props.Logger), dataDir, deliveryMode, props.Tool.Telemetry.ExtendedCollection)
	collector.SetBackendInfo(backendInfo)

	return collector
}

func selectTelemetryBackend(ctx context.Context, props *p.Props, cfg telemetry.Config, dataDir string) (telemetry.Backend, string) {
	switch {
	case props.Tool.Telemetry.Backend != nil:
		raw := props.Tool.Telemetry.Backend(props)

		b, ok := raw.(telemetry.Backend)
		if !ok {
			props.Logger.Warn("TelemetryConfig.Backend did not return a telemetry.Backend; falling back to noop")

			return telemetry.NewNoopBackend(), "noop (invalid custom backend)"
		}

		return b, "custom"
	case cfg.LocalOnly:
		return localTelemetryBackend(dataDir)
	case props.Tool.Telemetry.OTelEndpoint != "":
		opts := []telemetry.OTelOption{
			telemetry.WithOTelLogger(logger.ToSlog(props.Logger)),
			telemetry.WithOTelService(props.Tool.Name, props.Version.GetVersion()),
		}

		if props.Tool.Telemetry.OTelInsecure {
			opts = append(opts, telemetry.WithOTelInsecure())
		}

		if len(props.Tool.Telemetry.OTelHeaders) > 0 {
			opts = append(opts, telemetry.WithOTelHeaders(props.Tool.Telemetry.OTelHeaders))
		}

		b, err := telemetry.NewOTelBackend(ctx, props.Tool.Telemetry.OTelEndpoint, opts...)
		if err != nil {
			props.Logger.Warn("failed to initialise OTel backend, falling back to noop", "error", err)

			return telemetry.NewNoopBackend(), "noop (OTel init failed)"
		}

		return b, "otlp (" + props.Tool.Telemetry.OTelEndpoint + ")"
	case props.Tool.Telemetry.Endpoint != "":
		return telemetry.NewHTTPBackend(props.Tool.Telemetry.Endpoint, logger.ToSlog(props.Logger)), "http (" + props.Tool.Telemetry.Endpoint + ")"
	default:
		return telemetry.NewNoopBackend(), "noop (no endpoint configured)"
	}
}

func localTelemetryBackend(dataDir string) (telemetry.Backend, string) {
	if dataDir == "" {
		return telemetry.NewNoopBackend(), "noop (no folder for the local log)"
	}

	log := filepath.Join(dataDir, "telemetry.log")

	return telemetry.NewFileBackend(log), "file (" + log + ")"
}

// validateConfig warns about common misconfigurations.
//
// The keys checked are the credential-resolution literals, read from what
// bundles have DECLARED rather than from a list kept somewhere — so the warning
// tracks the credential schema automatically, including a downstream tool's own
// credentials, instead of a hardcoded list that goes stale. The "github.token"
// key it once checked could never fire against today's schema (the forge
// migration moved to "github.auth.value"), which is what a hand-maintained list
// costs.
func validateConfig(cfg config.Reader, l logger.Logger) {
	for _, d := range credentialposture.Registered() {
		key := d.LiteralKey
		if key == "" {
			continue
		}

		// IsSet is true for a key that merely PARENTS a set key, and GetString
		// of a mapping is "" — so a key holding a subtree looked exactly like a
		// key set to the empty string. bitbucket.app_password is the case that
		// bites: its bundle ships bitbucket.app_password.env, so every tool
		// with the Bitbucket feature warned about a credential it had
		// configured correctly, on every command it ran.
		//
		// A mapping is never an empty scalar, so it is never this warning's
		// business.
		if cfg.SectionExists(key) {
			continue
		}

		if cfg.IsSet(key) && cfg.GetString(key) == "" {
			l.Warn(key + " is set but empty — operations using this key will fail")
		}
	}
}

// fillIO gives Props the command's streams when nothing wired an IO already.
func fillIO(props *p.Props, cmd *cobra.Command) {
	if props.IO != nil {
		return
	}

	props.IO = p.StdIO{
		Stdin:          cmd.InOrStdin(),
		Stdout:         cmd.OutOrStdout(),
		Stderr:         cmd.ErrOrStderr(),
		AccessibleMode: accessibleRequested(cmd),
	}
}

// accessibleRequested reads the --accessible flag or GTB_ACCESSIBLE, the two
// ways a person asks for line prompts without faking TERM (spec 0198 D1).
func accessibleRequested(cmd *cobra.Command) bool {
	if v, err := cmd.Flags().GetBool("accessible"); err == nil && v {
		return true
	}

	return os.Getenv(setup.AccessibleEnvVariable) == "true"
}
