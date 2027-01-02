package generator

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestValidateArgNames(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		names []string
		args  string
		ok    bool
	}{
		"none":                       {nil, "", true},
		"one per slot":               {[]string{"src", "dst"}, "ExactArgs(2)", true},
		"fewer than the slots":       {[]string{"src"}, "RangeArgs(1, 3)", true},
		"one for the tail":           {[]string{"src", "file"}, "MinimumNArgs(1)", true},
		"every kind of character":    {[]string{"a-b_2"}, "ExactArgs(1)", true},
		"starts like a reserved one": {[]string{"argument"}, "ExactArgs(1)", true},
		"too many":                   {[]string{"src", "dst"}, "ExactArgs(1)", false},
		"too many for the tail":      {[]string{"a", "b"}, "ArbitraryArgs", false},
		"no arguments":               {[]string{"key"}, "NoArgs", false},
		"no validator":               {[]string{"key"}, "", false},
		"only valid args":            {[]string{"key"}, "OnlyValidArgs", false},
		"twice":                      {[]string{"key", "key"}, "ExactArgs(2)", false},
		"empty":                      {[]string{""}, "ExactArgs(1)", false},
		"upper case":                 {[]string{"Key"}, "ExactArgs(1)", false},
		"starts with a digit":        {[]string{"1st"}, "ExactArgs(1)", false},
		"a space":                    {[]string{"my key"}, "ExactArgs(1)", false},
		"a line break":               {[]string{"key\n"}, "ExactArgs(1)", false},
		"a quote":                    {[]string{`key"`}, "ExactArgs(1)", false},
		"reserved arg":               {[]string{"arg"}, "ExactArgs(1)", false},
		"reserved arg2":              {[]string{"arg2"}, "ExactArgs(1)", false},
		"reserved args":              {[]string{"args"}, "ArbitraryArgs", false},
		"reserved more":              {[]string{"more"}, "ArbitraryArgs", false},
		"reserved flags":             {[]string{"flags"}, "ExactArgs(1)", false},
		"reserved command":           {[]string{"command"}, "ExactArgs(1)", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := ValidateArgNames(tc.names, tc.args)
			if tc.ok {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, ErrInvalidInput)
		})
	}

	err := ValidateArgNames([]string{"src", "dst"}, "ExactArgs(1)")
	assert.Contains(t, errors.FlattenHints(err), "src, dst")
	assert.Contains(t, errors.FlattenHints(err), "ExactArgs(1)")
}

func TestReadArgNames(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		args  string
		names []string
	}{
		{"ExactArgs(2)", []string{"src", "dst"}},
		{"ExactArgs(2)", []string{"src"}},
		{"MaximumNArgs(1)", []string{"key"}},
		{"RangeArgs(1, 3)", []string{"src", "dst"}},
		{"ArbitraryArgs", []string{"file"}},
		{"MinimumNArgs(1)", []string{"file"}},
		{"MinimumNArgs(1)", []string{"src", "file"}},
		{"ExactArgs(2)", nil},
	} {
		use := "x " + strings.Join(templates.UsageWords(tc.args, tc.names), " ")
		got, read := readArgNames(use, tc.args)
		assert.True(t, read, use)
		assert.Equal(t, tc.names, got, use)
	}

	for _, tc := range []struct{ use, args string }{
		{"x", "ExactArgs(1)"},
		{"x", ""},
		{"x", "NoArgs"},
		{"get <name> [flags]", "ExactArgs(1)"},
		{"get <name>|<id>", "ExactArgs(1)"},
		{"get [command]", "MaximumNArgs(1)"},
		{"get <args>", "ExactArgs(1)"},
		{"get [name]", "ExactArgs(1)"},
		{"get <name>", "MaximumNArgs(1)"},
		{"get [file]", "ArbitraryArgs"},
		{"get name", "ExactArgs(1)"},
		{"get <<name>>", "ExactArgs(1)"},
		{"get <name...>", "ExactArgs(1)"},
		{"x <src> <arg2> <key>", "ExactArgs(3)"},
		{"x <src>", "ExactArgs(2)"},
		{"x <src> <dst> <more-still>", "ExactArgs(2)"},
	} {
		names, read := readArgNames(tc.use, tc.args)
		assert.False(t, read, tc.use)
		assert.Empty(t, names, tc.use)
	}
}

// D4's merge, through regenerate manifest.
func TestRegenerateManifest_ArgNames(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		recorded string
		use      string
		args     string
		want     []string
		warned   bool
	}{
		"labels replace the recorded ones":   {"old", "approve <new>", "ExactArgs(1)", []string{"new"}, false},
		"labels with nothing recorded":       {"", "approve <new>", "ExactArgs(1)", []string{"new"}, false},
		"an unlabelled usage removes them":   {"old", "approve <arg>", "ExactArgs(1)", nil, false},
		"a bare name keeps them":             {"old", "approve", "ExactArgs(1)", []string{"old"}, false},
		"a hand-written usage keeps them":    {"old", "approve <x>|<y>", "ExactArgs(1)", []string{"old"}, false},
		"a hand-written usage, none to keep": {"", "approve <x>|<y>", "ExactArgs(1)", nil, false},
		"no room for them any more":          {"old", "approve", "NoArgs", nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			source := strings.Replace(registeringSource("approve"), `Use: "approve"`, `Use: "`+tc.use+`", Args: cobra.`+tc.args, 1)
			manifest := "properties:\n  name: test-tool\ncommands:\n  - name: approve\n    description: approve\n    args: ExactArgs(1)\n"

			if tc.recorded != "" {
				manifest += "    arg_names: [" + tc.recorded + "]\n"
			}

			fs, g := roundTripProject(t, "approve", source, manifest)
			log := logger.NewBuffer()
			g.props.Logger = log

			require.NoError(t, g.RegenerateManifest(t.Context()))

			m, err := DecodeManifestFile(fs, ManifestPathFor("/work"))
			require.NoError(t, err)
			require.Len(t, m.Commands, 1)
			assert.Equal(t, tc.want, m.Commands[0].ArgNames)
			assert.Equal(t, tc.warned, log.Contains("argument names"))
		})
	}
}

