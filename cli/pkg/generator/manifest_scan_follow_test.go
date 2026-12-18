package generator

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// Each way of registering hook/kid used to drop kid from the rebuilt manifest
// with no warning, and the next regenerate project then dropped it from the
// tool (#264).
func TestRegenerateManifest_FollowsEveryWayOfRegistering(t *testing.T) {
	t.Parallel()

	direct := registeringSource("hook", "hook/kid")
	register := "\tcmd.AddCommand(ca.NewCmdKid(props))\n"

	for name, source := range map[string]string{
		"a var declaration":    strings.Replace(direct, register, "\tvar k = ca.NewCmdKid(props)\n\tcmd.AddCommand(k)\n", 1),
		"a typed var":          strings.Replace(direct, register, "\tvar k *setup.Command = ca.NewCmdKid(props)\n\tcmd.AddCommand(k)\n", 1),
		"an if block":          strings.Replace(direct, register, "\tif props != nil {\n"+register+"\t}\n", 1),
		"an else block":        strings.Replace(direct, register, "\tif props == nil {\n\t\treturn cmd\n\t} else {\n"+register+"\t}\n", 1),
		"a loop body":          strings.Replace(direct, register, "\tfor range 1 {\n"+register+"\t}\n", 1),
		"a short var in an if": strings.Replace(direct, register, "\tif k := ca.NewCmdKid(props); k != nil {\n\t\tcmd.AddCommand(k)\n\t}\n", 1),
		"a switch case":        strings.Replace(direct, register, "\tswitch {\n\tcase props != nil:\n"+register+"\t}\n", 1),
		"a select":             strings.Replace(direct, register, "\tselect {\n\tdefault:\n"+register+"\t}\n", 1),
		"a labelled loop":      strings.Replace(direct, register, "\tL:\n\tfor range 1 {\n"+register+"\t\tbreak L\n\t}\n", 1),
		"a bare block":         strings.Replace(direct, register, "\t{\n"+register+"\t}\n", 1),
		"after an early return": strings.Replace(direct, register,
			"\tif props == nil {\n\t\treturn setup.Wrap(\"other\", &cobra.Command{Use: \"other\", Short: \"other\"})\n\t}\n"+register, 1),
		"a var in a block":    strings.Replace(direct, register, "\tif props != nil {\n\t\tvar k = ca.NewCmdKid(props)\n\t\tcmd.AddCommand(k)\n\t}\n", 1),
		"a three-clause loop": strings.Replace(direct, register, "\tfor i := 0; i < 1; i++ {\n"+register+"\t}\n", 1),
		"a type switch":       strings.Replace(direct, register, "\tswitch any(props).(type) {\n\tdefault:\n"+register+"\t}\n", 1),
		"a dot import": strings.Replace(strings.Replace(direct, register, "\tcmd.AddCommand(NewCmdKid(props))\n", 1),
			`ca "test-tool/pkg/cmd/hook/kid"`, `. "test-tool/pkg/cmd/hook/kid"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs, g := subtreeProject(t, map[string]string{"hook": source})

			require.NoError(t, g.RegenerateManifest(context.Background()))

			_, m := readRoundTripManifest(t, fs)
			require.Len(t, m.Commands, 1)
			assert.Equal(t, "hook", m.Commands[0].Name, "a branch's own command does not rename hook")
			require.Len(t, m.Commands[0].Commands, 1, "hook keeps kid")
			assert.Equal(t, "kid", m.Commands[0].Commands[0].Name)
		})
	}
}

// Beside a dot import, an unqualified call to a function the import does not
// declare is still the package's own helper, not a registration of the import.
func TestRegenerateManifest_ADotImportLeavesTheOwnPackagesHelperAlone(t *testing.T) {
	t.Parallel()

	source := strings.Replace(strings.Replace(registeringSource("hook", "hook/kid"),
		"\tcmd.AddCommand(ca.NewCmdKid(props))\n", "\tcmd.AddCommand(NewCmdKid(props))\n\tcmd.AddCommand(NewCmdExtra(props))\n", 1),
		`ca "test-tool/pkg/cmd/hook/kid"`, `. "test-tool/pkg/cmd/hook/kid"`, 1)

	fs, g := subtreeProject(t, map[string]string{"hook": source})
	helper := `package hook
import (
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)
func NewCmdExtra(props *props.Props) *setup.Command { return nil }`
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/hook/extra.go", []byte(helper), 0o644))
	// kid's tests are not part of the package hook imports, so a name only they
	// declare is not one the dot import supplies.
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/hook/kid/cmd_test.go",
		[]byte("package kid\nfunc NewCmdExtra() {}\n"), 0o644))

	require.NoError(t, g.RegenerateManifest(context.Background()))

	_, m := readRoundTripManifest(t, fs)
	require.Len(t, m.Commands, 1)
	require.Len(t, m.Commands[0].Commands, 1)
	assert.Equal(t, "kid", m.Commands[0].Commands[0].Name)
}

// A flag defined in a branch is not one every run of the command has, so the
// manifest does not record it as though it were.
func TestRegenerateManifest_LeavesOutAFlagDefinedInABranch(t *testing.T) {
	t.Parallel()

	source := strings.Replace(registeringSource("hook", "hook/kid"), "\treturn cmd\n",
		"\tif props != nil {\n\t\tcmd.Flags().String(\"sometimes\", \"\", \"only sometimes\")\n\t}\n\treturn cmd\n", 1)

	fs, g := subtreeProject(t, map[string]string{"hook": source})

	require.NoError(t, g.RegenerateManifest(context.Background()))

	_, m := readRoundTripManifest(t, fs)
	require.Len(t, m.Commands, 1)
	assert.Empty(t, m.Commands[0].Flags)
}

// Several names assigned several calls pair with them in order, so each
// variable registers its own command and neither is lost.
func TestRegenerateManifest_PairsEachVariableWithItsOwnCall(t *testing.T) {
	t.Parallel()

	both := registeringSource("hook", "hook/kid", "hook/left")
	register := "\tcmd.AddCommand(ca.NewCmdKid(props))\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n"
	require.Contains(t, both, register)

	for name, assign := range map[string]string{
		"a var declaration": "\tvar k, l = ca.NewCmdKid(props), cb.NewCmdLeft(props)\n",
		"a short variable":  "\tk, l := ca.NewCmdKid(props), cb.NewCmdLeft(props)\n",
		"inside a block":    "\t{\n\t\tk, l := ca.NewCmdKid(props), cb.NewCmdLeft(props)\n\t\tcmd.AddCommand(k)\n\t\tcmd.AddCommand(l)\n\t}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			source := strings.Replace(both, register, assign+"\tcmd.AddCommand(k)\n\tcmd.AddCommand(l)\n", 1)
			if name == "inside a block" {
				source = strings.Replace(both, register, assign, 1)
			}

			fs, g := subtreeProject(t, map[string]string{"hook": source, "hook/left": registeringSource("hook/left")})

			require.NoError(t, g.RegenerateManifest(context.Background()))

			_, m := readRoundTripManifest(t, fs)
			require.Len(t, m.Commands, 1)

			var kids []string
			for _, c := range m.Commands[0].Commands {
				kids = append(kids, c.Name)
			}

			assert.ElementsMatch(t, []string{"kid", "left"}, kids)
		})
	}
}

// hookChildren rebuilds the manifest of a project whose hook registers through
// body in place of its two direct registrations of kid and left.
func hookChildren(t *testing.T, body string) ([]string, error) {
	t.Helper()

	both := registeringSource("hook", "hook/kid", "hook/left")
	register := "\tcmd.AddCommand(ca.NewCmdKid(props))\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n"
	require.Contains(t, both, register)

	fs, g := subtreeProject(t, map[string]string{
		"hook":      strings.Replace(both, register, body, 1),
		"hook/left": registeringSource("hook/left"),
	})

	if err := g.RegenerateManifest(context.Background()); err != nil {
		return nil, err
	}

	_, m := readRoundTripManifest(t, fs)
	require.Len(t, m.Commands, 1)

	var kids []string
	for _, c := range m.Commands[0].Commands {
		kids = append(kids, c.Name)
	}

	return kids, nil
}

// A variable bound once, to a call, holds that command wherever it is
// registered.
func TestRegenerateManifest_FollowsAVariableBoundOnce(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"registered in a block": {
			"\tk := ca.NewCmdKid(props)\n\tif props != nil {\n\t\tcmd.AddCommand(k)\n\t}\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n",
			[]string{"kid", "left"},
		},
		"bound in a block": {
			"\tif props != nil {\n\t\tk := ca.NewCmdKid(props)\n\t\tcmd.AddCommand(k)\n\t}\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n",
			[]string{"kid", "left"},
		},
		"not the first name": {
			"\terr, k := any(nil), ca.NewCmdKid(props)\n\t_ = err\n\tcmd.AddCommand(k, cb.NewCmdLeft(props))\n",
			[]string{"kid", "left"},
		},
		"through Register in a block": {
			"\tif props != nil {\n\t\tcmd.Register(ca.NewCmdKid(props), cb.NewCmdLeft(props))\n\t}\n",
			[]string{"kid", "left"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			kids, err := hookChildren(t, tc.body)
			require.NoError(t, err)
			assert.ElementsMatch(t, tc.want, kids)
		})
	}
}

// A form the scan does not follow would drop the command it registers. While
// the command's package is imported, that is refused rather than written.
func TestRegenerateManifest_RefusesAnImportedCommandItCannotFollow(t *testing.T) {
	t.Parallel()

	left := "\tcmd.AddCommand(cb.NewCmdLeft(props))\n"

	for name, body := range map[string]string{
		"assigned in either branch":   "\tvar k *setup.Command\n\tif props != nil {\n\t\tk = ca.NewCmdKid(props)\n\t} else {\n\t\tk = cb.NewCmdLeft(props)\n\t}\n\tcmd.AddCommand(k)\n",
		"reassigned":                  "\tk := cb.NewCmdLeft(props)\n\tk = ca.NewCmdKid(props)\n\tcmd.AddCommand(k)\n" + left,
		"carried round a loop":        "\tk := cb.NewCmdLeft(props)\n\tfor range 2 {\n\t\tcmd.AddCommand(k)\n\t\tk = ca.NewCmdKid(props)\n\t}\n",
		"a shadow":                    "\tk := ca.NewCmdKid(props)\n\tif props != nil {\n\t\tk := cb.NewCmdLeft(props)\n\t\tcmd.AddCommand(k)\n\t}\n\tcmd.AddCommand(k)\n",
		"a copy":                      "\tk := ca.NewCmdKid(props)\n\tj := k\n\tcmd.AddCommand(j)\n" + left,
		"through its address":         "\tk := ca.NewCmdKid(props)\n\tp := &k\n\tcmd.AddCommand(*p)\n" + left,
		"changed through its address": "\tk := ca.NewCmdKid(props)\n\tp := &k\n\t*p = cb.NewCmdLeft(props)\n\tcmd.AddCommand(k)\n" + left,
		"a range rebinding its name":  "\tk := ca.NewCmdKid(props)\n\t_ = k\n\tfor _, k := range []*setup.Command{cb.NewCmdLeft(props)} {\n\t\tcmd.AddCommand(k)\n\t}\n" + left,
		"one call for several names":  "\tk, err := ca.NewCmdKid(props)\n\t_ = err\n\tcmd.AddCommand(k)\n" + left,
		"a range over commands":       "\tfor _, c := range []*setup.Command{ca.NewCmdKid(props), cb.NewCmdLeft(props)} {\n\t\tcmd.AddCommand(c)\n\t}\n",
		"a function literal":          "\tfunc() {\n\t\tcmd.AddCommand(ca.NewCmdKid(props))\n\t}()\n" + left,
		"a defer":                     "\tdefer cmd.AddCommand(ca.NewCmdKid(props))\n" + left,
		"a wrapped constructor":       "\tcmd.AddCommand(must(ca.NewCmdKid(props)))\n" + left,
		"passed to another call":      "\tif props != nil {\n\t\tprintln(ca.NewCmdKid(props))\n\t}\n" + left,
		"on a rebound name":           "\tl := cb.NewCmdLeft(props)\n\tcmd.AddCommand(l)\n\tif props != nil {\n\t\tcmd := l\n\t\tcmd.AddCommand(ca.NewCmdKid(props))\n\t}\n",
		"on a subcommand":             "\tk := ca.NewCmdKid(props)\n\tk.Register(cb.NewCmdLeft(props))\n\tcmd.Register(k)\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := hookChildren(t, body)
			require.ErrorIs(t, err, ErrCommandUnfollowed)
			assert.Contains(t, errors.FlattenHints(err), "The manifest has not been changed.")
		})
	}
}

// A generated root returns its command with props and an error, so the
// command it registers on is the first of several results.
func TestRegenerateManifest_ChecksTheReceiverOfASeveralResultConstructor(t *testing.T) {
	t.Parallel()

	both := registeringSource("hook", "hook/kid", "hook/left")
	register := "\tcmd.AddCommand(ca.NewCmdKid(props))\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n\treturn cmd\n"
	require.Contains(t, both, register)

	source := strings.Replace(strings.Replace(both, register,
		"\tk := ca.NewCmdKid(props)\n\tk.Register(cb.NewCmdLeft(props))\n\tcmd.Register(k)\n\treturn cmd, props, nil\n", 1),
		"*setup.Command {", "(*setup.Command, *props.Props, error) {", 1)
	_, g := subtreeProject(t, map[string]string{"hook": source, "hook/left": registeringSource("hook/left")})

	require.ErrorIs(t, g.RegenerateManifest(context.Background()), ErrCommandUnfollowed)
}

// A constructor returning a helper's result is read through the one variable
// handed to the helper. With none, or several, no registration in it is known
// to be on its own command.
func TestRegenerateManifest_ChecksTheReceiverWhenTheReturnIsNoVariable(t *testing.T) {
	t.Parallel()

	both := registeringSource("hook", "hook/kid", "hook/left")
	register := "\tcmd.AddCommand(ca.NewCmdKid(props))\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n\treturn cmd\n"
	require.Contains(t, both, register)

	for name, body := range map[string]string{
		"on a subcommand":                  "\tk := ca.NewCmdKid(props)\n\tk.AddCommand(cb.NewCmdLeft(props))\n\tcmd.AddCommand(k)\n\treturn setup.Wrap(\"hook\", cmd.Command)\n",
		"on a copy":                        "\tk := ca.NewCmdKid(props)\n\tkc := k\n\tkc.AddCommand(cb.NewCmdLeft(props))\n\tcmd.AddCommand(k)\n\treturn setup.Wrap(\"hook\", cmd.Command)\n",
		"a struct's field":                 "\tk := ca.NewCmdKid(props)\n\ts := struct{ own, kid *setup.Command }{cmd, k}\n\ts.kid.Register(cb.NewCmdLeft(props))\n\ts.own.Register(k)\n\treturn s.own\n",
		"a field of the returned variable": "\tk := ca.NewCmdKid(props)\n\tcmd.Command.Register(k)\n\tcmd.kid.Register(cb.NewCmdLeft(props))\n\treturn cmd\n",
		"no variable handed":               "\tcmd.AddCommand(ca.NewCmdKid(props))\n\treturn setup.Wrap(\"hook\", nil)\n",
		"two variables handed":             "\tcmd.AddCommand(ca.NewCmdKid(props))\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n\treturn pick(cmd, props)\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			source := strings.Replace(both, register, body, 1)
			_, g := subtreeProject(t, map[string]string{"hook": source, "hook/left": registeringSource("hook/left")})

			require.ErrorIs(t, g.RegenerateManifest(context.Background()), ErrCommandUnfollowed)
		})
	}

	t.Run("the cobra command it embeds", func(t *testing.T) {
		t.Parallel()

		source := strings.Replace(both, register,
			"\tcmd.AddCommand(ca.NewCmdKid(props))\n\tcmd.Command.AddCommand(cb.NewCmdLeft(props))\n\treturn setup.Wrap(\"hook\", cmd.Command)\n", 1)
		fs, g := subtreeProject(t, map[string]string{"hook": source, "hook/left": registeringSource("hook/left")})

		require.NoError(t, g.RegenerateManifest(context.Background()))

		_, m := readRoundTripManifest(t, fs)
		require.Len(t, m.Commands, 1)
		require.Len(t, m.Commands[0].Commands, 2)
	})

	t.Run("one variable handed, through nested helpers", func(t *testing.T) {
		t.Parallel()

		source := strings.Replace(both, register,
			"\tcmd.AddCommand(ca.NewCmdKid(props))\n\treturn setup.ExcludeFromMCP(setup.AnnotateMCP(cmd, setup.MCPHints{}))\n", 1)
		_, refused := subtreeProject(t, map[string]string{"hook": source, "hook/left": registeringSource("hook/left")})

		require.ErrorIs(t, refused.RegenerateManifest(context.Background()), ErrCommandUnfollowed,
			"left is imported and registered nowhere, so it is refused; kid must not be")

		source = strings.Replace(source, "\tcmd.AddCommand(ca.NewCmdKid(props))\n", "\tcmd.AddCommand(ca.NewCmdKid(props))\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n", 1)
		fs, g := subtreeProject(t, map[string]string{"hook": source, "hook/left": registeringSource("hook/left")})

		require.NoError(t, g.RegenerateManifest(context.Background()))

		_, m := readRoundTripManifest(t, fs)
		require.Len(t, m.Commands, 1)
		require.Len(t, m.Commands[0].Commands, 2)
	})
}

// A constructor taking its children as arguments, as the framework's root
// does, registers them on the command it builds. Only when that is the
// constructor's own command are they its children.
func TestRegenerateManifest_CreditsChildArgumentsOnlyToTheCommandBuilt(t *testing.T) {
	t.Parallel()

	both := registeringSource("hook", "hook/kid", "hook/left")
	register := "\tcmd.AddCommand(ca.NewCmdKid(props))\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n\treturn cmd\n"
	require.Contains(t, both, register)

	for name, tc := range map[string]struct {
		body string
		kids []string
	}{
		"bound to another variable": {body: "\tk := ca.NewCmdKid(props, cb.NewCmdLeft(props))\n\tcmd.AddCommand(k)\n\treturn cmd\n"},
		"a statement":               {body: "\tcmd.AddCommand(ca.NewCmdKid(props))\n\tca.NewCmdKid(props, cb.NewCmdLeft(props))\n\treturn cmd\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs, g := subtreeProject(t, map[string]string{
				"hook":      strings.Replace(both, register, tc.body, 1),
				"hook/left": registeringSource("hook/left"),
			})

			err := g.RegenerateManifest(context.Background())
			if tc.kids == nil {
				require.ErrorIs(t, err, ErrCommandUnfollowed)

				return
			}

			require.NoError(t, err)
			_, m := readRoundTripManifest(t, fs)
			require.Len(t, m.Commands, 1)

			var kids []string
			for _, c := range m.Commands[0].Commands {
				kids = append(kids, c.Name)
			}

			assert.ElementsMatch(t, tc.kids, kids)
		})
	}
}

// A constructor that decorates the command it is handed returns a parameter.
// A shadow of it in a block stands for another command.
func TestRegenerateManifest_RefusesAShadowedParameter(t *testing.T) {
	t.Parallel()

	both := registeringSource("hook", "hook/kid", "hook/left")
	register := "\tcmd.AddCommand(ca.NewCmdKid(props))\n\tcmd.AddCommand(cb.NewCmdLeft(props))\n\treturn cmd\n"
	require.Contains(t, both, register)
	require.Contains(t, both, "func NewCmdHook(props *props.Props) *setup.Command {")

	decorate := func(body string) string {
		source := strings.Replace(both, "func NewCmdHook(props *props.Props) *setup.Command {",
			"func NewCmdHook(props *props.Props, cmd *setup.Command) *setup.Command {", 1)
		source = regexp.MustCompile(`(?m)^\tcmd :?= .*\n`).ReplaceAllString(source, "")

		return strings.Replace(source, register, body, 1)
	}

	_, followed := subtreeProject(t, map[string]string{
		"hook":      decorate(register),
		"hook/left": registeringSource("hook/left"),
	})
	require.NoError(t, followed.RegenerateManifest(context.Background()), "an unshadowed parameter is the command")

	_, shadowed := subtreeProject(t, map[string]string{
		"hook": decorate("\tk := ca.NewCmdKid(props)\n\tif props != nil {\n\t\tcmd := k\n\t\tcmd.AddCommand(cb.NewCmdLeft(props))\n\t}\n" +
			"\tcmd.AddCommand(k)\n\treturn cmd\n"),
		"hook/left": registeringSource("hook/left"),
	})
	require.ErrorIs(t, shadowed.RegenerateManifest(context.Background()), ErrCommandUnfollowed)
}

// The root gtb generates with the external adapter passes its children
// through append, with the adapter's commands spread after them.
func TestRegenerateManifest_FollowsTheAdapterRootsChildren(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/work/go.mod", []byte("module test-tool\n"), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/manifest.yaml", []byte("properties:\n  name: test-tool\n"), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/root/cmd.go", []byte(`package root
import (
	gtbRoot "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/root"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	"test-tool/internal/external"
	"test-tool/pkg/cmd/hook"
)
func NewCmdRoot(p *props.Props) (*setup.Command, *props.Props, error) {
	rootCmd := gtbRoot.NewCmdRoot(p, append([]*setup.Command{hook.NewCmdHook(p)}, external.Commands(p)...)...)
	return rootCmd, p, nil
}
`), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/hook/cmd.go", []byte(registeringSource("hook")), 0o644))

	g := New(&props.Props{FS: fs, Logger: logger.NewNoop(), Config: emptyTestStore(t), Tool: props.Tool{Name: "test-tool"}},
		&Config{Path: "/work"})

	require.NoError(t, g.RegenerateManifest(context.Background()))

	_, m := readRoundTripManifest(t, fs)
	require.Len(t, m.Commands, 1)
	assert.Equal(t, "hook", m.Commands[0].Name)
}

// A helper that registers a command still imports it, so the command is
// refused rather than dropped, wherever the helper is. A subpackage of the
// left-out command is a package of its own, which a live command may import.
func TestRegenerateManifest_RefusesACommandAHelperRegisters(t *testing.T) {
	t.Parallel()

	for name, dir := range map[string]string{
		"under internal":                    "/work/internal/wiring",
		"under testdata":                    "/work/testdata/wiring",
		"under _":                           "/work/_wiring",
		"under vendor":                      "/work/vendor/wiring",
		"under a dot":                       "/work/.wiring",
		"under the left-out command itself": "/work/pkg/cmd/hook/kid/wiring",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs, g := subtreeProject(t, map[string]string{"hook": registeringSource("hook")})
			require.NoError(t, afero.WriteFile(fs, dir+"/wiring.go", []byte(`package wiring
import ca "test-tool/pkg/cmd/hook/kid"
func Attach(cmd interface{ AddCommand(...any) }, props any) { cmd.AddCommand(ca.NewCmdKid(nil)) }
`), 0o644))

			err := g.RegenerateManifest(context.Background())
			if dir == "/work/vendor/wiring" || dir == "/work/.wiring" {
				require.NoError(t, err, "no package there is imported as the module's own")

				return
			}

			require.ErrorIs(t, err, ErrCommandUnfollowed)
			assert.Contains(t, err.Error(), strings.TrimPrefix(dir, "/work/")+"/wiring.go imports pkg/cmd/hook/kid")
		})
	}
}

// A command nothing imports, or only its own tests or another left-out command
// imports, is dead code: the scan leaves it out with a warning, as before.
func TestRegenerateManifest_LeavesOutACommandNothingImports(t *testing.T) {
	t.Parallel()

	fs, g := subtreeProject(t, map[string]string{
		"hook":     registeringSource("hook"),
		"hook/kid": registeringSource("hook/kid", "hook/kid/after"),
	})
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/hook/cmd_test.go", []byte("package hook\nimport _ \"test-tool/pkg/cmd/hook/kid\"\n"), 0o644))

	require.NoError(t, g.RegenerateManifest(context.Background()))

	_, m := readRoundTripManifest(t, fs)
	require.Len(t, m.Commands, 1)
	assert.Empty(t, m.Commands[0].Commands)
}
