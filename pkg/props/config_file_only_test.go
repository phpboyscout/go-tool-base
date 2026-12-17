package props_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestValidateConfigSpec_FileOnlyPatterns(t *testing.T) {
	t.Parallel()

	for _, pattern := range []string{"update.**", "update.require_signature", "a.*.c", "**", "*"} {
		require.NoError(t, props.ValidateConfigSpec(props.ConfigSpec{FileOnly: []string{pattern}}), pattern)
	}

	for _, pattern := range []string{"", ".", "a..b", ".a", "a.", "a.**.b", "**.a", "a.**.**",
		"update.require_*", "up*date.channel", "a.***", " update.**", "update. channel", "update.channel ", "a\tb"} {
		err := props.ValidateConfigSpec(props.ConfigSpec{FileOnly: []string{pattern}})
		require.ErrorIs(t, err, props.ErrConfigFileOnly, "%q", pattern)
		assert.Contains(t, err.Error(), strconv.Quote(pattern))
	}
}

func TestConfigSpec_EnvDenials_CoverEverySectionAbove(t *testing.T) {
	t.Parallel()

	cases := map[string][]string{
		"update.**":                {"update.**", "update"},
		"update.require_signature": {"update.require_signature", "update"},
		"a.b.c":                    {"a.b.c", "a", "a.b"},
		"a.*.c":                    {"a.*.c", "a", "a.*"},
		"**":                       {"**"},
	}

	for pattern, want := range cases {
		got := props.ConfigSpec{FileOnly: []string{pattern}}.EnvDenials()
		assert.ElementsMatch(t, want, got, pattern)
	}
}

func TestConfigSpec_EnvDenials_SharedSectionsAppearOnce(t *testing.T) {
	t.Parallel()

	got := props.ConfigSpec{FileOnly: []string{"update.require_signature", "update.require_checksum"}}.EnvDenials()

	assert.ElementsMatch(t, []string{"update.require_signature", "update.require_checksum", "update"}, got)
}

func TestConfigSpec_EnvDenials_NoneDeclared(t *testing.T) {
	t.Parallel()

	assert.Empty(t, props.ConfigSpec{}.EnvDenials())
}

func TestProps_LookupByNameEnv_IgnoresAVariableWhoseKeyIsFileOnly(t *testing.T) {
	t.Setenv("TELEMETRY_ENABLED", "true")
	t.Setenv("TELEMETRY_LOCAL", "true")

	p := &props.Props{Tool: props.Tool{Config: props.ConfigSpec{FileOnly: []string{"telemetry.enabled"}}}}

	_, ok := p.LookupByNameEnv("TELEMETRY_ENABLED", "telemetry.enabled")
	assert.False(t, ok)

	val, ok := p.LookupByNameEnv("TELEMETRY_LOCAL", "telemetry.local_only")
	assert.True(t, ok)
	assert.Equal(t, "true", val)
}

func TestProps_LookupByNameEnv_ReadsEveryVariableWithNothingFileOnly(t *testing.T) {
	t.Setenv("TELEMETRY_ENABLED", "false")

	var nilProps *props.Props

	for _, p := range []*props.Props{{}, nilProps} {
		val, ok := p.LookupByNameEnv("TELEMETRY_ENABLED", "telemetry.enabled")
		assert.True(t, ok)
		assert.Equal(t, "false", val)
	}
}

func TestConfigSpec_IsFileOnly(t *testing.T) {
	t.Parallel()

	spec := props.ConfigSpec{FileOnly: []string{"telemetry.**", "ai.provider"}}

	assert.True(t, spec.IsFileOnly("telemetry.local_only"))
	assert.True(t, spec.IsFileOnly("ai.provider"))
	assert.False(t, spec.IsFileOnly("ai.model"))
	assert.False(t, props.ConfigSpec{}.IsFileOnly("ai.provider"))
}
