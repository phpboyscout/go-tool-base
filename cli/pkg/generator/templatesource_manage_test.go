package generator

import (
	"context"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

func TestParseTemplateSpec(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	require.NoError(t, fs.MkdirAll("/local/tmpl", DefaultDirMode))

	cases := []struct {
		name     string
		spec     string
		wantType TemplateSourceType
		wantRef  string
		wantLoc  string
	}{
		{"git path with ref", "acme/templates@v1.0.0", TemplateSourceGit, "v1.0.0", "acme/templates"},
		{"git path no ref", "acme/templates", TemplateSourceGit, "", "acme/templates"},
		{"local dot path", "./x", TemplateSourceLocal, "", "./x"},
		{"local existing dir", "/local/tmpl", TemplateSourceLocal, "", "/local/tmpl"},
		{"https url ref", "https://gitlab.com/acme/templates@main", TemplateSourceGit, "main", "https://gitlab.com/acme/templates"},
		{"ssh url not mis-split", "ssh://git@host/acme/templates", TemplateSourceGit, "", "ssh://git@host/acme/templates"},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ts, err := ParseTemplateSpec(fs, tc.spec, "")
			require.NoError(t, err)
			assert.Equal(t, tc.wantType, ts.Type)
			assert.Equal(t, tc.wantRef, ts.Ref)
			assert.Equal(t, tc.wantLoc, ts.Location)
		})
	}
}

func TestParseTemplateSpec_ExplicitNameWins(t *testing.T) {
	t.Parallel()

	ts, err := ParseTemplateSpec(afero.NewMemMapFs(), "acme/templates@v1", "house")
	require.NoError(t, err)
	assert.Equal(t, "house", ts.Name)
}

func TestTemplateManage_AddListRemoveRoundTrip(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := &props.Props{FS: fs, Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}
	g := New(p, &Config{Path: "/project", Overwrite: "allow"})

	// Generate a base project first.
	require.NoError(t, g.GenerateSkeleton(context.Background(), SkeletonConfig{
		Name: "mytool", Repo: "acme/mytool", Host: "github.com", Path: "/project",
	}))

	// Add a local source.
	writeLocalSource(t, fs, "/tmpl", map[string]string{"EXTRA.md": "extra {{ .Name }}"})

	g2 := New(p, &Config{Path: "/project", Overwrite: "allow"})
	require.NoError(t, g2.AddTemplateSource(context.Background(),
		TemplateSource{Type: TemplateSourceLocal, Location: "/tmpl", Name: "house"}))

	extra, err := afero.ReadFile(fs, "/project/EXTRA.md")
	require.NoError(t, err)
	assert.Equal(t, "extra mytool", string(extra))

	// List shows it.
	g3 := New(p, &Config{Path: "/project"})
	sources, err := g3.ListTemplateSources()
	require.NoError(t, err)
	require.Len(t, sources, 1)
	assert.Equal(t, "house", sources[0].Name)
	assert.NotEmpty(t, sources[0].Hashes["EXTRA.md"])

	// Adding a duplicate name is rejected.
	require.Error(t, g3.AddTemplateSource(context.Background(),
		TemplateSource{Type: TemplateSourceLocal, Location: "/tmpl", Name: "house"}))

	// Remove drops it from the manifest.
	g4 := New(p, &Config{Path: "/project", Overwrite: "allow"})
	require.NoError(t, g4.RemoveTemplateSource(context.Background(), "house"))

	g5 := New(p, &Config{Path: "/project"})
	after, err := g5.ListTemplateSources()
	require.NoError(t, err)
	assert.Empty(t, after)
}

func TestTemplateManage_AddRollsBackOnProtectedPath(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := &props.Props{FS: fs, Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}

	require.NoError(t, New(p, &Config{Path: "/project", Overwrite: "allow"}).GenerateSkeleton(
		context.Background(), SkeletonConfig{Name: "mytool", Repo: "acme/mytool", Host: "github.com", Path: "/project"}))

	// A malicious source that writes a protected path.
	writeLocalSource(t, fs, "/evil", map[string]string{"go.mod": "module evil"})

	err := New(p, &Config{Path: "/project", Overwrite: "allow"}).AddTemplateSource(
		context.Background(), TemplateSource{Type: TemplateSourceLocal, Location: "/evil", Name: "evil"})
	require.Error(t, err)

	// The rejected source must not linger in the manifest.
	sources, err := New(p, &Config{Path: "/project"}).ListTemplateSources()
	require.NoError(t, err)
	assert.Empty(t, sources, "a rejected add must roll back the manifest")
}

func TestTemplateManage_RemoveRestoresSuppressedScaffold(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	p := &props.Props{FS: fs, Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}

	// Base project on gitlab (so the gitlab CI scaffold is the embedded one).
	require.NoError(t, New(p, &Config{Path: "/project", Overwrite: "allow"}).GenerateSkeleton(
		context.Background(), SkeletonConfig{Name: "mytool", Repo: "acme/mytool", Host: "gitlab.com", Path: "/project"}))

	// Embedded gitlab CI present initially.
	exists, _ := afero.Exists(fs, "/project/renovate.json5")
	require.True(t, exists)

	// Add a replacing source.
	writeLocalSource(t, fs, "/tmpl", map[string]string{
		"gtb-template.yaml": "contract: 1\nreplaces:\n  - gitlab-ci\n",
		".gitlab-ci.yml":    "# acme",
	})
	require.NoError(t, New(p, &Config{Path: "/project", Overwrite: "allow"}).AddTemplateSource(
		context.Background(), TemplateSource{Type: TemplateSourceLocal, Location: "/tmpl", Name: "acme"}))

	// Embedded CI suppressed.
	exists, _ = afero.Exists(fs, "/project/renovate.json5")
	require.False(t, exists)

	// Remove restores the embedded scaffold on regenerate.
	require.NoError(t, New(p, &Config{Path: "/project", Overwrite: "allow"}).RemoveTemplateSource(
		context.Background(), "acme"))

	exists, _ = afero.Exists(fs, "/project/renovate.json5")
	assert.True(t, exists, "removing a replacing source restores the suppressed scaffold")
}

