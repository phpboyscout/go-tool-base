package generate

import (
	"io"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

func TestGenerateCommand_ArgNameFlags(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := &props.Props{FS: fs, Logger: logger.NewNoop(), Config: testutil.StoreFromYAML(t, ""), Version: version.NewInfo("v1.0.0", "", "")}

	for path, content := range map[string]string{
		"/work/go.mod": "module example.com/tool\n\nrequire gitlab.com/phpboyscout/go-tool-base v1.0.0\n",
		"/work/pkg/cmd/root/cmd.go": `package root

import (
	"github.com/spf13/cobra"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func NewCmdRoot(props *props.Props) *cobra.Command {
	cmd := &cobra.Command{Use: "tool"}

	return cmd
}
`,
		"/work/.gtb/manifest.yaml": "properties:\n  name: tool\nversion:\n  gtb: v1.0.0\n",
	} {
		require.NoError(t, afero.WriteFile(fs, path, []byte(content), 0o644))
	}

	run := func(extra ...string) error {
		cmd := NewCmdCommand(p, &SharedFlags{})
		cmd.SetArgs(append([]string{"--path", "/work", "--name", "copy", "--short", "Copy", "--force"}, extra...))
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)

		return cmd.ExecuteContext(t.Context())
	}

	recorded := func() []string {
		m, err := generator.DecodeManifestFile(fs, generator.ManifestPathFor("/work"))
		require.NoError(t, err)
		require.Len(t, m.Commands, 1)

		return m.Commands[0].ArgNames
	}

	require.NoError(t, run("--args", "ExactArgs(2)", "--arg-name", "src", "--arg-name", "dst"))
	assert.Equal(t, []string{"src", "dst"}, recorded())

	require.ErrorContains(t, run("--arg-name", "src", "--clear-arg-names"), "none of the others can be")
	assert.Equal(t, []string{"src", "dst"}, recorded())

	require.NoError(t, run("--clear-arg-names"))
	assert.Empty(t, recorded())
}

func TestAddFlag_RefusesABadRecordedArgName(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := &props.Props{FS: fs, Logger: logger.NewNoop(), Config: testutil.StoreFromYAML(t, "")}
	manifest := []byte("properties:\n  name: tool\ncommands:\n  - name: copy\n    description: Copy\n    args: ExactArgs(1)\n    arg_names: [Bad]\n")

	require.NoError(t, afero.WriteFile(fs, "/work/go.mod", []byte("module example.com/tool\n\nrequire gitlab.com/phpboyscout/go-tool-base v1.0.0\n"), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/manifest.yaml", manifest, 0o644))

	cmd := NewCmdAddFlag(p, &SharedFlags{})
	cmd.SetArgs([]string{"--path", "/work", "--command", "copy", "--name", "dry", "--type", "bool"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	require.ErrorIs(t, cmd.ExecuteContext(t.Context()), generator.ErrInvalidInput)

	after, err := afero.ReadFile(fs, "/work/.gtb/manifest.yaml")
	require.NoError(t, err)
	assert.Equal(t, string(manifest), string(after))
}
