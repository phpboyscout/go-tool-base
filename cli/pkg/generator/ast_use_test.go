package generator

import (
	"strings"
	"testing"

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
		"a string":             {fields: `Use: "deploy [target]"`, want: "deploy"},
		"a constant":           {fields: `Use: use`, want: "ship"},
		"a constant and text":  {fields: `Use: use + " <target>"`, want: "ship"},
		"brackets":             {fields: `Use: ("deploy")`, want: "deploy"},
		"no Use":               {fields: `Short: "x"`, want: "widget"},
		"an empty string":      {fields: `Use: ""`, wantErr: true},
		"a call":               {fields: `Use: fmt.Sprintf("%s x", use)`, wantErr: true},
		"an unknown name":      {fields: `Use: elsewhere`, wantErr: true},
		"text and unknown":     {fields: `Use: "deploy" + elsewhere`, wantErr: true},
		"another package name": {fields: `Use: names.Deploy`, wantErr: true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			src := "package widget\n\nconst use = \"ship\"\n\nfunc NewCmdWidget(p *props.Props) *setup.Command {\n" +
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
