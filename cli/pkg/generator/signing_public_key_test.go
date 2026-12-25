package generator

import (
	"context"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnableSigning_WarnsWhenThePublicKeyIsNotEmbedded(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		publicKey, keySource string
		warns                bool
	}{
		"outside the embedded keys":        {publicKey: "release.asc", warns: true},
		"with the keys that never sign":    {publicKey: "internal/trustkeys/authority/release.asc", warns: true},
		"with the embedded keys":           {publicKey: "./internal/trustkeys/keys/release.asc"},
		"in a folder of the embedded keys": {publicKey: "internal/trustkeys/keys/2027/release.asc"},
		"beside the embedded keys":         {publicKey: "internal/trustkeys/keys-old/release.asc", warns: true},
		"no key named":                     {},
		"a tool that reads WKD keys only":  {publicKey: "release.asc", keySource: "external"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			signing := releaseSigning
			signing.PublicKey, signing.KeySource = tt.publicKey, tt.keySource

			g, _, buf := newSignedProject(t, signingSkeletonConfig("/work", releaseSigning), func(afero.Fs) {})
			buf.Reset()

			require.NoError(t, g.EnableSigning(context.Background(), signing))
			assert.Equal(t, tt.warns, buf.Contains("Put a copy of this key there"))
		})
	}
}
