package generator

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/dave/dst"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func TestValidateManifestCommand_Args(t *testing.T) {
	t.Parallel()

	for args, valid := range map[string]bool{
		"":                 true,
		"NoArgs":           true,
		"RangeArgs(1, 2)":  true,
		"exactly one":      false,
		"ExactArgs(limit)": false,
	} {
		child := ManifestCommand{Name: "child", Description: "A child.", Args: args}
		err := validateManifestCommands([]ManifestCommand{{Name: "parent", Description: "A parent.", Commands: []ManifestCommand{child}}})

		if valid {
			require.NoError(t, err, args)

			continue
		}

		require.ErrorIs(t, err, ErrInvalidInput, args)
		assert.Contains(t, errors.FlattenHints(err), "RangeArgs(min, max)", args)
	}
}

func TestProcessCobraKey_LeavesOutAnArgsValidatorTheManifestCannotHold(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer

	g := &Generator{props: &props.Props{Logger: slog.New(slog.NewTextHandler(&logs, nil))}}
	matchAll := &dst.CallExpr{Fun: &dst.SelectorExpr{X: dst.NewIdent("cobra"), Sel: dst.NewIdent("MatchAll")}}

	var cmd ManifestCommand

	g.processCobraKey("Args", "", matchAll, "NewCmdThing", &cmd)

	assert.Empty(t, cmd.Args)
	assert.Contains(t, logs.String(), "MatchAll")
}

// Every command that renders a recorded command refuses its args and its
// argument names before it writes anything, rather than leave them out.
func TestRecordedArgsAreCheckedBeforeARender(t *testing.T) {
	t.Parallel()

	const manifest = "properties:\n  name: mytool\ncommands:\n  - name: post\n    description: publish\n"

	entries := map[string]string{
		"args":      manifest + "    args: MatchAll(ExactArgs(1))\n",
		"arg_names": manifest + "    args: ExactArgs(1)\n    arg_names: [Bad]\n",
	}

	for name, run := range map[string]func(ctx context.Context, g *Generator) error{
		"enable mcp": func(ctx context.Context, g *Generator) error { return g.SetMCPEnabled(ctx, "post", true) },
		"annotate": func(ctx context.Context, g *Generator) error {
			return g.SetMCPHints(ctx, "post", setup.MCPReadOnly(), false)
		},
		"generate command": func(ctx context.Context, g *Generator) error {
			g.config.Name = "post"

			return g.Generate(ctx)
		},
		"generate command --dry-run": func(ctx context.Context, g *Generator) error {
			g.config.Name = "post"

			_, err := g.GenerateDryRun(ctx)

			return err
		},
		"a parent's reshape": func(ctx context.Context, g *Generator) error {
			m, err := g.loadManifest()
			if err != nil {
				return err
			}

			return g.reshapeParent(ctx, m.Commands[0], nil)
		},
	} {
		for field, recorded := range entries {
			t.Run(name+"/"+field, func(t *testing.T) {
				t.Parallel()

				p, root, fs := newSetEnabledFixture(t)
				require.NoError(t, afero.WriteFile(fs, root+"/.gtb/manifest.yaml", []byte(recorded), 0o644))
				require.NoError(t, afero.WriteFile(fs, root+"/go.mod", []byte("module example.com/mytool\n"), 0o644))

				require.ErrorIs(t, run(context.Background(), New(p, &Config{Path: root})), ErrInvalidInput)

				after, err := afero.ReadFile(fs, root+"/.gtb/manifest.yaml")
				require.NoError(t, err)
				assert.Equal(t, recorded, string(after))

				exists, err := afero.Exists(fs, root+"/pkg/cmd/post/cmd.go")
				require.NoError(t, err)
				assert.False(t, exists)
			})
		}
	}
}
