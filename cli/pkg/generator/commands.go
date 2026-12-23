package generator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/afero"

	gochat "gitlab.com/phpboyscout/go/chat"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/verifier"
	"gitlab.com/phpboyscout/go-tool-base/pkg/chat"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// requestTimeout returns the configured per-request AI timeout override
// (the ai.request_timeout config key), or zero to use chat's bounded default.
func (g *Generator) requestTimeout() time.Duration {
	if g.props.Config == nil {
		return 0
	}

	return g.props.Config.View().GetDuration(chat.ConfigKeyAIRequestTimeout)
}

var commandGenerationSystemPrompt = `PHASE 1 (Generation/Conversion):
If provided with a script, convert it into a COMPLETE, valid, safe, and secure Go file.
If provided with a description, implement the described functionality from scratch in a COMPLETE, valid, safe, and secure Go file.
The code will act as the body of a cobra command.

PHASE 2 (Fixing):
If provided with LINTER ERRORS, fix the code accordingly. If provided with TEST ERRORS, fix the code accordingly.

CONTEXT:
- You are writing a file for package '%s'.
- You must export a function with signature: func %s(ctx context.Context, props *props.Props, opts *%s, args []string) error
- 'props' provides the application context:
  - props.Logger (logger.Logger): Structured logger.
  - props.FS (afero.Fs): File system interface.
  - props.Config: Application configuration.
- 'opts' contains flags defined for the command.
- 'args' contains positional arguments.

FLAGS IN OPTS:
The '%s' struct ONLY has fields corresponding to these flags:
%s

REQUIREMENTS:
- Generate the ENTIRE file content, including 'package' declaration and 'import' block.
- You MUST import "context" and "gitlab.com/phpboyscout/go-tool-base/pkg/props".
- You can optionally import other packages if needed (e.g., standard library), but consolidated imports are preferred.
- Use 'gitlab.com/phpboyscout/go/errors' for ALL error handling (imported as 'errors').
- Define any helper functions as unexported top-level functions in the same file.
- DO NOT define the options struct '%s'. It is already defined in another file.
- DO NOT access fields in 'opts' that are not listed above. If the script uses variables that are not flags, define them as local variables.
- DO NOT use 'fmt' for logging. Use 'props.Logger' instead.
- DO NOT use the exec command to run external commands, the converted code should be self contained, using only go code.
- DO NOT include any auto-generated code markers, "// Code generated" comments, or machine-generated file headers. Write only idiomatic, hand-authored Go code.
- Use explicit error handling.
- Use structured logging: props.Logger.Info("msg", "key", "val").
- You must also generate a unit test file for the converted code.
- The test file MUST use the black-box testing pattern (package name ends in '_test', e.g., '%s_test').
- You MUST import the package under test (import path: '%s').
- You MUST import "gitlab.com/phpboyscout/go-tool-base/pkg/props" if you reference 'props.Props' in the test.
- You MUST reference functions and structs from the package under test (e.g., '%s.%s').
- If mocking is required for props.Config, use the shared mocks in 'gitlab.com/phpboyscout/go/config/mocks'.
- For the Logger ('props.Logger'), DO NOT use a mock. Instead, use an actual implementation:
- Import "gitlab.com/phpboyscout/go-tool-base/pkg/logger".
- Initialize it with: l := logger.NewNoop().
- For the FS ('props.FS'), DO NOT use a mock. Instead, use an actual implementation:
- Import "github.com/spf13/afero".
- Initialize it with: fs := afero.NewMemMapFs().
- If the supplied code provided is not convertible or appears broken, provide recommendations for how to convert it.
`

func (g *Generator) Generate(ctx context.Context) error {
	if g.config.DryRun {
		result, err := g.GenerateDryRun(ctx)
		if err != nil {
			return err
		}

		result.Print(g.props.GetIO().Out())

		return nil
	}

	return g.generate(ctx)
}

