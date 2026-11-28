package generator

import (
	"bytes"
	"context"
	"regexp"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

var requiredSignatureLine = regexp.MustCompile(`(?m)^\s*RequireSignature:\s+props\.BoolPtr\(true\),\n`)

// A kept root that would ship a weaker posture than the manifest asks for is
// refused on every route, before anything is written (spec 0225 D4).
func TestKeptRoot_RefusesAWeakerSigningPosture(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	weakenings := map[string]func(string) string{
		"the field left out": func(root string) string {
			return requiredSignatureLine.ReplaceAllString(root, "")
		},
		"the field set false": func(root string) string {
			return requiredSignatureLine.ReplaceAllString(root, "\t\t\tRequireSignature: props.BoolPtr(false),\n")
		},
		"the field named only in a comment": func(root string) string {
			return requiredSignatureLine.ReplaceAllString(root, "\t\t\t// RequireSignature: props.BoolPtr(true),\n")
		},
	}

	routes := map[string]func(*Generator) error{
		"regenerate": func(g *Generator) error { return g.RegenerateProject(context.Background()) },
		"enable signing": func(g *Generator) error {
			return g.EnableSigning(context.Background(), ManifestSigning{RequireSignature: true})
		},
		"set require_signature": func(g *Generator) error {
			return g.SetSetting(context.Background(), "signing.require_signature", []string{"true"})
		},
		"set another setting": func(g *Generator) error {
			return g.SetSetting(context.Background(), "config.key_case", []string{"exact"})
		},
	}

	for _, rule := range []string{signingRootPath, signingRootPath + " sealed"} {
		for weakening, weaken := range weakenings {
			for route, run := range routes {
				t.Run(rule+"/"+weakening+"/"+route, func(t *testing.T) {
					g, fs := requiredSignatureProject(t)
					keepRoot(t, g, fs, rule, weaken)

					before := snapshotTree(t, fs)

					err := run(g)
					require.ErrorIs(t, err, ErrSigningPostureNotKept)
					require.ErrorContains(t, err, "RequireSignature: props.BoolPtr(true)")
					assert.Equal(t, before, snapshotTree(t, fs), "nothing was written")
				})
			}
		}
	}
}

func TestKeptRoot_CarryingThePostureRegeneratesAndDropsAnOldSigningGo(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, fs := requiredSignatureProject(t)
	writeOldSigningGo(t, fs)
	keepRoot(t, g, fs, signingRootPath, func(root string) string { return root })

	regenerateAgain(t, g)

	exists, _ := afero.Exists(fs, "/work/"+signingGoPath)
	assert.False(t, exists, "regenerate removes the old signing.go")
}

func TestRegenerate_MovesAnOldSigningGoIntoTheRoot(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, fs := requiredSignatureProject(t)
	writeOldSigningGo(t, fs)

	regenerateAgain(t, g)

	exists, _ := afero.Exists(fs, "/work/"+signingGoPath)
	assert.False(t, exists, "regenerate removes the old signing.go")

	root, err := afero.ReadFile(fs, "/work/"+signingRootPath)
	require.NoError(t, err)
	assert.Regexp(t, requiredSignatureLine, string(root))
}

func TestKeptRoot_IsNotCheckedWhenSigningIsOff(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, fs := requiredSignatureProject(t)
	keepRoot(t, g, fs, signingRootPath, func(root string) string {
		return requiredSignatureLine.ReplaceAllString(root, "")
	})

	m, err := g.loadManifest()
	require.NoError(t, err)

	m.Properties.Signing.Enabled = false
	require.NoError(t, g.refuseAKeptRootThatWeakensSigning(*m))
}

func TestRootSigningLiteral_WeakerThan(t *testing.T) {
	t.Parallel()

	yes, no := true, false
	embedded, both, email := "embedded", "both", "release@example.test"

	cases := map[string]struct {
		lit  rootSigningLiteral
		sg   ManifestSigning
		want []string
	}{
		"nothing asked":              {rootSigningLiteral{}, ManifestSigning{}, nil},
		"both is the default":        {rootSigningLiteral{keySource: &both}, ManifestSigning{}, nil},
		"every value carried":        {rootSigningLiteral{requireSignature: &yes, requireExternalCrosscheck: &yes, keySource: &embedded, externalKeyEmail: &email}, ManifestSigning{RequireSignature: true, RequireExternalCrosscheck: true, KeySource: embedded, ExternalKeyEmail: email}, nil},
		"cross-check off":            {rootSigningLiteral{requireExternalCrosscheck: &no}, ManifestSigning{RequireExternalCrosscheck: true}, []string{"RequireExternalCrosscheck: props.BoolPtr(true)"}},
		"another key source":         {rootSigningLiteral{keySource: &embedded}, ManifestSigning{}, []string{`KeySource: "both"`}},
		"a key source left out":      {rootSigningLiteral{}, ManifestSigning{KeySource: embedded}, []string{`KeySource: "embedded"`}},
		"another external key email": {rootSigningLiteral{externalKeyEmail: &email}, ManifestSigning{ExternalKeyEmail: "other@example.test"}, []string{`ExternalKeyEmail: "other@example.test"`}},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, tc.lit.weakerThan(tc.sg))
		})
	}
}

