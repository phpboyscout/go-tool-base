package generate

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/forge"
)

// -- boolToStr ----------------------------------------------------------------

func TestBoolToStr(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "true", boolToStr(true))
	assert.Equal(t, "false", boolToStr(false))
}

// -- FlagFormInput.toFlagString -----------------------------------------------

func TestFlagFormInput_ToFlagString(t *testing.T) {
	t.Parallel()
	fi := FlagFormInput{
		Name:          "verbose",
		Type:          "bool",
		Description:   "Enable verbose output",
		Persistent:    false,
		Shorthand:     "v",
		Required:      true,
		Default:       "false",
		DefaultIsCode: false,
	}
	got := fi.toFlagString()
	assert.Equal(t, "verbose:bool:Enable verbose output:false:v:true:false:false", got)
}

func TestFlagFormInput_ToFlagString_Persistent(t *testing.T) {
	t.Parallel()
	fi := FlagFormInput{
		Name:          "config",
		Type:          "string",
		Description:   "Config file",
		Persistent:    true,
		DefaultIsCode: true,
	}
	got := fi.toFlagString()
	assert.Equal(t, "config:string:Config file:true::false::true", got)
}

// -- processAliasesInput ------------------------------------------------------

func TestProcessAliasesInput_Empty(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{}
	o.processAliasesInput()
	assert.Nil(t, o.Aliases)
}

func TestProcessAliasesInput_Single(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{AliasesInput: "ls"}
	o.processAliasesInput()
	assert.Equal(t, []string{"ls"}, o.Aliases)
}

func TestProcessAliasesInput_Multiple(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{AliasesInput: "ls,  list , l"}
	o.processAliasesInput()
	assert.Equal(t, []string{"ls", "list", "l"}, o.Aliases)
}

func TestProcessAliasesInput_BlankEntries(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{AliasesInput: "a,,b"}
	o.processAliasesInput()
	assert.Equal(t, []string{"a", "b"}, o.Aliases)
}

// -- syncFlagsToOptions -------------------------------------------------------

func TestSyncFlagsToOptions(t *testing.T) {
	t.Parallel()

	o := &CommandOptions{
		WithAssets:           true,
		PersistentPreRun:     true,
		PreRun:               true,
		FlagsHook:            true,
		WithInitializer:      true,
		WithConfigValidation: true,
	}
	err := o.syncFlagsToOptions()
	require.NoError(t, err)
	assert.Contains(t, o.Options, "assets")
	assert.Contains(t, o.Options, "persistent-pre-run")
	assert.Contains(t, o.Options, "pre-run")
	assert.Contains(t, o.Options, "flags-hook")
	assert.Contains(t, o.Options, "initializer")
	assert.Contains(t, o.Options, "config-validation")
}

func TestSyncFlagsToOptions_None(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{}
	err := o.syncFlagsToOptions()
	require.NoError(t, err)
	assert.Empty(t, o.Options)
}

// -- syncOptionsToFlags -------------------------------------------------------

func TestSyncOptionsToFlags_RoundTrip(t *testing.T) {
	t.Parallel()

	o := &CommandOptions{
		Options: []string{"assets", "persistent-pre-run", "pre-run", "flags-hook", "initializer", "config-validation"},
	}
	o.syncOptionsToFlags()
	assert.True(t, o.WithAssets)
	assert.True(t, o.PersistentPreRun)
	assert.True(t, o.PreRun)
	assert.True(t, o.FlagsHook)
	assert.True(t, o.WithInitializer)
	assert.True(t, o.WithConfigValidation)
}

func TestSyncOptionsToFlags_Unknown(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{Options: []string{"unknown-option"}}
	o.syncOptionsToFlags() // must not panic
	assert.False(t, o.WithAssets)
}

// -- flagsSummary -------------------------------------------------------------

func TestFlagsSummary_Empty(t *testing.T) {
	t.Parallel()
	s := flagsSummary(nil)
	assert.Contains(t, s, "0")
}

func TestFlagsSummary_WithDesc(t *testing.T) {
	t.Parallel()
	flags := []string{"name:string:Your name", "count:int:"}
	s := flagsSummary(flags)
	assert.Contains(t, s, "name (string) — Your name")
	assert.Contains(t, s, "count (int)")
	assert.NotContains(t, s, "count (int) —")
}