func (g *Generator) generate(ctx context.Context) error {
	if err := g.verifyProject(); err != nil {
		return err
	}

	cmdDir, err := g.prepareAndVerify()
	if err != nil {
		if errors.Is(err, ErrCommandProtected) {
			return nil
		}

		return err
	}

	g.props.Logger.Info("generating command", "command", g.config.Name, "path", cmdDir)

	g.keepRecordedSettings()

	flags := g.resolveGenerationFlags()

	if err := g.checkSettings(flags); err != nil {
		return err
	}

	data := g.prepareGenerationData(flags)

	if err := g.checkExistingMain(cmdDir); err != nil {
		return err
	}

	aiClient := g.processAIGeneration(ctx, &data, flags)

	if err := g.performGeneration(ctx, cmdDir, &data); err != nil {
		return err
	}

	if aiClient != nil {
		if err := g.verifyAndFixProject(ctx, cmdDir, &data, aiClient); err != nil {
			return err
		}
	}

	if err := g.finalizeProject(ctx, data, cmdDir); err != nil {
		return err
	}

	return g.reshapeParentIfTransitioned(ctx)
}

// reshapeParentIfTransitioned re-renders the parent command canonically when it
// has just gained its FIRST child (a leaf -> parent transition). The incremental
// registration path leaves the parent's leaf-shaped cmd.go (boilerplate
// RunE/opts) in place, which a later `regenerate project` would strip; applying
// the canonical render here via RegenerateCommand makes the two paths converge.
// RegenerateCommand preserves a custom Run<Name>
// and only boilerplate is dropped. No-op for root, dry-run, or non-transition
// adds. It is invoked from generate() (not the shared pipeline) so the parent's
// own regeneration does not re-trigger it.
func (g *Generator) reshapeParentIfTransitioned(ctx context.Context) error {
	if g.config.DryRun {
		return nil
	}

	parentParts := g.getParentPathParts()
	if len(parentParts) == 0 {
		return nil // root is never a runnable leaf
	}

	m, err := g.loadManifest()
	if err != nil {
		return nil //nolint:nilerr // no manifest yet — nothing to reshape
	}

	grandparent := parentParts[:len(parentParts)-1]
	parentName := parentParts[len(parentParts)-1]

	parent := findCommandAt(m.Commands, grandparent, parentName)
	if parent == nil || len(parent.Commands) != 1 {
		return nil // not the first-child (leaf -> parent) transition
	}

	g.props.Logger.Debug(fmt.Sprintf("Parent %q gained its first child; reshaping to canonical parent form", parentName))

	g.moveCommandDocForShape(m, parentParts, true)

	return g.reshapeParent(ctx, *parent, grandparent)
}

// reshapeParent re-renders a parent whose shape a child's arrival or removal
// changed. --force on that run is about the child, so the parent's own edits
// still get the conflict check (#258).
func (g *Generator) reshapeParent(ctx context.Context, parent ManifestCommand, grandparent []string) error {
	force := g.config.Force
	g.config.Force = false

	defer func() { g.config.Force = force }()

	return g.RegenerateCommand(ctx, parent, grandparent)
}

// GenerateDryRun previews what Generate would do without writing to disk.
func (g *Generator) GenerateDryRun(ctx context.Context) (*DryRunResult, error) {
	if err := g.verifyProject(); err != nil {
		return nil, err
	}

	cmdDir, err := g.prepareAndVerify()
	if err != nil {
		if errors.Is(err, ErrCommandProtected) {
			return &DryRunResult{}, nil
		}

		return nil, err
	}

	g.props.Logger.Info("dry run: previewing command", "command", g.config.Name, "path", cmdDir)

	g.keepRecordedSettings()

	flags := g.resolveGenerationFlags()

	if err := g.checkSettings(flags); err != nil {
		return nil, err
	}

	return g.withDryRunOverlay(ctx, g.config.Path, func() error {
		data := g.prepareGenerationData(flags)

		// Skip AI generation in dry-run — only preview boilerplate
		return g.performGeneration(ctx, cmdDir, &data)
	}, &dryRunPostProcess{
		commands: [][]string{
			{"go", "mod", "tidy"},
			{"golangci-lint", "run", "--fix"},
		},
	})
}

// checkSettings checks what the command will be rendered from, recorded settings
// included.
func (g *Generator) checkSettings(flags []CommandFlag) error {
	if err := ValidateArgs(g.config.Args); err != nil {
		return err
	}

	return g.checkFlagsHook(flags)
}

