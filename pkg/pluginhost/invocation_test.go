package pluginhost

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

func invocationTree() *pluginv1.Command {
	return &pluginv1.Command{
		Name:  "noddy",
		Flags: []*pluginv1.Flag{{Name: "verbose", Shorthand: "v", Type: pluginv1.Flag_TYPE_BOOL, Persistent: true}},
		Commands: []*pluginv1.Command{{
			Name:     "deploy",
			Runnable: true,
			Args:     &pluginv1.Args{Min: 1, Max: 1, Valid: []string{"staging", "live"}},
			Flags: []*pluginv1.Flag{
				{Name: "replicas", Type: pluginv1.Flag_TYPE_INT, Required: true},
				{Name: "timeout", Type: pluginv1.Flag_TYPE_DURATION},
				{Name: "ratio", Type: pluginv1.Flag_TYPE_FLOAT},
				{Name: "mode", Type: pluginv1.Flag_TYPE_STRING, Valid: []string{"fast", "safe"}},
				{Name: "tag", Type: pluginv1.Flag_TYPE_STRING_SLICE},
			},
		}},
	}
}

func TestStartFor_ReadsAValidInvocation(t *testing.T) {
	t.Parallel()

	start, err := startFor(invocationTree(), []string{"deploy", "-v", "--replicas", "3", "--tag", "a,b", "--tag=c", "--mode=safe", "live"})
	require.NoError(t, err)

	assert.Equal(t, []string{"deploy"}, start.GetCommand())
	assert.Equal(t, []string{"live"}, start.GetArgs())

	got := map[string][]string{}
	for _, f := range start.GetFlags() {
		got[f.GetName()] = f.GetValues()
	}

	assert.Equal(t, map[string][]string{
		"verbose": {"true"}, "replicas": {"3"}, "tag": {"a,b", "c"}, "mode": {"safe"},
	}, got, "each value as written, once per occurrence")
}

func TestStartFor_RefusesWhatTheCommandDoesNotDeclare(t *testing.T) {
	t.Parallel()

	for name, args := range map[string][]string{
		"an int that is not one":       {"deploy", "--replicas", "three", "live"},
		"a duration that is not one":   {"deploy", "--replicas", "3", "--timeout", "soon", "live"},
		"an int in another base":       {"deploy", "--replicas", "0x10", "live"},
		"an int with an underscore":    {"deploy", "--replicas", "1_000", "live"},
		"a float that is not one":      {"deploy", "--replicas", "3", "--ratio", "half", "live"},
		"a bool that is not one":       {"deploy", "--replicas", "3", "--verbose=maybe", "live"},
		"a value outside the list":     {"deploy", "--replicas", "3", "--mode", "reckless", "live"},
		"a required flag left out":     {"deploy", "live"},
		"too many arguments":           {"deploy", "--replicas", "3", "live", "staging"},
		"too few arguments":            {"deploy", "--replicas", "3"},
		"an argument outside the list": {"deploy", "--replicas", "3", "production"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := startFor(invocationTree(), args)
			require.ErrorIs(t, err, ErrPluginUsage)
		})
	}
}

func TestStartFor_AZeroArgsTakesNone(t *testing.T) {
	t.Parallel()

	root := &pluginv1.Command{Name: "noddy", Runnable: true}

	_, err := startFor(root, nil)
	require.NoError(t, err)

	_, err = startFor(root, []string{"stray"})
	require.ErrorIs(t, err, ErrPluginUsage)
}

func TestStartFor_ATreeCobraCouldNotBuildDoesNotPanic(t *testing.T) {
	t.Parallel()

	root := &pluginv1.Command{Name: "noddy", Runnable: true, Flags: []*pluginv1.Flag{
		{Name: "dup", Shorthand: "d"}, {Name: "dup", Shorthand: "d"}, {Name: "wide", Shorthand: "ab"},
	}}

	assert.NotPanics(t, func() { _, _ = startFor(root, []string{"--dup", "x"}) })
}

func TestStartFor_APersistentFlagMayComeBeforeItsSubcommand(t *testing.T) {
	t.Parallel()

	root := &pluginv1.Command{Name: "noddy", Commands: []*pluginv1.Command{{
		Name:  "tools",
		Flags: []*pluginv1.Flag{{Name: "verbose", Shorthand: "v", Type: pluginv1.Flag_TYPE_BOOL, Persistent: true}, {Name: "level", Type: pluginv1.Flag_TYPE_INT, Persistent: true}},
		Commands: []*pluginv1.Command{{
			Name: "deep", Aliases: []string{"d"}, Runnable: true, Args: &pluginv1.Args{Max: 1},
		}},
	}}}

	start, err := startFor(root, []string{"tools", "-v", "--level", "2", "d", "deeper"})
	require.NoError(t, err)

	assert.Equal(t, []string{"tools", "deep"}, start.GetCommand())
	assert.Equal(t, []string{"deeper"}, start.GetArgs())
	assert.Len(t, start.GetFlags(), 2)
}

func TestStartFor_NamesTheCommandAGroupDoesNotHave(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		args []string
		says string
	}{
		"nothing given":           {nil, "noddy needs a command"},
		"a flag alone":            {[]string{"--verbose"}, "noddy needs a command"},
		"an unknown command":      {[]string{"nope"}, `noddy has no command "nope"`},
		"an unknown one, flagged": {[]string{"--verbose", "nope", "more"}, `noddy has no command "nope"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := startFor(invocationTree(), tc.args)
			require.ErrorIs(t, err, ErrPluginUsage)
			require.ErrorContains(t, err, tc.says)
		})
	}
}
