package steps_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A filter that leaves the suite skipped still reports ok (#352).
func TestFilters_EachTurnsTheSuiteOnByItself(t *testing.T) {
	const everything = ""

	want := map[string]string{
		"INT_TEST": everything, "INT_TEST_E2E": everything, "INT_TEST_E2E_TAGS": "@man",
		"INT_TEST_E2E_SMOKE": "@smoke", "INT_TEST_E2E_CONTROLS": "@controls", "INT_TEST_E2E_CLI": "@cli",
		"INT_TEST_E2E_CHAT": "@chat", "INT_TEST_E2E_GENERATOR": "@generator",
	}

	ran := func(t *testing.T, set string) bool {
		t.Helper()

		for name := range want {
			t.Setenv(name, "")
		}

		if set != "" {
			value := "1"
			if strings.HasSuffix(set, "_TAGS") {
				value = want[set]
			}

			t.Setenv(set, value)
		}

		reached := false

		t.Run("gate", func(t *testing.T) {
			skipUnlessRequested(t)

			reached = true
		})

		return reached
	}

	assert.False(t, ran(t, ""), "nothing was asked for")

	for name, expression := range want {
		assert.True(t, ran(t, name), name)
		assert.Equal(t, expression, buildTagExpression(), name)
	}
}