func (g *Generator) prepareAndVerify() (string, error) {
	if g.config.Name == "root" {
		return "", errors.New("cannot create a command named 'root'")
	}

	cmdDir, err := g.getCommandPath()
	if err != nil {
		return "", err
	}

	if err := g.checkVendorParent(); err != nil {
		return "", err
	}

	if err := g.checkSiblingPackage(); err != nil {
		return "", err
	}

	if err := g.checkRootNames(); err != nil {
		return "", err
	}

	if err := g.checkProtection(); err != nil {
		if errors.Is(err, ErrCommandProtected) {
			g.props.Logger.Warn("Command is protected. Skipping generation.")

			return "", ErrCommandProtected
		}

		return "", err
	}

	return cmdDir, nil
}

func (g *Generator) finalizeProject(ctx context.Context, data templates.CommandData, cmdDir string) error {
	if err := g.postGenerate(ctx, data, cmdDir); err != nil {
		return err
	}

	g.props.Logger.Info("successfully generated command", "command", g.config.Name, "path", cmdDir)

	return nil
}

var ErrCommandProtected = errors.NewSentinel("gtb.generator.command_protected", "command is protected")

func (g *Generator) checkProtection() error {
	// We need to check if the command already exists in the manifest
	// and if it is protected.

	// findManifestCommand returns error if not found.
	cmd, err := g.findManifestCommand()

	isProtected := err == nil && cmd != nil && cmd.Protected != nil && *cmd.Protected

	// Case 3: Protected=nil (Default)
	if g.config.Protected == nil {
		if isProtected {
			return ErrCommandProtected
		}

		return nil
	}

	// Case 1: Protected=true
	if *g.config.Protected {
		if isProtected {
			return errors.Newf("command %s is already protected", g.config.Name)
		}
		// Proceed. Will be marked protected in postGenerate via updateManifest.
		return nil
	}

	// Case 2: Protected=false
	// Check if we need to explicitly unprotect before generation?
	// postGenerate will update manifest with Protected=false (from config).
	// So we just proceed.
	return nil
}

func (g *Generator) resolveGenerationFlags() []CommandFlag {
	flags := g.parseFlags()
	if len(flags) == 0 {
		g.props.Logger.Debug("No flags from CLI, checking manifest for existing flags...")

		manifestFlags, err := g.loadFlagsFromManifest()
		if err == nil && len(manifestFlags) > 0 {
			g.props.Logger.Debug("loaded flags from manifest", "flags", len(manifestFlags))

			return manifestFlags
		}
	} else {
		g.props.Logger.Debug("resolved flags from CLI input", "flags", len(flags))
	}

	return flags
}

func (g *Generator) checkExistingMain(cmdDir string) error {
	mainFile := filepath.Join(cmdDir, "main.go")

	exists, err := afero.Exists(g.props.FS, mainFile)
	if err != nil {
		return err
	}

	if exists && !g.config.Force {
		g.props.Logger.Warn(fmt.Sprintf("%s already exists and will not be overwritten. Use --force to overwrite.", mainFile))
	}

	return nil
}

func (g *Generator) processAIGeneration(ctx context.Context, data *templates.CommandData, flags []CommandFlag) gochat.ChatClient {
	if g.config.ScriptPath == "" && g.config.Prompt == "" {
		return nil
	}

	aiClient, err := g.handleAIGeneration(ctx, data, flags)
	if err != nil {
		g.props.Logger.Warn(fmt.Sprintf("AI generation failed: %v. Using best effort placeholder.", err))
		data.Logic = "// AI generation failed: " + err.Error() + "\nreturn nil"
	}

	return aiClient
}

func (g *Generator) prepareGenerationData(flags []CommandFlag) templates.CommandData {
	g.props.Logger.Debug("preparing generation data", "command", g.config.Name, "flags", len(flags))

	hasSubcommands := false

	persistentFlags, normalFlags := g.categorizeFlags(flags)
	ancestralPersistentFlags := g.resolveAncestralFlags()

	if cmd, err := g.findManifestCommand(); err == nil {
		hasSubcommands = len(cmd.Commands) > 0
	}

	data := templates.CommandData{
		Name:                     g.config.Name,
		PascalName:               PascalCase(g.config.Name),
		Short:                    g.config.Short,
		Long:                     g.config.Long,
		Aliases:                  g.config.Aliases,
		Args:                     g.config.Args,
		Hidden:                   g.config.Hidden,
		Package:                  commandPackageName(g.config.Name),
		WithAssets:               g.config.WithAssets,
		PersistentPreRun:         g.config.PersistentPreRun,
		PreRun:                   g.config.PreRun,
		FlagsHook:                g.config.FlagsHook,
		Flags:                    normalFlags,
		PersistentFlags:          persistentFlags,
		AncestralPersistentFlags: ancestralPersistentFlags,
		HasSubcommands:           hasSubcommands,
		WithInitializer:          g.config.WithInitializer,
		WithConfigValidation:     g.config.WithConfigValidation,
		MCPExposure:              setup.MCPExposureFromBool(g.config.MCPEnabled),
		MCPHints:                 g.config.MCPHints,
	}

	if m := g.readManifestQuiet(); m != nil {
		data.ModulePath = manifestModulePath(*m)
	}

	if cmd, err := g.findManifestCommand(); err == nil {
		data.MutuallyExclusive = cmd.MutuallyExclusive
		data.RequiredTogether = cmd.RequiredTogether
	}

	return data
}

