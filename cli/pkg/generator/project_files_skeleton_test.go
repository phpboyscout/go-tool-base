package generator

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// A framework file records no hash, so only a rule keeps one (spec 0234 D3).
func TestProjectFiles_FrameworkFiles(t *testing.T) {
	t.Parallel()

	const rel = "cmd/tool/chat.go"

	for name, tt := range map[string]struct {
		rule, before, rendered, cleaned string
		reported                        bool
	}{
		"missing":         {rendered: incoming},
		"the same":        {before: incoming, rendered: incoming},
		"different":       {before: authorEdit, rendered: incoming, reported: true},
		"plain":           {rule: rel, before: authorEdit, rendered: authorEdit, cleaned: authorEdit},
		"plain, missing":  {rule: rel},
		"sealed":          {rule: rel + " sealed", before: authorEdit, rendered: authorEdit, cleaned: authorEdit},
		"sealed, missing": {rule: rel + " sealed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			setup := func() (*Generator, afero.Fs, string) {
				fs := afero.NewMemMapFs()
				path := filepath.Join(filesRoot, rel)

				if tt.rule != "" {
					writeRule(t, fs, tt.rule)
				}

				if tt.before != "" {
					require.NoError(t, afero.WriteFile(fs, path, []byte(tt.before), DefaultFileMode))
				}

				return New(&props.Props{FS: fs, Logger: logger.NewNoop()}, &Config{Path: filesRoot, Force: true}), fs, path
			}

			g, fs, path := setup()
			_, err := g.files().render(path, frameworkFile, []byte(incoming))
			require.NoError(t, err)
			assert.Equal(t, tt.rendered, contentOf(t, fs, path))
			assert.Equal(t, tt.reported, len(g.conflicts.replaced) == 1)

			g, fs, path = setup()
			require.NoError(t, g.files().cleanUpFramework(rel))
			assert.Equal(t, tt.cleaned, contentOf(t, fs, path))
		})
	}
}

// Turning the chat default off takes gtb's two files and the folders they leave
// empty, and nothing of the author's beside them. A staged run reads a deleted
// file from the project until it commits, so both filesystems are checked.
func TestSyncChatDefaultsBundle_RemovesOnlyItsOwnFiles(t *testing.T) {
	t.Parallel()

	const bundle = "/work/cmd/tool/chat"

	for name, tt := range map[string]struct {
		extra, rule    string
		staged         bool
		folder, config bool
	}{
		"alone":                     {},
		"alone, staged":             {staged: true},
		"beside the author's":       {extra: bundle + "/prompt.md", folder: true},
		"beside the author's, kept": {extra: bundle + "/prompt.md", staged: true, folder: true},
		"a rule covers it":          {rule: "cmd/tool/chat/**", folder: true, config: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			base := afero.NewMemMapFs()
			g := newFaultGenerator(base)
			require.NoError(t, g.syncChatDefaultsBundle("tool", ManifestChatDefault{Provider: "openai"}))

			if tt.extra != "" {
				require.NoError(t, afero.WriteFile(base, tt.extra, []byte("mine"), DefaultFileMode))
			}

			if tt.rule != "" {
				require.NoError(t, afero.WriteFile(base, "/work/.gtb/ignore", []byte(tt.rule+"\n"), DefaultFileMode))
				g.rules = nil
			}

			if tt.staged {
				staged := newStagedFS(base)
				g.props.FS = staged
				require.NoError(t, g.syncChatDefaultsBundle("tool", ManifestChatDefault{}))
				require.NoError(t, staged.materialise())
			} else {
				require.NoError(t, g.syncChatDefaultsBundle("tool", ManifestChatDefault{}))
			}

			folder, err := afero.DirExists(base, bundle)
			require.NoError(t, err)
			assert.Equal(t, tt.folder, folder)
			assert.Equal(t, tt.config, contentOf(t, base, bundle+"/assets/config.yaml") != "")

			if tt.extra != "" {
				assert.Equal(t, "mine", contentOf(t, base, tt.extra))
			}
		})
	}
}