// A manifest rebuilt from source takes each signing value the root states, and
// the provenance value for one it leaves out (spec 0225 D4).
func TestRecoverNonLiteralProperties_SigningFromTheRootAndTheProvenance(t *testing.T) {
	t.Parallel()

	recorded := ManifestSigning{Enabled: true, RequireSignature: true, KeySource: "embedded", ExternalKeyEmail: "release@example.test"}

	cases := map[string]struct {
		root  templates.SkeletonRootData
		want  ManifestSigning
		warns bool
	}{
		"a root without the fields keeps the provenance": {
			root: templates.SkeletonRootData{},
			want: recorded,
		},
		"a root that agrees": {
			root: templates.SkeletonRootData{SigningEnabled: true, RequireSignature: true, KeySource: "embedded", ExternalKeyEmail: "release@example.test"},
			want: recorded,
		},
		"a root that differs wins, with a warning": {
			root:  templates.SkeletonRootData{SigningEnabled: true, RequireSignature: true, KeySource: "external", ExternalKeyEmail: "release@example.test"},
			want:  ManifestSigning{Enabled: true, RequireSignature: true, KeySource: "external", ExternalKeyEmail: "release@example.test"},
			warns: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			buf := logger.NewBuffer()
			g := New(&props.Props{FS: fs, Logger: buf}, &Config{Path: "/proj"})

			require.NoError(t, g.writeProvenanceFile(g.config.Path, &Manifest{Properties: ManifestProperties{Signing: recorded}}))

			tc.root.Name = "tool"

			var root bytes.Buffer
			require.NoError(t, templates.SkeletonRoot(tc.root).Render(&root))
			require.NoError(t, afero.WriteFile(fs, "/proj/"+rootCommandRelPath, root.Bytes(), 0o644))

			var got ManifestProperties
			g.recoverNonLiteralProperties(&got)

			assert.Equal(t, tc.want, got.Signing)
			assert.Equal(t, tc.warns, buf.ContainsLevel(logger.WarnLevel, "differ from the provenance file"), "got: %v", buf.Messages())
		})
	}
}

// requiredSignatureProject is signingProject with a required signature, so its
// root carries RequireSignature.
func requiredSignatureProject(t *testing.T) (*Generator, afero.Fs) {
	t.Helper()

	g, fs := unsignedProject(t)
	require.NoError(t, g.EnableSigning(context.Background(), ManifestSigning{RequireSignature: true}))

	root, err := afero.ReadFile(fs, "/work/"+signingRootPath)
	require.NoError(t, err)
	require.Regexp(t, requiredSignatureLine, string(root), "the fixture's root requires a signature")

	return g, fs
}

func keepRoot(t *testing.T, g *Generator, fs afero.Fs, rule string, edit func(string) string) {
	t.Helper()

	path := "/work/" + signingRootPath

	root, err := afero.ReadFile(fs, path)
	require.NoError(t, err)
	require.NoError(t, afero.WriteFile(fs, path, []byte(edit(string(root))), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(rule+"\n"), 0o644))

	g.rules = nil
	g.conflicts.reset()
}

func TestReadRootSigningLiteral_ReadsOnlyNewCmdRootAndLiteralBools(t *testing.T) {
	t.Parallel()

	src := []byte(`package root

var other = props.Tool{Signing: props.SigningConfig{KeySource: "external"}}

func NewCmdRoot(flag bool) {
	tool := props.Tool{Signing: props.SigningConfig{
		EmbeddedKeys:     trustkeys.Keys(),
		RequireSignature: props.BoolPtr(flag),
		RequireChecksum:  props.BoolPtr(true),
	}}
	_ = tool
}
`)

	lit := readRootSigningLiteral(src)

	assert.Nil(t, lit.keySource, "a Signing literal outside NewCmdRoot is not the root's")
	assert.Nil(t, lit.requireSignature, "a non-literal argument states nothing")
	assert.True(t, lit.embedsKeys)
	require.NotNil(t, lit.requireChecksum)
	assert.True(t, *lit.requireChecksum)
}
