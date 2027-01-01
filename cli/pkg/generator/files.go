package generator

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
)

// writeVerb returns the present-participle verb for a generation write
// ("Writing"), or the conditional "Would write" during a dry run so the
// preview's logs don't imply files were actually changed.
func (g *Generator) writeVerb() string {
	return g.runVerb("Writing", "Would write")
}

// runVerb is real, or what a dry run says in its place.
func (g *Generator) runVerb(real, preview string) string {
	if g.config.DryRun {
		return preview
	}

	return real
}

func (g *Generator) generateAssetFiles(cmdDir string) error {
	// The init template: written to the user's config file by setup.Initialise.
	// Seeded as commentary for the same reason as the defaults document below:
	// a bare section is a null value, which a TOML config file cannot hold
	// and which reads as already configured to the command's initialiser.
	if err := g.seedAssetFile(
		filepath.Join(cmdDir, "assets", "init", "config.yaml"),
		fmt.Sprintf(
			"# Written into the user's config file by `init`. Keys here are a\n"+
				"# starting point the user edits; put values that must always apply\n"+
				"# in ../config.yaml instead.\n"+
				"# %[1]s:\n"+
				"#   example_key: value\n",
			g.config.Name,
		),
	); err != nil {
		return err
	}

	// The defaults document: merged into the tool's embedded-defaults layer,
	// where keys always apply. Seeded as commentary so scaffolding does not
	// inject a null section into every tool's resolved configuration.
	return g.seedAssetFile(
		filepath.Join(cmdDir, "assets", "config.yaml"),
		fmt.Sprintf(
			"# Baseline defaults for %[1]s, merged into the tool's embedded-defaults\n"+
				"# layer. Keys here always apply; user config, env vars and flags override\n"+
				"# them.\n"+
				"# %[1]s:\n"+
				"#   example_key: value\n",
			g.config.Name,
		),
	)
}

// seedAssetFile writes content to path unless the file already exists.
func (g *Generator) seedAssetFile(path, content string) error {
	decision, err := g.files().render(path, starterFile, []byte(content))
	if err != nil {
		return errors.Newf("failed to seed config file: %w", err)
	}

	if decision.Outcome == conflictKeep {
		g.props.Logger.Warn("config file already exists, skipping creation", "path", path)
	}

	return nil
}

func (g *Generator) GenerateCommandFile(ctx context.Context, cmdDir string, data *templates.CommandData) error {
	data.Hashes = make(map[string]string)

	// Decided BEFORE cmd.go is rendered, because cmd.go is what changes shape as a
	// result: a pure group wires setup.GroupRunE and refers to nothing in main.go.
	//
	// That reference is what used to make this fragile. cmd.go called Run<Name>,
	// so a sealed-and-absent main.go — which can be neither created nor stubbed —
	// left a package that did not compile (issue #22), and the workaround was to
	// suppress the RunE, which silently changed the built tool's exit code
	// according to the ignore file. With nothing referenced, neither happens.
	data.PureGroup = g.pureGroup(cmdDir, *data)

	// Recorded before the render replaces the evidence: the cmd.go on disk is the
	// only thing that says what this command did a moment ago.
	g.noteGroupBehaviourChange(cmdDir, *data)

	hash, kept, err := g.generateRegistrationFile(cmdDir, *data)
	if err != nil {
		return err
	}

	data.Hashes["cmd.go"] = hash
	data.RegistrationKept = kept

	// Before main.go, which leaves out whatever a kept init.go declares.
	if err := g.handleInitializerFile(cmdDir, data); err != nil {
		return err
	}

	if err := g.handleExecutionFile(ctx, cmdDir, data); err != nil {
		return err
	}

	if err := g.handleConfigValidationFile(ctx, cmdDir, data); err != nil {
		return err
	}

	if data.TestCode != "" {
		g.props.Logger.Info(fmt.Sprintf("%s test file: %s", g.writeVerb(), filepath.Join(cmdDir, "main_test.go")))

		hash, err := g.generateTestFile(ctx, cmdDir, *data)
		if err != nil {
			return err
		}

		data.Hashes["main_test.go"] = hash
	}

	return nil
}

