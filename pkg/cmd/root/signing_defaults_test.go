package root

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	signingdefaults "gitlab.com/phpboyscout/go/signing/verify" //nolint:staticcheck // the test sets an old variable to see it refused (spec 0225 D3)

	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func TestRefuseOldSigningDefaults(t *testing.T) {
	t.Parallel()

	untouched := oldSigningDefaults{keySource: "both"}

	cases := map[string]struct {
		old       oldSigningDefaults
		wantField string
	}{
		"a required signature":   {oldSigningDefaults{requireSignature: true, keySource: "both"}, "RequireSignature"},
		"another key source":     {oldSigningDefaults{keySource: "embedded"}, "KeySource"},
		"a required cross-check": {oldSigningDefaults{requireExternalCrosscheck: true, keySource: "both"}, "RequireExternalCrosscheck"},
		"an external key email":  {oldSigningDefaults{externalKeyEmail: "release@example.test", keySource: "both"}, "ExternalKeyEmail"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := refuseOldSigningDefaults(tc.old)
			require.ErrorIs(t, err, ErrOldSigningDefault)
			assert.Contains(t, err.Error(), "Default"+tc.wantField)
			assert.Contains(t, err.Error(), "props.Tool.Signing."+tc.wantField)
		})
	}

	t.Run("untouched variables pass", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, refuseOldSigningDefaults(untouched))
	})
}

// The real variables are process-wide, so this test can't run in parallel.
// Go runs every sequential test before it resumes the parallel ones.
func TestExecute_RefusesAToolThatSetsAnOldSigningDefault(t *testing.T) {
	setOldRequireSignature(t, true)

	props, spy := newSignalTestProps()

	ran := false
	cmd := &cobra.Command{
		Use: "tool",
		RunE: func(_ *cobra.Command, _ []string) error {
			ran = true

			return nil
		},
	}
	cmd.SetArgs([]string{"--help"})

	runExecute(t, setup.Wrap("", cmd), props, executeOptions{exitProcess: spy.exit})

	assert.False(t, ran)
	require.Len(t, spy.codes, 1)
	assert.NotZero(t, spy.codes[0])
}

func setOldRequireSignature(t *testing.T, v bool) {
	t.Helper()

	old := signingdefaults.DefaultRequireSignature
	signingdefaults.DefaultRequireSignature = v

	t.Cleanup(func() { signingdefaults.DefaultRequireSignature = old })
}