func TestFlagsSummary_MinimalEntry(t *testing.T) {
	t.Parallel()
	// A flag with only a name (no colons) — should default type to "string"
	s := flagsSummary([]string{"myflag"})
	assert.Contains(t, s, "myflag (string)")
}

// -- validateNonInteractive ---------------------------------------------------

func TestValidateNonInteractive_ReservedName(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{Name: "options"}
	err := o.validateNonInteractive()
	require.Error(t, err)
	require.ErrorIs(t, err, generator.ErrInvalidInput)
	assert.Contains(t, errors.FlattenHints(err), "reserved")
}

func TestValidateNonInteractive_TraversalName(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{Name: "../../evil"}
	err := o.validateNonInteractive()
	require.Error(t, err)
	require.ErrorIs(t, err, generator.ErrInvalidInput)
}

func TestValidateNonInteractive_Args(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, (&CommandOptions{Name: "post", Args: "ExactArg(1)"}).validateNonInteractive(), generator.ErrInvalidInput)
	require.NoError(t, (&CommandOptions{Name: "post", Args: "ExactArgs(1)"}).validateNonInteractive())
}

func TestValidateNonInteractive_TraversalParent(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{Name: "deploy", Parent: "../escape"}
	err := o.validateNonInteractive()
	require.Error(t, err)
	require.ErrorIs(t, err, generator.ErrInvalidInput)
}

func TestValidateNonInteractive_Valid(t *testing.T) {
	t.Parallel()
	o := &CommandOptions{Name: "deploy", Parent: "root"}
	err := o.validateNonInteractive()
	assert.NoError(t, err)
}

// -- findCommand --------------------------------------------------------------

func TestFindCommand_Found(t *testing.T) {
	t.Parallel()
	cmds := []generator.ManifestCommand{
		{Name: "foo"},
		{Name: "bar"},
	}
	found, path, err := findCommand(cmds, []string{"bar"}, nil)
	require.NoError(t, err)
	assert.Equal(t, "bar", found.Name)
	assert.Empty(t, path)
}

func TestFindCommand_Nested(t *testing.T) {
	t.Parallel()
	cmds := []generator.ManifestCommand{
		{Name: "parent", Commands: []generator.ManifestCommand{
			{Name: "child"},
		}},
	}
	found, path, err := findCommand(cmds, []string{"parent", "child"}, nil)
	require.NoError(t, err)
	assert.Equal(t, "child", found.Name)
	assert.Equal(t, []string{"parent"}, path)
}

func TestFindCommand_NotFound(t *testing.T) {
	t.Parallel()
	cmds := []generator.ManifestCommand{{Name: "foo"}}
	_, _, err := findCommand(cmds, []string{"missing"}, nil)
	require.Error(t, err)
	require.ErrorIs(t, err, ErrCommandNotFound)

	// The error must hint at the slash-delimited path form, suggesting the
	// unmatched segment under a parent — the discoverability fix for nested
	// subcommands.
	hints := errors.FlattenHints(err)
	assert.Contains(t, hints, "-c parent/missing")
	assert.Contains(t, hints, "slash-delimited path")
}

func TestFindCommand_EmptyPath(t *testing.T) {
	t.Parallel()
	_, _, err := findCommand(nil, []string{}, nil)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrEmptyCommandPath)
}

// -- updateCommandMetadataRecursive -------------------------------------------

func TestUpdateCommandMetadataRecursive_TopLevel(t *testing.T) {
	t.Parallel()
	cmds := []generator.ManifestCommand{{Name: "foo", Description: "old"}}
	updated := generator.ManifestCommand{Name: "foo", Description: "new"}
	ok := updateCommandMetadataRecursive(&cmds, []string{"foo"}, updated)
	assert.True(t, ok)
	assert.Equal(t, generator.MultilineString("new"), cmds[0].Description)
}

func TestUpdateCommandMetadataRecursive_Nested(t *testing.T) {
	t.Parallel()
	cmds := []generator.ManifestCommand{
		{Name: "parent", Commands: []generator.ManifestCommand{
			{Name: "child", Description: "old"},
		}},
	}
	updated := generator.ManifestCommand{Name: "child", Description: "new"}
	ok := updateCommandMetadataRecursive(&cmds, []string{"parent", "child"}, updated)
	assert.True(t, ok)
	assert.Equal(t, generator.MultilineString("new"), cmds[0].Commands[0].Description)
}

