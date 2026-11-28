package root

import (
	"testing"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	signingdefaults "gitlab.com/phpboyscout/go/signing/verify" //nolint:staticcheck // the test sets an old variable to see it refused (spec 0225 D3)

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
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

// oldSigningSetters set each real variable to a value the check refuses, and
// restore it when the test ends.
var oldSigningSetters = map[string]func(t *testing.T){
	"RequireSignature": func(t *testing.T) {
		setOld(t, &signingdefaults.DefaultRequireSignature, true)
	},
	"KeySource": func(t *testing.T) {
		setOld(t, &signingdefaults.DefaultKeySource, "embedded")
	},
	"RequireExternalCrosscheck": func(t *testing.T) {
		setOld(t, &signingdefaults.DefaultRequireExternalCrosscheck, true)
	},
	"ExternalKeyEmail": func(t *testing.T) {
		setOld(t, &signingdefaults.DefaultExternalKeyEmail, "release@example.test")
	},
}

// The real variables are process-wide, so these tests can't run in parallel.
// Go runs every sequential test before it resumes the parallel ones.
func TestExecute_RefusesAToolThatSetsAnOldSigningDefault(t *testing.T) {
	for field, set := range oldSigningSetters {
		t.Run(field, func(t *testing.T) {
			set(t)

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
		})
	}
}

// A tool's own tests run the root without Execute, so the pre-run refuses too.
func TestRootPreRun_RefusesAToolThatSetsAnOldSigningDefault(t *testing.T) {
	for field, set := range oldSigningSetters {
		t.Run(field, func(t *testing.T) {
			set(t)

			props := &p.Props{Logger: logger.NewBuffer(), FS: afero.NewMemMapFs(), Tool: p.Tool{Name: "tool"}}
			preRun := newRootPreRunE(props, nil, newRootState(), map[string]*pflag.Flag{})

			err := preRun(&cobra.Command{Use: "tool"}, nil)
			require.ErrorIs(t, err, ErrOldSigningDefault)
			assert.Contains(t, err.Error(), "Default"+field)
		})
	}
}

func setOld[T any](t *testing.T, v *T, to T) {
	t.Helper()

	old := *v
	*v = to

	t.Cleanup(func() { *v = old })
}

func TestCurrentOldSigningDefaults_UntouchedVariablesPass(t *testing.T) {
	require.NoError(t, refuseOldSigningDefaults(currentOldSigningDefaults()))
}