func (g *Generator) categorizeFlags(flags []CommandFlag) ([]templates.CommandFlag, []templates.CommandFlag) {
	var persistentFlags, normalFlags []templates.CommandFlag

	parsedFlags := g.convertFlagsToTemplate(flags)
	for _, f := range parsedFlags {
		if f.Persistent {
			persistentFlags = append(persistentFlags, f)
		} else {
			normalFlags = append(normalFlags, f)
		}
	}

	return persistentFlags, normalFlags
}

func (g *Generator) resolveAncestralFlags() []templates.CommandFlag {
	var ancestralPersistentFlags []templates.CommandFlag

	pathParts := g.getParentPathParts()
	if len(pathParts) > 0 {
		if m, err := g.loadManifest(); err == nil {
			ancestorFlags := g.collectAncestoralPersistentFlags(m.Commands, pathParts)
			ancestralPersistentFlags = g.convertManifestFlagsToTemplate(ancestorFlags)
		}
	}

	return ancestralPersistentFlags
}

func (g *Generator) collectAncestoralPersistentFlags(commands []ManifestCommand, pathParts []string) []ManifestFlag {
	var flags []ManifestFlag

	seen := make(map[string]bool)
	current := commands

	for _, part := range pathParts {
		found := false

		for i := range current {
			if current[i].Name == part {
				for _, f := range current[i].Flags {
					if f.Persistent && !seen[f.Name] {
						flags = append(flags, f)
						seen[f.Name] = true
					}
				}

				current = current[i].Commands
				found = true

				break
			}
		}

		if !found {
			break
		}
	}

	return flags
}

func (g *Generator) convertManifestFlagsToTemplate(mFlags []ManifestFlag) []templates.CommandFlag {
	tFlags := make([]templates.CommandFlag, 0, len(mFlags))
	for _, f := range mFlags {
		tFlags = append(tFlags, templates.CommandFlag{
			Name:        f.Name,
			Type:        f.Type,
			Description: string(f.Description),
			Persistent:  f.Persistent,
			Shorthand:   f.Shorthand,
			Default:     f.Default,
			Required:    f.Required,
			Hidden:      f.Hidden,
		})
	}

	return tFlags
}

func (g *Generator) performGeneration(ctx context.Context, cmdDir string, data *templates.CommandData) error {
	g.props.Logger.Debug("creating command directory", "path", cmdDir)

	if err := g.props.FS.MkdirAll(cmdDir, os.ModePerm); err != nil {
		return errors.Newf("failed to create directory %s: %w", cmdDir, err)
	}

	g.props.Logger.Debug("command generation settings",
		"command", data.Name,
		"with_assets", data.WithAssets,
		"with_initializer", data.WithInitializer,
		"has_subcommands", data.HasSubcommands)

	g.props.Logger.Info("Generating command boilerplate...")

	return g.GenerateCommandFile(ctx, cmdDir, data)
}

func (g *Generator) postGenerate(ctx context.Context, data templates.CommandData, cmdDir string) error {
	return g.postGenerateWith(ctx, data, cmdDir, PipelineOptions{SkipDocumentation: g.config.DryRun})
}

func (g *Generator) postGenerateWith(ctx context.Context, data templates.CommandData, cmdDir string, opts PipelineOptions) error {
	g.props.Logger.Debug("running post-generation pipeline", "command", data.Name, "skip_documentation", opts.SkipDocumentation)

	_, err := newCommandPipeline(g, opts).Run(ctx, data, cmdDir)

	return err
}