func TestUpdateCommandMetadataRecursive_NotFound(t *testing.T) {
	t.Parallel()
	cmds := []generator.ManifestCommand{{Name: "foo"}}
	ok := updateCommandMetadataRecursive(&cmds, []string{"missing"}, generator.ManifestCommand{})
	assert.False(t, ok)
}

func TestUpdateCommandMetadataRecursive_EmptyPath(t *testing.T) {
	t.Parallel()
	cmds := []generator.ManifestCommand{}
	ok := updateCommandMetadataRecursive(&cmds, []string{}, generator.ManifestCommand{})
	assert.False(t, ok)
}

// -- hostForBackend -----------------------------------------------------------

func TestHostForBackend_GitHub(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "github.com", hostForBackend(""))
	assert.Equal(t, "github.com", hostForBackend("github"))
}

func TestHostForBackend_GitLab(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "gitlab.com", hostForBackend("gitlab"))
}

// -- featureOptions -----------------------------------------------------------

// TestFeatureOptions_MatchesTheFlag is the guard that keeps the two entry points
// honest: the wizard checklist must offer exactly what the --features flag
// accepts, each with a display label. The hand-written option list this replaced
// had silently fallen behind by four forges and man pages, so a user could not
// select interactively what the flag accepted.
//
// The default-selected state is not asserted: huh.Option keeps it unexported,
// and featureOptions derives it directly from DefaultSelectedFeatures, so a test
// could only restate the implementation.
func TestFeatureOptions_MatchesTheFlag(t *testing.T) {
	t.Parallel()

	opts := featureOptions(generator.DefaultSelectedFeatures)
	require.Len(t, opts, len(generator.SelectableFeatures))

	offered := make(map[string]string, len(opts))
	for _, o := range opts {
		offered[o.Value] = o.Key
	}

	for _, name := range generator.SelectableFeatures {
		label, ok := offered[name]
		require.Truef(t, ok, "selectable feature %q is missing from the wizard", name)
		assert.NotEmptyf(t, label, "feature %q needs a display label", name)
	}
}

// TestFeatureOptions_ForgesAreLabelledFromTheRegistry proves the forge labels
// are not hand-maintained here: they resolve through forge.DisplayFor, so a new
// forge is offered with its real name and no entry in featureLabels.
func TestFeatureOptions_ForgesAreLabelledFromTheRegistry(t *testing.T) {
	t.Parallel()

	for _, d := range forge.Displays() {
		name := string(d.ID)
		assert.NotContainsf(t, featureLabels, name, "forge %q should not need a hand-written label", name)
		assert.Equalf(t, d.Label, featureLabel(name), "forge %q label should come from the registry", name)
	}
}

// -- resolveFeatures ----------------------------------------------------------

func TestResolveFeatures_AllSelected(t *testing.T) {
	t.Parallel()
	selected := []string{"init", "update", "mcp", "docs", "doctor", "changelog", "keychain"}
	features := resolveFeatures(selected)
	assert.Len(t, features, 7)

	for _, f := range features {
		assert.True(t, f.Enabled, "all selected should be enabled: %s", f.Name)
	}
}

func TestResolveFeatures_NoneSelected(t *testing.T) {
	t.Parallel()
	features := resolveFeatures(nil)
	assert.Len(t, features, 7)

	for _, f := range features {
		assert.False(t, f.Enabled, "all unselected should be disabled: %s", f.Name)
	}
}

func TestResolveFeatures_Partial(t *testing.T) {
	t.Parallel()
	features := resolveFeatures([]string{"init", "docs", "changelog"})
	enabled := map[string]bool{}

	for _, f := range features {
		enabled[f.Name] = f.Enabled
	}

	assert.True(t, enabled["init"])
	assert.True(t, enabled["docs"])
	assert.True(t, enabled["changelog"])
	assert.False(t, enabled["update"])
	assert.False(t, enabled["mcp"])
	assert.False(t, enabled["doctor"])
}

// -- SkeletonOptions.ValidateOrPrompt (non-interactive path) ------------------

// -- AddFlagOptions.ValidateOrPrompt ------------------------------------------

