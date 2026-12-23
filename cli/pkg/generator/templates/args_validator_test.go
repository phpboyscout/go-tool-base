package templates

import (
	"bytes"
	"testing"

	"github.com/dave/jennifer/jen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateArgsField(t *testing.T) {
	t.Parallel()

	for args, want := range map[string]string{
		"NoArgs":           "cobra.NoArgs",
		"ArbitraryArgs":    "cobra.ArbitraryArgs",
		"OnlyValidArgs":    "cobra.OnlyValidArgs",
		"ExactArgs(1)":     "cobra.ExactArgs(1)",
		"MinimumNArgs(0)":  "cobra.MinimumNArgs(0)",
		"MaximumNArgs(12)": "cobra.MaximumNArgs(12)",
		"RangeArgs(1,2)":   "cobra.RangeArgs(1, 2)",
		"RangeArgs( 1, 2)": "cobra.RangeArgs(1, 2)",
	} {
		field := generateArgsField(args)
		require.NotNil(t, field, args)

		file := jen.NewFile("x")
		file.Var().Id("_").Op("=").Qual("github.com/spf13/cobra", "Command").Values(field)

		var out bytes.Buffer
		require.NoError(t, file.Render(&out), args)
		assert.Contains(t, out.String(), "Args: "+want+"}", args)
	}
}

func TestParseArgsValidator_RefusesEverythingElse(t *testing.T) {
	t.Parallel()

	for _, args := range []string{
		"", "exactly one", "ExactArgs", "ExactArgs()", "ExactArgs(n)", "ExactArgs(-1)", "ExactArgs(1, 2)",
		"ExactArgs(1000)", "ExactArgs(1", "ExactArgs(1))", "NoArgs(1)", "NoArgs()", "RangeArgs(1)",
		"RangeArgs(3, 1)", "RangeArgs(1, 2, 3)", "MatchAll(ExactArgs(1))", "cobra.NoArgs", "noargs",
		"NoArgs,\nRun: nil", "NoArgs /* */", "ExactArgs(1)\nNoArgs",
	} {
		_, ok := ParseArgsValidator(args)
		assert.False(t, ok, "%q", args)
		assert.Nil(t, generateArgsField(args), "%q", args)
	}
}