// generateRegistrationFile renders cmd.go, and returns the hash to record and
// whether the file was kept rather than written.
func (g *Generator) generateRegistrationFile(cmdDir string, data templates.CommandData) (string, bool, error) {
	cmdPath := filepath.Join(cmdDir, "cmd.go")

	g.props.Logger.Debug("rendering registration template", "path", cmdPath)

	groupEdits := renderDeclaredGroups(&data)
	regFile := templates.CommandRegistration(data)

	var buf bytes.Buffer
	if err := regFile.Render(&buf); err != nil {
		return "", false, errors.Newf("failed to render registration file: %w", err)
	}

	content := buf.Bytes()
	newHash := calculateHash(content)

	decision, err := g.files().render(cmdPath, ownedByHash, content)
	if err != nil {
		return "", false, errors.Newf("failed to write registration file: %w", err)
	}

	if !decision.Write() {
		// Kept or ignored: leave the file alone and carry on. The recorded
		// hash is the resolver's, not this render's — see D3/D4 of spec 0187.
		g.props.Logger.Info(fmt.Sprintf("Keeping registration file: %s", cmdPath))

		return decision.RecordHash, true, nil
	}

	g.warnGroupsRendered(groupEdits)

	// Logged after the decision, so the line says what happened (#32).
	g.props.Logger.Info(fmt.Sprintf("%s registration file: %s", g.writeVerb(), cmdPath))
	g.props.Logger.Debug("wrote registration file", "path", cmdPath, "bytes", len(content), "hash", newHash)

	return newHash, false, nil
}

func (g *Generator) handleExecutionFile(ctx context.Context, cmdDir string, data *templates.CommandData) error {
	mainFile := filepath.Join(cmdDir, "main.go")

	if g.files().sealed(mainFile, "writing the execution file") {
		return nil
	}

	wanted := g.withoutDeclared(cmdDir, g.withCalled(cmdDir, *data))

	if g.hasMainFile(cmdDir) {
		return g.updateExecutionFile(ctx, mainFile, wanted)
	}

	if g.ignoreRules().IsIgnored(g.relProjectPath(mainFile)) {
		return g.createCalledExecutionFile(ctx, cmdDir, wanted)
	}

	// A pure group has no run function, so main.go exists only to hold whatever
	// hooks the command asked for. With none, there is nothing to put in it and
	// creating it would leave a file defining nothing.
	if !mainFileHasContent(wanted) {
		g.props.Logger.Debug("no execution file needed: the command defines no functions of its own",
			"path", mainFile)

		return nil
	}

	return g.updateExecutionFile(ctx, mainFile, wanted)
}

// updateExecutionFile renders main.go where the gate allows it, and otherwise
// adds only the functions cmd.go calls and the file lacks.
func (g *Generator) updateExecutionFile(ctx context.Context, mainFile string, data templates.CommandData) error {
	content := templates.CommandExecution(data)

	decision, err := g.files().render(mainFile, commandMain, []byte(content))
	if err != nil {
		return errors.Newf("failed to write execution file: %w", err)
	}

	if !decision.Write() {
		return g.ensureHookStubs(ctx, mainFile, g.onlyCalled(filepath.Dir(mainFile), data))
	}

	return g.finishExecutionFile(ctx, mainFile, data)
}

// createCalledExecutionFile writes a missing main.go that a plain rule covers,
// holding only the functions the folder's other files call and none declares.
func (g *Generator) createCalledExecutionFile(ctx context.Context, cmdDir string, data templates.CommandData) error {
	mainFile := filepath.Join(cmdDir, "main.go")

	called := g.onlyCalled(cmdDir, data)
	if !mainFileHasContent(called) {
		g.props.Logger.Debug("covered by .gtb/ignore, and nothing calls into it", "path", mainFile)
		g.conflicts.recordIgnored(g.relProjectPath(mainFile))

		return nil
	}

	if err := g.files().renderCalledMain(mainFile, []byte(templates.CommandExecution(called))); err != nil {
		return errors.Newf("failed to write execution file: %w", err)
	}

	return g.finishExecutionFile(ctx, mainFile, called)
}

func (g *Generator) finishExecutionFile(ctx context.Context, mainFile string, data templates.CommandData) error {
	g.props.Logger.Info(fmt.Sprintf("%s execution file: %s", g.writeVerb(), mainFile))
	g.files().format(ctx, mainFile)

	if data.FullFileContent == "" {
		return nil
	}

	// AI-written content holds Run<Name> and none of the hooks cmd.go calls.
	// No Run stub: one it misnamed has to fail to compile for the repair
	// agent to see it.
	return g.ensureStubs(ctx, mainFile, data, false)
}

