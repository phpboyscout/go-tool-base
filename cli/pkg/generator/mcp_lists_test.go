package generator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCPListsFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		on, off      []string
		wantWithhold []string
		wantEnable   []string
		wantErr      error
	}{
		{name: "nothing turned on or off leaves both lists empty"},
		{
			name: "a default built-in turned on changes nothing",
			on:   []string{"version"},
		},
		{
			name:       "a built-in outside the default set goes on the enable list",
			on:         []string{"update", "doctor/report"},
			wantEnable: []string{"doctor/report", "update"},
		},
		{
			name:         "a default built-in turned off is withheld",
			off:          []string{"doctor"},
			wantWithhold: []string{"doctor"},
		},
		{
			name:       "a path gtb does not know is taken as an attached command",
			on:         []string{"vault/seal"},
			wantEnable: []string{"vault/seal"},
		},
		{
			name:    "a built-in of an unselected feature is refused",
			on:      []string{"telemetry/status"},
			wantErr: ErrMCPBuiltinFeatureOff,
		},
		{
			name:    "the plugin command is never turned on",
			on:      []string{"plugin/trust"},
			wantErr: ErrMCPKeptOff,
		},
		{
			name:    "a path beneath the plugin command is never turned on",
			on:      []string{"plugin/foo"},
			wantErr: ErrMCPKeptOff,
		},
		{
			name:    "a command under a path turned off cannot be turned on",
			on:      []string{"doctor/report"},
			off:     []string{"doctor"},
			wantErr: ErrMCPPathStillWithheld,
		},
		{
			name:    "a malformed path to turn on is refused",
			on:      []string{"Vault/../seal"},
			wantErr: ErrInvalidInput,
		},
		{
			name:    "a malformed path to turn off is refused",
			off:     []string{"doctor/"},
			wantErr: ErrInvalidInput,
		},
		{
			name:    "a path turned both on and off is refused",
			on:      []string{"update"},
			off:     []string{"update"},
			wantErr: ErrMCPPathOnAndOff,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			withhold, enable, err := MCPListsFor(nil, tc.on, tc.off)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tc.wantWithhold, withhold)
			assert.Equal(t, tc.wantEnable, enable)
		})
	}
}