func argNamesProject(t *testing.T) (*props.Props, func(Config) error, func() string, func() []string) {
	t.Helper()

	p := setupTestProject(t, "/work")

	generate := func(c Config) error {
		c.Path, c.Name, c.Parent, c.Force = "/work", "activate", "root", true

		return New(p, &c).Generate(context.Background())
	}

	source := func() string {
		src, err := afero.ReadFile(p.FS, "/work/pkg/cmd/activate/cmd.go")
		require.NoError(t, err)

		return string(src)
	}

	recorded := func() []string {
		cmd, err := New(p, &Config{Path: "/work", Name: "activate", Parent: "root"}).findManifestCommand()
		require.NoError(t, err)

		return cmd.ArgNames
	}

	return p, generate, source, recorded
}

func TestGenerate_ArgNames(t *testing.T) {
	t.Parallel()

	p, generate, source, recorded := argNamesProject(t)

	require.NoError(t, generate(Config{Short: "s", Args: "RangeArgs(1, 2)", ArgNames: []string{"key", "site"}}))
	assert.Contains(t, source(), `"activate <key> [site]"`)
	assert.Equal(t, []string{"key", "site"}, recorded())

	require.NoError(t, generate(Config{}))
	assert.Contains(t, source(), `"activate <key> [site]"`, "a re-run that says nothing keeps them")
	assert.Equal(t, []string{"key", "site"}, recorded())

	before := source()
	err := generate(Config{Args: "ExactArgs(1)"})
	require.ErrorIs(t, err, ErrInvalidInput)
	assert.Contains(t, errors.FlattenHints(err), "key, site")
	assert.Contains(t, errors.FlattenHints(err), "ExactArgs(1)")
	assert.Contains(t, errors.FlattenHints(err), "--clear-arg-names")
	assert.Equal(t, before, source(), "a refusal writes nothing")

	require.NoError(t, generate(Config{ArgNames: []string{"licence"}}))
	assert.Contains(t, source(), `"activate <licence> [arg2]"`, "the recorded validator is used, and the list is replaced")
	assert.Equal(t, []string{"licence"}, recorded())

	require.NoError(t, New(p, &Config{Path: "/work", Force: true}).RegenerateProject(context.Background()))
	assert.Contains(t, source(), `"activate <licence> [arg2]"`)

	require.NoError(t, New(p, &Config{Path: "/work"}).RegenerateManifest(context.Background()))
	assert.Equal(t, []string{"licence"}, recorded())

	require.NoError(t, generate(Config{Args: "ExactArgs(1)", ClearArgNames: true}))
	assert.Contains(t, source(), `"activate <arg>"`)
	assert.Empty(t, recorded())
}

func TestGenerate_ArgNamesOnANestedCommand(t *testing.T) {
	t.Parallel()

	p := setupTestProject(t, "/work")
	generateCmd(t, p, "/work", "ops", "root")

	for _, names := range [][]string{{"src"}, {"dst"}} {
		c := Config{Path: "/work", Name: "copy", Parent: "ops", Short: "s", Force: true, Args: "ExactArgs(1)", ArgNames: names}
		require.NoError(t, New(p, &c).Generate(context.Background()))

		cmd, err := New(p, &Config{Path: "/work", Name: "copy", Parent: "ops"}).findManifestCommand()
		require.NoError(t, err)
		assert.Equal(t, names, cmd.ArgNames)
	}
}

// D6: whether a command is a pure group can change after its labels were set.
func TestGenerate_ArgNamesWaitOutAPureGroup(t *testing.T) {
	t.Parallel()

	p, generate, source, recorded := argNamesProject(t)
	require.NoError(t, generate(Config{Short: "s", Args: "ExactArgs(1)", ArgNames: []string{"key"}}))

	generateCmd(t, p, "/work", "now", "activate")
	assert.Contains(t, source(), "setup.GroupRunE")
	assert.NotContains(t, source(), "<key>")
	assert.Equal(t, []string{"key"}, recorded())

	require.NoError(t, New(p, &Config{Path: "/work"}).RegenerateManifest(context.Background()))
	assert.Equal(t, []string{"key"}, recorded())

	remove := New(p, &Config{Path: "/work", Name: "now", Parent: "activate", Force: true})
	require.NoError(t, remove.Remove(context.Background()))
	assert.Contains(t, source(), `"activate <key>"`)
}

// A hand-edited manifest meets the same rules as the flag.
func TestRegenerateProject_RefusesABadArgName(t *testing.T) {
	t.Parallel()

	p, generate, source, _ := argNamesProject(t)
	require.NoError(t, generate(Config{Short: "s", Args: "ExactArgs(1)", ArgNames: []string{"key"}}))

	path := ManifestPathFor("/work")
	data, err := afero.ReadFile(p.FS, path)
	require.NoError(t, err)
	require.Contains(t, string(data), "- key")

	before := source()

	for _, bad := range []string{"flags", `'key"'`, "Key"} {
		require.NoError(t, afero.WriteFile(p.FS, path, []byte(strings.Replace(string(data), "- key", "- "+bad, 1)), 0o600))
		err = New(p, &Config{Path: "/work", Force: true}).RegenerateProject(context.Background())
		require.ErrorIs(t, err, ErrInvalidInput, bad)
		assert.Equal(t, before, source())
	}
}
