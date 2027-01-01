package generator

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dave/dst/decorator"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestExtractCommandMetadata_ReadsTheNameFromUse(t *testing.T) {
	t.Parallel()

	const path = "/p/pkg/cmd/widget/cmd.go"

	tests := map[string]struct {
		fields, want string
		wantErr      bool
	}{
		"a string":              {fields: `Use: "deploy [target]"`, want: "deploy"},
		"a constant":            {fields: `Use: use`, want: "ship"},
		"a constant and text":   {fields: `Use: use + " <target>"`, want: "ship"},
		"brackets":              {fields: `Use: ("deploy")`, want: "deploy"},
		"no Use":                {fields: `Short: "x"`, want: "widget"},
		"an empty string":       {fields: `Use: ""`, wantErr: true},
		"a call":                {fields: `Use: fmt.Sprintf("%s x", use)`, wantErr: true},
		"an unknown name":       {fields: `Use: elsewhere`, wantErr: true},
		"text and unknown":      {fields: `Use: "deploy" + elsewhere`, wantErr: true},
		"another package name":  {fields: `Use: names.Deploy`, wantErr: true},
		"a called variable":     {fields: `Use: called`, wantErr: true},
		"a local call":          {fields: `Use: tr("commands.widget.use")`, wantErr: true},
		"a local call variable": {fields: `Use: translated`, wantErr: true},
		"a converted constant":  {fields: `Use: converted`, want: "sail"},
		"a conversion":          {fields: `Use: string(use)`, want: "ship"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			src := "package widget\n\nconst use = \"ship\"\n\nconst converted = string(\"sail\")\n\n" +
				"var called = i18n.T(\"commands.widget.use\")\n\nvar translated = tr(\"commands.widget.use\")\n\n" +
				"func NewCmdWidget(p *props.Props) *setup.Command {\n" +
				"\tcmd := &cobra.Command{" + tt.fields + "}\n\n\treturn setup.Wrap(\"\", cmd)\n}\n"
			require.NoError(t, afero.WriteFile(fs, path, []byte(src), DefaultFileMode))

			g := New(&props.Props{FS: fs, Logger: logger.NewNoop()}, &Config{Path: "/p"})

			cmd, _, _, err := g.extractCommandMetadata(path)
			if tt.wantErr {
				require.ErrorIs(t, err, errUnreadableUse)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, cmd.Name)
		})
	}
}

func TestExtractCommandMetadata_KeepsHelpTextHeldInAConstant(t *testing.T) {
	t.Parallel()

	const path = "/p/pkg/cmd/widget/cmd.go"

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, path, []byte(`package widget

const short = "Ship it"

func NewCmdWidget(p *props.Props) *setup.Command {
	return setup.Wrap("", &cobra.Command{Use: "widget", Short: short, Long: short + " now"})
}
`), DefaultFileMode))

	cmd, _, _, err := New(&props.Props{FS: fs, Logger: logger.NewNoop()}, &Config{Path: "/p"}).extractCommandMetadata(path)
	require.NoError(t, err)
	assert.Equal(t, MultilineString("Ship it"), cmd.Description)
	assert.Equal(t, MultilineString("Ship it now"), cmd.LongDescription)
}

func TestExtractConstants_JoinsTextWithPlus(t *testing.T) {
	t.Parallel()

	f, err := decorator.Parse(`package p

const long = intro + "\n\n" + (more)
const intro = "Ship it."

var more = "More."

const (
	same    = long
	sum     = 1 + 2
	away    = intro + elsewhere.Text
	circle  = round + "a"
	round   = circle + "b"
)
`)
	require.NoError(t, err)

	assert.Equal(t, map[string]string{
		"intro": "Ship it.",
		"more":  "More.",
		"long":  "Ship it.\n\nMore.",
		"same":  "Ship it.\n\nMore.",
	}, extractConstants(f))
}

func TestExtractConstants_FollowsAChainInAnyOrder(t *testing.T) {
	t.Parallel()

	const links = 20

	src := "package p\n"
	for i := range links {
		src += fmt.Sprintf("const c%d = c%d + \".\"\n", i, i+1)
	}

	f, err := decorator.Parse(src + fmt.Sprintf("const c%d = \"end\"\n", links))
	require.NoError(t, err)

	assert.Equal(t, "end"+strings.Repeat(".", links), extractConstants(f)["c0"])
}

