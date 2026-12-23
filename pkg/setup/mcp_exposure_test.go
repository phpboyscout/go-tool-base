package setup

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptrBool(b bool) *bool { return &b }

func TestMCPExposureFromBool(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   *bool
		want MCPExposure
	}{
		{"nil is inherit", nil, MCPExposureInherit},
		{"true is exposed", ptrBool(true), MCPExposureExposed},
		{"false is excluded", ptrBool(false), MCPExposureExcluded},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, MCPExposureFromBool(tc.in))
		})
	}
}

func TestExcludeFromMCP_RecordsTheDecision(t *testing.T) {
	t.Parallel()

	raw := &cobra.Command{Use: "post", Annotations: map[string]string{FeatureAnnotation: "post"}}
	got := ExcludeFromMCP(&Command{Command: raw})

	assert.Same(t, raw, got.Command, "helper returns the same command for chaining")
	assert.Equal(t, "post", raw.Annotations[FeatureAnnotation], "must not clobber other annotations")
	assert.Equal(t, MCPExposureExcluded, MCPExposureOf(raw))
	assert.False(t, IsExposedToMCP(raw))
	assert.False(t, IsMCPExposureContradicted(raw))
}

func TestMCPExposure_AnExclusionWinsOnTheSameCommand(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		calls        []func(*Command) *Command
		exposed      bool
		contradicted bool
	}{
		"excluded then included":        {calls: []func(*Command) *Command{ExcludeFromMCP, IncludeInMCP}, contradicted: true},
		"included then excluded":        {calls: []func(*Command) *Command{IncludeInMCP, ExcludeFromMCP}, contradicted: true},
		"a default then excluded":       {calls: []func(*Command) *Command{IncludeInMCPByDefault, ExcludeFromMCP}},
		"excluded then a default":       {calls: []func(*Command) *Command{ExcludeFromMCP, IncludeInMCPByDefault}},
		"a default then included":       {calls: []func(*Command) *Command{IncludeInMCPByDefault, IncludeInMCP}, exposed: true},
		"a default":                     {calls: []func(*Command) *Command{IncludeInMCPByDefault}, exposed: true},
		"excluded twice is no conflict": {calls: []func(*Command) *Command{ExcludeFromMCP, ExcludeFromMCP}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cmd := &Command{Command: &cobra.Command{Use: "post"}}
			for _, call := range tc.calls {
				call(cmd)
			}

			assert.Equal(t, tc.exposed, IsExposedToMCP(cmd.Command))
			assert.Equal(t, tc.contradicted, IsMCPExposureContradicted(cmd.Command))
		})
	}
}

func TestIsExposedToMCP_AnExclusionBeatsTheDefaultsBeneathIt(t *testing.T) {
	t.Parallel()

	config := ExcludeFromMCP(&Command{Command: &cobra.Command{Use: "config"}}).Command
	group := &cobra.Command{Use: "group"}
	get := IncludeInMCPByDefault(&Command{Command: &cobra.Command{Use: "get"}}).Command
	list := IncludeInMCPByDefault(&Command{Command: &cobra.Command{Use: "list"}}).Command
	show := IncludeInMCP(&Command{Command: &cobra.Command{Use: "show"}}).Command
	both := IncludeInMCP(IncludeInMCPByDefault(&Command{Command: &cobra.Command{Use: "both"}})).Command
	redefaulted := IncludeInMCPByDefault(IncludeInMCP(&Command{Command: &cobra.Command{Use: "redefaulted"}})).Command

	config.AddCommand(get, group, show, both, redefaulted)
	group.AddCommand(list)

	assert.False(t, IsExposedToMCP(get))
	assert.False(t, IsExposedToMCP(list), "at any depth")
	assert.True(t, IsExposedToMCP(show), "the author's own enable is the nearer decision")
	assert.True(t, IsExposedToMCP(both), "the author's enable replaces the default")
	assert.True(t, IsExposedToMCP(redefaulted), "a default never replaces the author's enable")
}

func TestIncludeInMCP_StampsExposed(t *testing.T) {
	t.Parallel()

	raw := &cobra.Command{Use: "status"}
	require.Nil(t, raw.Annotations)

	got := IncludeInMCP(&Command{Command: raw})

	assert.Equal(t, mcpExposureValueExposed, raw.Annotations[MCPExposureAnnotation])
	assert.Same(t, raw, got.Command)
	assert.Equal(t, MCPExposureExposed, MCPExposureOf(raw))
}

func TestIncludeInMCP_PreservesExistingAnnotations(t *testing.T) {
	t.Parallel()

	raw := &cobra.Command{Use: "post", Annotations: map[string]string{FeatureAnnotation: "post"}}

	IncludeInMCP(&Command{Command: raw})

	assert.Equal(t, "post", raw.Annotations[FeatureAnnotation], "must not clobber other annotations")
	assert.Equal(t, mcpExposureValueExposed, raw.Annotations[MCPExposureAnnotation])
}