// handleDocumentationGeneration writes the command's doc page when it is
// missing or --update-docs asks for a rewrite. withAI allows the chat
// provider; without it a missing page gets boilerplate and nothing is asked.
func (g *Generator) handleDocumentationGeneration(ctx context.Context, data templates.CommandData, cmdDir string, withAI bool) {
	// Check if documentation already exists. Pass the command's source location
	// (pkg/cmd/<parent>/<leaf>) so the doc path reflects the real parent — a
	// bare name resolves ambiguously when two parents share a leaf name
	// (keryx v0.19.0 Bug 3).
	relPath, err := filepath.Rel(g.config.Path, cmdDir)
	if err != nil {
		relPath = ""
	}

	g.alignCommandDocWithShape(data.Name, relPath)

	_, docPath := g.prepareDocsContext(data.Name, relPath, false)
	exists, _ := afero.Exists(g.props.FS, docPath)

	switch {
	case !withAI && !g.config.UpdateDocs && !exists:
		g.props.Logger.Debug("generating boilerplate documentation", "command", data.Name)

		if err := g.generateDocs(); err != nil {
			g.props.Logger.Warn("failed to generate documentation", "command", data.Name, "error", err)
		}
	case g.config.UpdateDocs || !exists:
		g.writeDocsWithProvider(ctx, data.Name, cmdDir)
	default:
		g.props.Logger.Info(fmt.Sprintf("Documentation for %q already exists, skipping. Use --update-docs to regenerate.", data.Name))
	}
}

// writeDocsWithProvider writes the page through GenerateDocs, which asks a
// configured provider and otherwise writes boilerplate with no API call. An
// AI call that fails mid-flight falls back to boilerplate quietly rather
// than failing the generation.
func (g *Generator) writeDocsWithProvider(ctx context.Context, name, cmdDir string) {
	if g.aiChoice().wanted {
		g.props.Logger.Info("generating documentation with AI", "command", name, "asked_by", string(g.aiChoice().rung))
	} else {
		g.props.Logger.Debug("generating boilerplate documentation", "command", name)
	}

	if err := g.GenerateDocs(ctx, cmdDir, false); err != nil {
		g.props.Logger.Info("documentation fell back to boilerplate", "command", name, "error", err)

		if err := g.generateDocs(); err != nil {
			g.props.Logger.Warn("failed to generate documentation", "command", name, "error", err)
		}
	}
}

func (g *Generator) parseFlags() []CommandFlag {
	parsedFlags := make([]CommandFlag, 0, len(g.config.Flags))

	const maxFlagParts = 8

	for _, flag := range g.config.Flags {
		parts := strings.SplitN(flag, ":", maxFlagParts)
		f := CommandFlag{
			Name:       parts[0],
			Type:       "string", // Default
			Persistent: false,
		}

		if len(parts) > 1 {
			f.Type = parts[1]
		}

		const (
			shortFormat        = 2
			longFormat         = 3
			shorthandIndex     = 4
			requiredIndex      = 5
			defaultIndex       = 6
			defaultIsCodeIndex = 7
		)

		if len(parts) > shortFormat {
			f.Description = parts[2]
		}

		if len(parts) > longFormat {
			f.Persistent = parts[3] == "true"
		}

		if len(parts) > shorthandIndex {
			f.Shorthand = parts[shorthandIndex]
		}

		if len(parts) > requiredIndex {
			f.Required = parts[requiredIndex] == "true"
		}

		if len(parts) > defaultIndex {
			f.Default = parts[defaultIndex]
		}

		if len(parts) > defaultIsCodeIndex {
			f.DefaultIsCode = parts[defaultIsCodeIndex] == "true"
		}

		parsedFlags = append(parsedFlags, f)
	}

	return parsedFlags
}

func (g *Generator) convertFlagsToTemplate(flags []CommandFlag) []templates.CommandFlag {
	tFlags := make([]templates.CommandFlag, 0, len(flags))

	for _, f := range flags {
		tFlags = append(tFlags, templates.CommandFlag{
			Name:          f.Name,
			Type:          f.Type,
			Description:   f.Description,
			Persistent:    f.Persistent,
			Shorthand:     f.Shorthand,
			Default:       f.Default,
			DefaultIsCode: f.DefaultIsCode,
			Required:      f.Required,
			Hidden:        f.Hidden,
		})
	}

	return tFlags
}