func (g *Generator) handleInitializerFile(cmdDir string, data *templates.CommandData) error {
	initFile := filepath.Join(cmdDir, "init.go")

	if data.WithInitializer {
		g.props.Logger.Info(fmt.Sprintf("%s initializer file: %s", g.writeVerb(), initFile))

		hash, err := g.generateInitializerFile(cmdDir, *data)
		if err != nil {
			return err
		}

		data.Hashes["init.go"] = hash

		return nil
	}

	return g.dropInitializerFile(initFile, data)
}

// dropInitializerFile cleans up the init.go of a command whose initialiser is
// off. A file that neither has a recorded hash nor registers an initialiser is
// the author's own, and is not looked at further (#319).
func (g *Generator) dropInitializerFile(initFile string, data *templates.CommandData) error {
	storedHash := g.storedCommandHash("init.go")
	registers := g.registersInitialiser(initFile, data.PascalName)

	if storedHash == "" && !registers {
		return nil
	}

	removed, err := g.files().cleanUp(initFile, storedHash)
	if err != nil {
		return errors.Newf("failed to remove initializer file: %w", err)
	}

	if removed {
		g.props.Logger.Info("removed initializer file", "path", initFile)

		return nil
	}

	if kept, _ := afero.Exists(g.props.FS, initFile); kept && storedHash != "" {
		data.Hashes["init.go"] = storedHash
	}

	if registers {
		g.props.Logger.Warn("the initialiser is off, but init.go is kept and still registers it, so it still runs",
			"command", data.Name, "path", g.relProjectPath(initFile))
	}

	return nil
}

func (g *Generator) handleConfigValidationFile(ctx context.Context, cmdDir string, data *templates.CommandData) error {
	configFile := filepath.Join(cmdDir, "config.go")

	if !data.WithConfigValidation {
		if exists, _ := afero.Exists(g.props.FS, configFile); exists {
			g.props.Logger.Warn(fmt.Sprintf("Config validation file %s exists but with_config_validation is disabled — consider removing it or re-enabling the flag", configFile))
		}

		return nil
	}

	decision, err := g.files().render(configFile, commandConfig, []byte(templates.CommandConfigValidation(*data)))
	if err != nil {
		return errors.Newf("failed to write config validation file: %w", err)
	}

	if !decision.Write() {
		g.props.Logger.Debug("leaving the config validation file alone", "path", configFile)

		return nil
	}

	g.props.Logger.Info(fmt.Sprintf("%s config validation file: %s", g.writeVerb(), configFile))
	g.files().format(ctx, configFile)

	return nil
}

func (g *Generator) generateInitializerFile(cmdDir string, data templates.CommandData) (string, error) {
	cmdPath := filepath.Join(cmdDir, "init.go")

	g.props.Logger.Debug("rendering initializer template", "path", cmdPath)

	initFile := templates.CommandInitializer(data)

	var buf bytes.Buffer
	if err := initFile.Render(&buf); err != nil {
		return "", errors.Newf("failed to render initializer file: %w", err)
	}

	content := buf.Bytes()

	decision, err := g.files().render(cmdPath, ownedByHash, content)
	if err != nil {
		return "", errors.Newf("failed to write initializer file: %w", err)
	}

	if !decision.Write() {
		return decision.RecordHash, nil
	}

	hash := calculateHash(content)

	g.props.Logger.Debug("wrote initializer file", "path", cmdPath, "bytes", len(content), "hash", hash)

	return hash, nil
}

func (g *Generator) generateTestFile(ctx context.Context, cmdDir string, data templates.CommandData) (string, error) {
	if data.TestCode == "" {
		g.props.Logger.Debug("No test code provided, skipping test file generation")

		return "", nil
	}

	testPath := filepath.Join(cmdDir, "main_test.go")

	g.props.Logger.Debug("generating test file", "path", testPath)

	decision, err := g.files().render(testPath, ownedByHash, []byte(data.TestCode))
	if err != nil {
		return "", errors.Newf("failed to write test file: %w", err)
	}

	if !decision.Write() {
		return decision.RecordHash, nil
	}

	g.props.Logger.Debug("wrote test file", "path", testPath, "bytes", len(data.TestCode))

	g.files().format(ctx, testPath)

	return calculateHash([]byte(data.TestCode)), nil
}
