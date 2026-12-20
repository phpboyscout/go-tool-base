package props_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestValidateConfigSpec_NotFromProjectPatterns(t *testing.T) {
	t.Parallel()

	for _, pattern := range []string{"accounts.**", "accounts.github.token", "a.*.c", "**", "*"} {
		require.NoError(t, props.ValidateConfigSpec(props.ConfigSpec{NotFromProject: []string{pattern}}), pattern)
	}

	for _, pattern := range []string{"", "a..b", "a.**.b", "acc*", " accounts.**"} {
		err := props.ValidateConfigSpec(props.ConfigSpec{NotFromProject: []string{pattern}})
		require.ErrorIs(t, err, props.ErrConfigNotFromProject, "%q", pattern)
		require.NotErrorIs(t, err, props.ErrConfigFileOnly, "%q", pattern)
		assert.Contains(t, err.Error(), strconv.Quote(pattern))
	}
}

func TestConfigSpec_IsNotFromProject(t *testing.T) {
	t.Parallel()

	spec := props.ConfigSpec{NotFromProject: []string{"accounts.**", "a.*.c"}}

	for _, key := range []string{"accounts.github", "accounts.github.token", "Accounts.GitHub.Token", "a.b.c", "A.x.C", "a.b.c.d"} {
		assert.True(t, spec.IsNotFromProject(key), key)
	}

	for _, key := range []string{"accounts", "account.github", "a.b", "a.c.b", "log.level"} {
		assert.False(t, spec.IsNotFromProject(key), key)
	}

	assert.False(t, props.ConfigSpec{}.IsNotFromProject("accounts.github"))
	assert.True(t, props.ConfigSpec{NotFromProject: []string{"accounts.*"}}.IsNotFromProject("accounts.github.token"),
		"a key below a covered section is covered, as a load drops the whole section")
}

func TestConfigSpec_IsAboveNotFromProject(t *testing.T) {
	t.Parallel()

	spec := props.ConfigSpec{NotFromProject: []string{"accounts.**", "a.*.c", "**"}}

	for _, key := range []string{"accounts", "ACCOUNTS", "a", "a.b", "a.anything"} {
		assert.True(t, spec.IsAboveNotFromProject(key), key)
	}

	for _, key := range []string{"accounts.github", "a.b.c", "b"} {
		assert.False(t, spec.IsAboveNotFromProject(key), key)
	}

	assert.False(t, props.ConfigSpec{NotFromProject: []string{"x.y"}}.IsAboveNotFromProject("x.y"))
}

func TestDeniesFromProject(t *testing.T) {
	t.Parallel()

	spec := props.ConfigSpec{NotFromProject: []string{"accounts.*.token"}}

	assert.True(t, spec.DeniesFromProject("accounts.github.token", "x"), "a covered key")
	assert.True(t, spec.DeniesFromProject("accounts", "none"), "a scalar above a pattern")
	assert.False(t, spec.DeniesFromProject("accounts", map[string]any{}), "a map above a pattern is walked, not dropped")
	assert.False(t, spec.DeniesFromProject("accounts.github", map[any]any{}))
	assert.False(t, spec.DeniesFromProject("log.level", "debug"))
}