func (g *Generator) verifyAndFixProject(ctx context.Context, cmdDir string, data *templates.CommandData, aiClient gochat.ChatClient) error {
	v := verifier.NewAgentVerifier(g.props, !g.config.NonInteractive)

	genFunc := func(ctx context.Context, cmdDir string, data *templates.CommandData) error {
		return g.GenerateCommandFile(ctx, cmdDir, data)
	}

	return v.VerifyAndFix(ctx, g.config.Path, cmdDir, data, aiClient, genFunc)
}

func (g *Generator) resolveInput() (string, error) {
	if g.config.ScriptPath != "" {
		script, err := os.ReadFile(g.config.ScriptPath)
		if err != nil {
			return "", errors.Newf("failed to read script: %w", err)
		}

		return string(script), nil
	}

	if g.config.Prompt != "" {
		// Check if it's a file path
		if _, err := os.Stat(g.config.Prompt); err == nil {
			content, err := os.ReadFile(g.config.Prompt)
			if err == nil {
				return string(content), nil
			}
		}

		// Otherwise treat as raw string
		return g.config.Prompt, nil
	}

	return "", nil
}

func (g *Generator) startAIGeneration(ctx context.Context, importPath, packageName, funcName, optionsStructName string, flags []CommandFlag) (gochat.ChatClient, verifier.AIResponse, error) {
	input, err := g.resolveInput()
	if err != nil {
		return nil, verifier.AIResponse{}, err
	}

	flagDescriptions := "None"

	if len(flags) > 0 {
		var descs []string
		for _, f := range flags {
			descs = append(descs, fmt.Sprintf("- %s (%s): %s", PascalCase(f.Name), f.Type, f.Description))
		}

		flagDescriptions = strings.Join(descs, "\n")
	}

	provider := g.resolveProvider()
	if g.props.Config.View().GetBool(chat.ConfigKeyAIClaudeLocal) {
		provider = gochat.ProviderClaudeLocal
	}

	token := g.resolveToken(provider)
	model := g.resolveModel(provider)

	systemPrompt := fmt.Sprintf(commandGenerationSystemPrompt, packageName, funcName, optionsStructName, optionsStructName, flagDescriptions, optionsStructName, packageName, importPath, packageName, funcName)

	chatCfg := gochat.Config{
		Provider:       provider,
		Model:          model,
		Token:          token,
		SystemPrompt:   systemPrompt,
		ResponseSchema: gochat.GenerateSchema[verifier.AIResponse](),
		SchemaName:     "go_conversion",
		// MaxSteps bounds the autonomous repair agent's ReAct loop (this same
		// client drives it via VerifyAndFix). Zero falls back to the provider
		// default (gochat.DefaultMaxSteps).
		MaxSteps: g.config.MaxSteps,
		// RequestTimeout lets a slow flagship model (e.g. opus) finish a
		// single-shot generation; the ai.request_timeout config key overrides
		// the bounded default. Zero falls back to gochat.DefaultChatRequestTimeout.
		RequestTimeout: g.requestTimeout(),
	}

	client, err := chat.NewWithFallback(ctx, g.props, chatCfg)
	if err != nil {
		return nil, verifier.AIResponse{}, err
	}

	var resp verifier.AIResponse
	if err := client.Ask(ctx, input, &resp); err != nil {
		return client, verifier.AIResponse{}, err
	}

	g.props.Logger.Info("AI Response received", "go_code_len", len(resp.GoCode), "test_code_len", len(resp.TestCode))

	if len(resp.GoCode) == 0 {
		g.props.Logger.Warn("AI returned empty GoCode!")
	}

	return client, resp, nil
}

func (g *Generator) handleAIGeneration(ctx context.Context, data *templates.CommandData, flags []CommandFlag) (gochat.ChatClient, error) {
	importPath, err := g.getImportPath()
	if err != nil {
		return nil, errors.Newf("failed to get import path: %w", err)
	}

	aiClient, resp, err := g.startAIGeneration(ctx, importPath, data.Package, "Run"+data.PascalName, data.PascalName+"Options", flags)
	if err != nil {
		return aiClient, err
	}

	data.FullFileContent = resp.GoCode
	data.TestCode = resp.TestCode
	data.Recommendations = resp.Recommendations

	if len(resp.Recommendations) > 0 {
		g.props.Logger.Info("AI Recommendations:")

		for _, rec := range resp.Recommendations {
			g.props.Logger.Info(fmt.Sprintf("- %s", rec))
		}
	}

	return aiClient, nil
}