func TestExposureHelpers_NilSafe(t *testing.T) {
	t.Parallel()

	assert.NotPanics(t, func() { ExcludeFromMCP(nil) })
	assert.NotPanics(t, func() { IncludeInMCP(nil) })
	assert.NotPanics(t, func() { IncludeInMCPByDefault(nil) })
	assert.False(t, IsExposedToMCP(nil))
	assert.False(t, IsMCPExposureContradicted(nil))
	assert.NotPanics(t, func() { IncludeInMCP(&Command{Command: nil}) })
}

func TestMCPExposureOf(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cmd  func() *cobra.Command
		want MCPExposure
	}{
		{
			name: "enabled",
			cmd:  func() *cobra.Command { return IncludeInMCP(&Command{Command: &cobra.Command{Use: "a"}}).Command },
			want: MCPExposureExposed,
		},
		{
			name: "no annotation",
			cmd:  func() *cobra.Command { return &cobra.Command{Use: "a"} },
			want: MCPExposureInherit,
		},
		{
			name: "excluded",
			cmd:  func() *cobra.Command { return ExcludeFromMCP(&Command{Command: &cobra.Command{Use: "a"}}).Command },
			want: MCPExposureExcluded,
		},
		{
			name: "nil command",
			cmd:  func() *cobra.Command { return nil },
			want: MCPExposureInherit,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, MCPExposureOf(tc.cmd()))
		})
	}
}

// TestIsExposedToMCP_NothingIsInherited is spec 0232 D1: an enable covers its
// own command and nothing beneath it, and no command is on by default.
func TestIsExposedToMCP_NothingIsInherited(t *testing.T) {
	t.Parallel()

	root := &cobra.Command{Use: "root"}
	deploy := IncludeInMCP(&Command{Command: &cobra.Command{Use: "deploy"}}).Command
	status := &cobra.Command{Use: "status"}
	watch := IncludeInMCP(&Command{Command: &cobra.Command{Use: "watch"}}).Command

	root.AddCommand(deploy)
	deploy.AddCommand(status)
	status.AddCommand(watch)

	assert.False(t, IsExposedToMCP(root), "no decision is off")
	assert.True(t, IsExposedToMCP(deploy))
	assert.False(t, IsExposedToMCP(status), "an enabled parent enables no child")
	assert.True(t, IsExposedToMCP(watch), "a child is enabled under a parent that is off")
	assert.False(t, IsExposedToMCP(nil))
}

func TestIsGroup_RecognisesGroupRunEOnly(t *testing.T) {
	t.Parallel()

	assert.True(t, IsGroup(&cobra.Command{Use: "config", RunE: GroupRunE}))
	assert.False(t, IsGroup(&cobra.Command{Use: "get", RunE: func(*cobra.Command, []string) error { return nil }}))
	assert.False(t, IsGroup(&cobra.Command{Use: "run", Run: func(*cobra.Command, []string) {}}))
	assert.False(t, IsGroup(nil))

	// A wrapped RunE no longer points at GroupRunE; the stamp keeps the answer.
	wrapped := &cobra.Command{Use: "config", RunE: GroupRunE}
	markGroup(wrapped)
	wrapped.RunE = func(*cobra.Command, []string) error { return nil }
	assert.True(t, IsGroup(wrapped))
}

func TestKeepOffMCP_CoversTheCommandAndItsSubtree(t *testing.T) {
	t.Parallel()

	root := &cobra.Command{Use: "tool"}
	group := &cobra.Command{Use: "plugin"}
	child := &cobra.Command{Use: "trust", Run: func(*cobra.Command, []string) {}}
	sibling := &cobra.Command{Use: "version", Run: func(*cobra.Command, []string) {}}

	group.AddCommand(child)
	root.AddCommand(group, sibling)

	assert.Same(t, group, KeepOffMCP(group))

	assert.True(t, IsKeptOffMCP(group))
	assert.True(t, IsKeptOffMCP(child))
	assert.False(t, IsKeptOffMCP(sibling))
	assert.False(t, IsKeptOffMCP(root))
}

func TestKeepOffMCP_BeatsTheCommandsOwnEnable(t *testing.T) {
	t.Parallel()

	cmd := IncludeInMCP(&Command{Command: &cobra.Command{Use: "deploy", Annotations: map[string]string{"keep": "me"}}})
	KeepOffMCP(cmd.Command)

	assert.True(t, IsKeptOffMCP(cmd.Command))
	assert.Equal(t, "me", cmd.Annotations["keep"])
}

func TestKeepOffMCP_NilSafe(t *testing.T) {
	t.Parallel()

	assert.Nil(t, KeepOffMCP(nil))
	assert.False(t, IsKeptOffMCP(nil))
}