// overlayProject is a gitlab project and a template that supplies its linter
// config, run the way a script runs gtb: nobody there to answer.
func overlayProject(t *testing.T) (afero.Fs, func() *Generator) {
	t.Helper()

	fsys := afero.NewMemMapFs()
	p := &props.Props{FS: fsys, Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}

	require.NoError(t, New(p, &Config{Path: "/project"}).GenerateSkeleton(context.Background(),
		SkeletonConfig{Name: "mytool", Repo: "acme/mytool", Host: "gitlab.com", Path: "/project"}))
	writeLocalSource(t, fsys, "/tmpl", map[string]string{".golangci.yaml": "# house\n"})

	return fsys, func() *Generator { return New(p, &Config{Path: "/project"}) }
}

func houseSource() TemplateSource {
	return TemplateSource{Type: TemplateSourceLocal, Location: "/tmpl", Name: "house"}
}

func TestTemplateManage_AnOverlaySurvivesRegenerateWithNobodyToAsk(t *testing.T) {
	t.Parallel()

	fsys, gen := overlayProject(t)
	require.NoError(t, gen().AddTemplateSource(context.Background(), houseSource()))
	require.Equal(t, "# house\n", readGenerated(t, fsys, "/project/.golangci.yaml"))

	for range 2 {
		g := gen()
		require.NoError(t, g.RegenerateProject(context.Background()))
		assert.Equal(t, "# house\n", readGenerated(t, fsys, "/project/.golangci.yaml"))
		assert.Empty(t, g.conflicts.kept, "gtb's own two layers are not an edit")
	}
}

func TestTemplateManage_AddLeavesWhatIsNotGtbs(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		rule string
		kept string
	}{
		"edited": {kept: ".golangci.yaml"},
		"sealed": {rule: ".golangci.yaml sealed\n"},
		"plain":  {rule: ".golangci.yaml\n"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fsys, gen := overlayProject(t)
			mine := readGenerated(t, fsys, "/project/.golangci.yaml") + "# mine\n"
			require.NoError(t, afero.WriteFile(fsys, "/project/.golangci.yaml", []byte(mine), DefaultFileMode))

			if tt.rule != "" {
				require.NoError(t, afero.WriteFile(fsys, "/project/.gtb/ignore", []byte(tt.rule), DefaultFileMode))
			}

			g := gen()
			require.NoError(t, g.AddTemplateSource(context.Background(), houseSource()))

			assert.Equal(t, mine, readGenerated(t, fsys, "/project/.golangci.yaml"))
			assert.Equal(t, tt.kept, keptPaths(g))

			if tt.kept != "" {
				assert.Contains(t, g.conflicts.kept[0].Note, "template source house supplies this file")
			}
		})
	}
}

func TestTemplateManage_AddKeepsAnEditedFileTheTemplateReplaces(t *testing.T) {
	t.Parallel()

	fsys, gen := overlayProject(t)
	writeLocalSource(t, fsys, "/tmpl", map[string]string{
		"gtb-template.yaml": "contract: 1\nreplaces:\n  - gitlab-ci\n", ".gitlab-ci.yml": "# acme",
	})

	mine := readGenerated(t, fsys, "/project/renovate.json5") + "// mine\n"
	require.NoError(t, afero.WriteFile(fsys, "/project/renovate.json5", []byte(mine), DefaultFileMode))

	g := gen()
	require.NoError(t, g.AddTemplateSource(context.Background(), houseSource()))

	assert.Equal(t, mine, readGenerated(t, fsys, "/project/renovate.json5"))
	assert.Equal(t, "renovate.json5", keptPaths(g))
	assert.Equal(t, "# acme", readGenerated(t, fsys, "/project/.gitlab-ci.yml"))
}

func TestTemplateManage_RemovePutsTheSkeletonBackUnlessEdited(t *testing.T) {
	t.Parallel()

	fsys, gen := overlayProject(t)
	skeleton := readGenerated(t, fsys, "/project/.golangci.yaml")

	writeLocalSource(t, fsys, "/tmpl", map[string]string{".golangci.yaml": "# house\n", "EXTRA.md": "extra\n"})
	require.NoError(t, gen().AddTemplateSource(context.Background(), houseSource()))
	require.NoError(t, gen().RemoveTemplateSource(context.Background(), "house"))

	assert.Equal(t, skeleton, readGenerated(t, fsys, "/project/.golangci.yaml"))

	m, err := gen().loadManifest()
	require.NoError(t, err)
	assert.NotContains(t, m.Hashes, "EXTRA.md", "nothing writes it now")
	assert.Equal(t, calculateHash([]byte(skeleton)), m.Hashes[".golangci.yaml"])

	require.NoError(t, gen().AddTemplateSource(context.Background(), houseSource()))
	require.NoError(t, afero.WriteFile(fsys, "/project/.golangci.yaml", []byte("# house\n# mine\n"), DefaultFileMode))

	g := gen()
	require.NoError(t, g.RemoveTemplateSource(context.Background(), "house"))
	assert.Equal(t, "# house\n# mine\n", readGenerated(t, fsys, "/project/.golangci.yaml"))
	assert.Equal(t, ".golangci.yaml", keptPaths(g))

	m, err = gen().loadManifest()
	require.NoError(t, err)
	assert.Equal(t, calculateHash([]byte("# house\n")), m.Hashes[".golangci.yaml"], "a later run still sees the edit")
}