func TestAddFlagOptions_ValidateOrPrompt_BothSet(t *testing.T) {
	t.Parallel()
	o := &AddFlagOptions{CommandName: "deploy", FlagName: "env"}
	err := o.ValidateOrPrompt(context.Background(), nobodyTyping())
	assert.NoError(t, err)
}

// TestAddFlagOptions_ValidateOrPrompt_NonInteractiveValidation proves the
// non-interactive path (both --command and --name supplied) applies the
// same --type / --name / command-path validation the interactive wizard
// relies on, so a bad value can't corrupt the manifest.
func TestAddFlagOptions_ValidateOrPrompt_NonInteractiveValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		opts    AddFlagOptions
		wantErr bool
	}{
		{
			name:    "valid",
			opts:    AddFlagOptions{CommandName: "deploy", FlagName: "env", FlagType: "string"},
			wantErr: false,
		},
		{
			name:    "valid nested command path",
			opts:    AddFlagOptions{CommandName: "kube/login", FlagName: "context", FlagType: "stringSlice"},
			wantErr: false,
		},
		{
			name:    "bad flag type",
			opts:    AddFlagOptions{CommandName: "deploy", FlagName: "env", FlagType: "notatype"},
			wantErr: true,
		},
		{
			name:    "bad flag name uppercase",
			opts:    AddFlagOptions{CommandName: "deploy", FlagName: "Env", FlagType: "string"},
			wantErr: true,
		},
		{
			name:    "bad flag name traversal",
			opts:    AddFlagOptions{CommandName: "deploy", FlagName: "../escape", FlagType: "string"},
			wantErr: true,
		},
		{
			name:    "bad command path segment",
			opts:    AddFlagOptions{CommandName: "deploy/../etc", FlagName: "env", FlagType: "string"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			o := tc.opts
			err := o.ValidateOrPrompt(context.Background(), nobodyTyping())

			if tc.wantErr {
				require.Error(t, err)
				assert.ErrorIs(t, err, generator.ErrInvalidInput)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// -- AddFlagOptions.loadManifest ----------------------------------------------

func TestAddFlagOptions_LoadManifest_NotFound(t *testing.T) {
	t.Parallel()
	fs := afero.NewMemMapFs()
	p := &props.Props{FS: fs, Logger: logger.NewNoop()}
	o := &AddFlagOptions{Path: "/project"}
	_, err := o.loadManifest(p)
	require.Error(t, err)
	assert.ErrorIs(t, err, generator.ErrNotGoToolBaseProject)
}

func TestAddFlagOptions_LoadManifest_Valid(t *testing.T) {
	t.Parallel()
	fs := afero.NewMemMapFs()
	require.NoError(t, fs.MkdirAll("/project/.gtb", 0o755))
	yaml := "properties:\n  name: myapp\nversion:\n  gtb: v1.0.0\n"
	require.NoError(t, afero.WriteFile(fs, "/project/.gtb/manifest.yaml", []byte(yaml), 0o644))

	p := &props.Props{FS: fs, Logger: logger.NewNoop()}
	o := &AddFlagOptions{Path: "/project"}
	m, err := o.loadManifest(p)
	require.NoError(t, err)
	assert.Equal(t, "myapp", m.Properties.Name)
}

// -- AddFlagOptions.updateCommandFlag -----------------------------------------

func TestUpdateCommandFlag_NewFlag(t *testing.T) {
	t.Parallel()
	o := &AddFlagOptions{FlagName: "timeout", FlagType: "int", Description: "Timeout seconds"}
	cmd := &generator.ManifestCommand{Name: "deploy"}
	o.updateCommandFlag(cmd)
	require.Len(t, cmd.Flags, 1)
	assert.Equal(t, "timeout", cmd.Flags[0].Name)
	assert.Equal(t, "int", cmd.Flags[0].Type)
}

func TestUpdateCommandFlag_UpdateExisting(t *testing.T) {
	t.Parallel()
	o := &AddFlagOptions{FlagName: "timeout", FlagType: "duration", Description: "Updated"}
	cmd := &generator.ManifestCommand{
		Flags: []generator.ManifestFlag{{Name: "timeout", Type: "int", Description: "old"}},
	}
	o.updateCommandFlag(cmd)
	require.Len(t, cmd.Flags, 1)
	assert.Equal(t, "duration", cmd.Flags[0].Type)
	assert.Equal(t, generator.MultilineString("Updated"), cmd.Flags[0].Description)
}

// -- AddFlagOptions.saveManifest ----------------------------------------------

func TestSaveManifest_CommandNotFound(t *testing.T) {
	t.Parallel()
	fs := afero.NewMemMapFs()
	require.NoError(t, fs.MkdirAll("/project/.gtb", 0o755))
	require.NoError(t, afero.WriteFile(fs, "/project/.gtb/manifest.yaml", []byte("properties:\n  name: x\n"), 0o644))

	p := &props.Props{FS: fs, Logger: logger.NewNoop()}
	o := &AddFlagOptions{Path: "/project", CommandName: "missing"}
	m := &generator.Manifest{}
	err := o.saveManifest(generator.New(p, &generator.Config{Path: o.Path}), m, []string{"missing"}, generator.ManifestCommand{})
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrUpdateManifestFailed)
}

func TestSaveManifest_Success(t *testing.T) {
	t.Parallel()
	fs := afero.NewMemMapFs()
	require.NoError(t, fs.MkdirAll("/project/.gtb", 0o755))
	require.NoError(t, afero.WriteFile(fs, "/project/.gtb/manifest.yaml", []byte("properties:\n  name: x\n"), 0o644))

	p := &props.Props{FS: fs, Logger: logger.NewNoop()}
	o := &AddFlagOptions{Path: "/project", CommandName: "deploy"}
	m := &generator.Manifest{
		Commands: []generator.ManifestCommand{{Name: "deploy"}},
	}
	updated := generator.ManifestCommand{Name: "deploy", Description: "Deploy command"}
	err := o.saveManifest(generator.New(p, &generator.Config{Path: o.Path}), m, []string{"deploy"}, updated)
	require.NoError(t, err)
	data, err := afero.ReadFile(fs, "/project/.gtb/manifest.yaml")
	require.NoError(t, err)
	assert.Contains(t, string(data), "Deploy command")
}

// -- SkeletonOptions.ValidateOrPrompt -----------------------------------------

func TestSkeletonValidateOrPrompt_Valid(t *testing.T) {
	t.Parallel()
	o := &SkeletonOptions{Name: "mytool", Repo: "org/mytool"}
	err := o.ValidateOrPrompt(context.Background(), nobodyTyping())
	assert.NoError(t, err)
}

// TestSkeletonValidateOrPrompt_MissingRepo: with a repo to ask for and nobody
// at the terminal, the wizard is refused rather than opened.
func TestSkeletonValidateOrPrompt_MissingRepo(t *testing.T) {
	t.Parallel()

	o := &SkeletonOptions{Name: "mytool", Repo: ""}
	require.ErrorIs(t, o.ValidateOrPrompt(context.Background(), nobodyTyping()), ErrNonInteractive)
}

// nobodyTyping is a Props whose stdin is not a terminal.
func nobodyTyping() *props.Props {
	return &props.Props{IO: props.StdIO{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard}}
}

func TestSkeletonValidateOrPrompt_InvalidOverwrite(t *testing.T) {
	t.Parallel()
	o := &SkeletonOptions{
		Name:      "mytool",
		Repo:      "org/mytool",
		Overwrite: "bad-value",
	}
	err := o.Run(nil, nil) //nolint:staticcheck // nil ctx acceptable — error returned before use
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidOverwriteValue)
}

// TestEveryFeatureHasAGloss pins the wizard's second column: a feature added
// to the catalogue without an explanation would render as a bare name beside
// fourteen explained ones.
func TestEveryFeatureHasAGloss(t *testing.T) {
	t.Parallel()

	for _, name := range generator.SelectableFeatures {
		assert.NotEmptyf(t, featureGloss(name), "feature %q has no gloss for the wizard", name)
	}

	for _, name := range generator.DefaultChatProviders() {
		assert.NotEmptyf(t, providerGlosses[name], "provider %q has no gloss for the wizard", name)
	}
}

func TestOptionLabel(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Doctor      health checks", optionLabel("Doctor", "health checks", 10))
	assert.Equal(t, "Doctor", optionLabel("Doctor", "", 10))
}