func TestExtractCommandMetadata_ReadsAJoinedConstant(t *testing.T) {
	t.Parallel()

	const path = "/p/pkg/cmd/widget/cmd.go"

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, path, []byte(`package widget

const name = "wid" + "get"
const use = name + " <file>"
const intro = "Ship it."
const long = intro + "\n\nMore."

func NewCmdWidget(p *props.Props) *setup.Command {
	return setup.Wrap("", &cobra.Command{Use: use, Short: intro, Long: long})
}
`), DefaultFileMode))

	cmd, _, _, err := New(&props.Props{FS: fs, Logger: logger.NewNoop()}, &Config{Path: "/p"}).extractCommandMetadata(path)
	require.NoError(t, err)
	assert.Equal(t, "widget", cmd.Name)
	assert.Equal(t, MultilineString("Ship it.\n\nMore."), cmd.LongDescription)
}

// Help text the scan can't read keeps what the manifest already has. Recorded
// as empty, the next regenerate project would wipe it from the code (#393).
func TestRegenerateManifest_KeepsHelpTextItCannotRead(t *testing.T) {
	t.Parallel()

	fs, g := subtreeProject(t, map[string]string{"hook": registeringSource("hook", "hook/kid"), "hook/kid": registeringSource("hook/kid")})
	log := logger.NewBuffer()
	g.props.Logger = log

	write := func(dir, fields string) {
		source := strings.Replace(registeringSource(dir, map[string][]string{"hook": {"hook/kid"}}[dir]...),
			`Short: "`+filepath.Base(dir)+`"`, fields, 1) +
			"\nvar shouted = strings.ToUpper(\"all about kids\")\n"
		require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/"+dir+"/cmd.go", []byte(source), DefaultFileMode))
	}

	write("hook", `Short: "A hook", Long: "All about hooks"`)
	write("hook/kid", `Short: "A kid", Long: "All about kids"`)
	require.NoError(t, g.RegenerateManifest(t.Context()))
	assert.False(t, log.Contains("can't read"))

	write("hook", `Short: elsewhere.Short, Long: ""`)
	write("hook/kid", `Short: "A new kid", Long: shouted`)
	require.NoError(t, g.RegenerateManifest(t.Context()))

	m, err := DecodeManifestFile(fs, ManifestPathFor("/work"))
	require.NoError(t, err)

	at := slices.IndexFunc(m.Commands, func(c ManifestCommand) bool { return c.Name == "hook" })
	require.GreaterOrEqual(t, at, 0)

	hook := m.Commands[at]
	assert.Equal(t, MultilineString("A hook"), hook.Description, "unreadable, so kept")
	assert.Empty(t, hook.LongDescription, "set to nothing in the code")

	require.Len(t, hook.Commands, 1)
	assert.Equal(t, MultilineString("A new kid"), hook.Commands[0].Description)
	assert.Equal(t, MultilineString("All about kids"), hook.Commands[0].LongDescription, "unreadable, so kept")

	const keeps, hasNone = "the manifest keeps the text it had", "the manifest has none and regenerate project would remove it"

	assert.Equal(t, []string{"hook Short: " + keeps, "kid Long: " + keeps}, unreadHelpWarnings(log.Entries()))

	write("hook", `Short: "A hook", Long: help()`)
	write("hook/kid", `Short: "A new kid"`)
	require.NoError(t, g.RegenerateManifest(t.Context()))
	assert.Equal(t, "hook Long: "+hasNone, unreadHelpWarnings(log.Entries())[2])

	write("hook", `Short: "A hook", Long: tr("commands.hook.long")`)
	require.NoError(t, g.RegenerateManifest(t.Context()))

	warnings := unreadHelpWarnings(log.Entries())
	require.Len(t, warnings, 4, "the argument of a call is not the text")
	assert.Equal(t, "hook Long: "+hasNone, warnings[3])
}

// unreadHelpWarnings are the help text warnings, as "<command> <field>: <what
// happens to it>".
func unreadHelpWarnings(entries []logger.Entry) []string {
	var warned []string

	for _, e := range entries {
		if _, outcome, found := strings.Cut(e.Message, "can't read a command's help text, so "); found {
			warned = append(warned, fmt.Sprintf("%v %v: %s", keyval(e, "command"), keyval(e, "field"), outcome))
		}
	}

	return warned
}

func keyval(e logger.Entry, key string) any {
	if at := slices.Index(e.Keyvals, any(key)); at >= 0 && at+1 < len(e.Keyvals) {
		return e.Keyvals[at+1]
	}

	return nil
}

func TestRegenerateManifest_AnUnreadableNameChangesNothing(t *testing.T) {
	t.Parallel()

	source := strings.Replace(registeringSource("hook", "hook/kid"), `Use: "hook"`, `Use: elsewhere`, 1)
	fs, g := subtreeProject(t, map[string]string{"hook": source})
	before, _ := readRoundTripManifest(t, fs)

	err := g.RegenerateManifest(t.Context())
	require.ErrorIs(t, err, errUnreadableUse)
	assert.Contains(t, err.Error(), "/work/pkg/cmd/hook/cmd.go")

	after, _ := readRoundTripManifest(t, fs)
	assert.Equal(t, before, after)
}