// Every verb says when it replaced an edit in a framework file, and none counts
// the change it was asked to make as one (spec 0234 D3).
func TestVerbs_ReportOnlyAnEditToAFrameworkFile(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	const root = "/work/pkg/cmd/root/cmd.go"

	for name, verb := range map[string]func(*Generator) error{
		"enable signing": func(g *Generator) error {
			return g.EnableSigning(context.Background(), ManifestSigning{})
		},
		"enable a feature": func(g *Generator) error {
			_, err := g.ApplyFeatures(context.Background(), map[string]bool{"keychain": true, "docs": false})

			return err
		},
	} {
		for _, edited := range []bool{false, true} {
			t.Run(name+map[bool]string{true: ", edited"}[edited], func(t *testing.T) {
				g, fs, _ := newIssue13Project(t, "deny", "")

				m, err := g.loadManifest()
				require.NoError(t, err)

				m.Properties.ModulePath = "test-mod"
				require.NoError(t, g.writeManifest(m))
				require.NoError(t, g.RegenerateProject(context.Background()))

				before := contentOf(t, fs, root)
				if edited {
					require.NoError(t, afero.WriteFile(fs, root, []byte(before+"// hand edit\n"), DefaultFileMode))
				}

				buf := logger.NewBuffer()
				g.props.Logger = buf
				g.conflicts.reset()

				require.NoError(t, verb(g))
				assert.NotEqual(t, before, contentOf(t, fs, root), "the verb rewrote the root")
				assert.Equal(t, edited, buf.ContainsLevel(logger.WarnLevel, "rewrote a framework file"), "got: %v", buf.Messages())
			})
		}
	}
}

// A replacing template's own file is recorded like any other, so the next run
// must not take it for one of the skeleton's left behind.
func TestReplacingTemplate_UpdatesItsOwnFile(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	const (
		ci       = "/project/.gitlab-ci.yml"
		renovate = "/project/renovate.json5"
	)

	setup := func(t *testing.T) (afero.Fs, *props.Props) {
		t.Helper()

		fs := afero.NewMemMapFs()
		p := &props.Props{FS: fs, Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}

		require.NoError(t, New(p, &Config{Path: "/project"}).GenerateSkeleton(context.Background(),
			SkeletonConfig{Name: "mytool", Repo: "acme/mytool", Host: "gitlab.com", Path: "/project"}))
		require.NotEmpty(t, contentOf(t, fs, renovate))

		writeLocalSource(t, fs, "/tmpl", map[string]string{
			"gtb-template.yaml": "contract: 1\nreplaces:\n  - gitlab-ci\n",
			".gitlab-ci.yml":    "# first",
		})

		return fs, p
	}

	add := func(t *testing.T, p *props.Props) {
		t.Helper()
		require.NoError(t, New(p, &Config{Path: "/project", Overwrite: "deny"}).AddTemplateSource(
			context.Background(), TemplateSource{Type: TemplateSourceLocal, Location: "/tmpl", Name: "acme"}))
	}

	t.Run("a new version of the template's file is written", func(t *testing.T) {
		fs, p := setup(t)
		add(t, p)
		require.Equal(t, "# first", contentOf(t, fs, ci))
		assert.Empty(t, contentOf(t, fs, renovate), "the file it replaces goes")

		writeLocalSource(t, fs, "/tmpl", map[string]string{".gitlab-ci.yml": "# second"})
		require.NoError(t, New(p, &Config{Path: "/project", Overwrite: "deny"}).RegenerateProject(context.Background()))
		assert.Equal(t, "# second", contentOf(t, fs, ci))
	})

	t.Run("an edited file the template replaces is kept", func(t *testing.T) {
		fs, p := setup(t)
		require.NoError(t, afero.WriteFile(fs, renovate, []byte("// mine"), DefaultFileMode))

		add(t, p)
		assert.Equal(t, "// mine", contentOf(t, fs, renovate))
	})
}

// Generating into a repository that already has rules follows them, whichever
// way the caller named the folder.
func TestGenerateSkeleton_FollowsTheRulesAlreadyThere(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/project/.gtb/ignore", []byte("cmd/mytool/main.go\ninternal/version/** sealed\n"), DefaultFileMode))
	require.NoError(t, afero.WriteFile(fs, "/project/cmd/mytool/main.go", []byte("package main // mine\n"), DefaultFileMode))

	cfg := &Config{}
	p := &props.Props{FS: fs, Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}
	require.NoError(t, New(p, cfg).GenerateSkeleton(context.Background(),
		SkeletonConfig{Name: "mytool", Repo: "acme/mytool", Host: "gitlab.com", Path: "/project"}))

	assert.Equal(t, "package main // mine\n", contentOf(t, fs, "/project/cmd/mytool/main.go"))
	assert.Empty(t, contentOf(t, fs, "/project/internal/version/version.go"))
	assert.Empty(t, cfg.Path, "the caller's config is not changed")
}
