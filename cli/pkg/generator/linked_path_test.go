package generator

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func skipWithoutLinks(t *testing.T) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("creating a symbolic link needs a privilege on Windows")
	}
}

func TestProjectFiles_ChangeNothingThroughALink(t *testing.T) {
	t.Parallel()
	skipWithoutLinks(t)

	const kept = "kept\n"

	ops := map[string]func(projectFiles, string) error{
		"render": func(p projectFiles, path string) error {
			_, err := p.render(path, frameworkFile, []byte(incoming))

			return err
		},
		"render tracked": func(p projectFiles, path string) error {
			_, err := p.renderTracked(path, calculateHash([]byte(kept)), []byte(incoming))

			return err
		},
		"wire":               func(p projectFiles, path string) error { return p.wire(path, "test", []byte(incoming)) },
		"supply":             func(p projectFiles, path string) error { return p.supply(path, []byte(incoming)) },
		"clean up framework": func(p projectFiles, path string) error { return p.cleanUpFramework(p.g.relProjectPath(path)) },
		"clean up": func(p projectFiles, path string) error {
			_, err := p.cleanUp(path, calculateHash([]byte(kept)))

			return err
		},
		"move away": func(p projectFiles, path string) error {
			return p.move(fileMove{from: path, to: filepath.Join(p.g.config.Path, "moved")})
		},
		"move over": func(p projectFiles, path string) error {
			return p.move(fileMove{from: filepath.Join(p.g.config.Path, "own"), to: path, replace: true})
		},
		"remove command": func(p projectFiles, path string) error {
			return p.removeCommand(p.g.relProjectPath(path), nil)
		},
	}

	links := map[string]func(project, outside string) (link, target, path string){
		"the folder": func(project, outside string) (string, string, string) {
			return filepath.Join(project, "sub"), outside, filepath.Join(project, "sub", "file")
		},
		"the file": func(project, outside string) (string, string, string) {
			return filepath.Join(project, "file"), filepath.Join(outside, "file"), filepath.Join(project, "file")
		},
	}

	for opName, op := range ops {
		for linkName, layout := range links {
			for _, staged := range []bool{false, true} {
				t.Run(opName+", "+linkName+map[bool]string{false: ", direct", true: ", staged"}[staged], func(t *testing.T) {
					t.Parallel()

					project, outside := t.TempDir(), t.TempDir()
					link, target, path := layout(project, outside)

					require.NoError(t, os.WriteFile(filepath.Join(project, "own"), []byte("own\n"), 0o600))
					require.NoError(t, os.WriteFile(filepath.Join(outside, "file"), []byte(kept), 0o600))
					require.NoError(t, os.Symlink(target, link))

					fs := afero.NewOsFs()

					commit := func() error { return nil }
					if staged {
						layered := newStagedFS(fs)
						fs, commit = layered, layered.materialise
					}

					g := New(&props.Props{FS: fs, Logger: logger.NewNoop(), Config: emptyTestStore(t)},
						&Config{Path: project, Overwrite: OverwriteAllow, Force: true})

					require.ErrorIs(t, op(g.files(), path), ErrLinkedPath)
					require.NoError(t, commit())

					got, err := os.ReadFile(filepath.Join(outside, "file"))
					require.NoError(t, err)
					assert.Equal(t, kept, string(got))
				})
			}
		}
	}
}

func TestProjectFiles_WriteNothingThroughALinkedTemporaryFile(t *testing.T) {
	t.Parallel()
	skipWithoutLinks(t)

	for name, op := range map[string]func(projectFiles, string) error{
		"wire":   func(p projectFiles, path string) error { return p.wire(path, "test", []byte(incoming)) },
		"supply": func(p projectFiles, path string) error { return p.supply(path, []byte(incoming)) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			project, outside := t.TempDir(), filepath.Join(t.TempDir(), "file")
			path := filepath.Join(project, "wired.go")

			require.NoError(t, os.WriteFile(path, []byte("own\n"), 0o600))
			require.NoError(t, os.WriteFile(outside, []byte("kept\n"), 0o600))
			require.NoError(t, os.Symlink(outside, path+".tmp"))

			g := New(&props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Config: emptyTestStore(t)}, &Config{Path: project})
			require.ErrorIs(t, op(g.files(), path), ErrLinkedPath)

			for file, want := range map[string]string{path: "own\n", outside: "kept\n"} {
				got, err := os.ReadFile(file)
				require.NoError(t, err)
				assert.Equal(t, want, string(got))
			}
		})
	}
}

func TestProjectFiles_SupplyCreatesNoFolderThroughALink(t *testing.T) {
	t.Parallel()
	skipWithoutLinks(t)

	project, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(project, "link")))

	g := New(&props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Config: emptyTestStore(t)}, &Config{Path: project})
	require.ErrorIs(t, g.files().supply(filepath.Join(project, "link", "a", "b"), []byte(incoming)), ErrLinkedPath)
	assert.NoDirExists(t, filepath.Join(outside, "a"))
}

func TestProjectFiles_AnIgnoredLinkIsLeftAlone(t *testing.T) {
	t.Parallel()
	skipWithoutLinks(t)

	project, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(project, "sub")))
	require.NoError(t, os.Mkdir(filepath.Join(project, ".gtb"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(project, ".gtb", "ignore"), []byte("sub/**\n"), 0o600))

	g := New(&props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Config: emptyTestStore(t)}, &Config{Path: project})

	decision, err := g.files().render(filepath.Join(project, "sub", "file"), frameworkFile, []byte(incoming))
	require.NoError(t, err)
	assert.False(t, decision.Write())
	assert.NoFileExists(t, filepath.Join(outside, "file"))
}

func TestRegenerateProject_WritesNoTemplateFileThroughALink(t *testing.T) {
	t.Parallel()
	skipWithoutLinks(t)

	g, project, outside, logs := projectReplacingCI(t, "unused.txt")
	require.NoError(t, os.MkdirAll(filepath.Join(filepath.Dir(project), "set", "linked"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(project), "set", "linked", "new.txt"), []byte("x"), 0o600))
	require.NoError(t, os.Symlink(filepath.Dir(outside), filepath.Join(project, "linked")))

	require.NoError(t, g.RegenerateProject(context.Background()))
	assert.Contains(t, logs.String(), "a symbolic link is in the way: linked/new.txt")
	assert.NoFileExists(t, filepath.Join(filepath.Dir(outside), "new.txt"))
}

func TestGtbFolder_WritesNothingThroughALink(t *testing.T) {
	t.Parallel()
	skipWithoutLinks(t)

	fs := afero.NewOsFs()

	for name, write := range map[string]func(project string) error{
		"manifest": func(project string) error { return EncodeManifestFile(fs, ManifestPathFor(project), &Manifest{}) },
		"ignore":   func(project string) error { return ScaffoldIgnoreFile(fs, project) },
		"rule": func(project string) error {
			_, err := AppendIgnorePattern(fs, project, "justfile")

			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			project, outside := t.TempDir(), t.TempDir()
			require.NoError(t, os.Symlink(outside, filepath.Join(project, ".gtb")))
			require.ErrorIs(t, write(project), ErrLinkedPath)

			entries, err := os.ReadDir(outside)
			require.NoError(t, err)
			assert.Empty(t, entries)
		})
	}
}

func TestWriteProvenanceFile_WritesNothingThroughALink(t *testing.T) {
	t.Parallel()
	skipWithoutLinks(t)

	project, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(project, "pkg"), 0o750))
	require.NoError(t, os.Symlink(outside, filepath.Join(project, "pkg", "cmd")))

	g := New(&props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Config: emptyTestStore(t)}, &Config{Path: project})
	m := &Manifest{Properties: ManifestProperties{Signing: releaseSigning}}

	_, records := renderProvenanceFile(m)
	require.True(t, records)
	require.ErrorIs(t, g.writeProvenanceFile(project, m), ErrLinkedPath)

	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestAProjectFolderThatIsALinkStillWorks(t *testing.T) {
	t.Parallel()
	skipWithoutLinks(t)

	home, project := t.TempDir(), filepath.Join(t.TempDir(), "project")
	require.NoError(t, os.Symlink(home, project))

	g := New(&props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Config: emptyTestStore(t)}, &Config{Path: project})

	_, err := g.handleListDirTool(t.Context(), json.RawMessage(`{"path":"."}`))
	require.NoError(t, err)

	require.NoError(t, g.files().supply(filepath.Join(project, "sub", "file"), []byte(incoming)))
	assert.FileExists(t, filepath.Join(home, "sub", "file"))
}

func TestDocsTools_ReadNothingThroughALink(t *testing.T) {
	t.Parallel()
	skipWithoutLinks(t)

	project, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "file"), []byte("elsewhere"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(project, "sub")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "file"), filepath.Join(project, "file")))

	g := New(&props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Config: emptyTestStore(t)}, &Config{Path: project})

	for _, path := range []string{"file", "sub/file"} {
		_, err := g.handleReadFileTool(t.Context(), json.RawMessage(`{"path":"`+path+`"}`))
		require.ErrorIs(t, err, ErrLinkedPath, path)
	}

	_, err := g.handleListDirTool(t.Context(), json.RawMessage(`{"path":"sub"}`))
	require.ErrorIs(t, err, ErrLinkedPath)

	_, err = g.handleListDirTool(t.Context(), json.RawMessage(`{"path":"."}`))
	require.NoError(t, err)
}

func TestIsProtectedOverlayPath_WhateverTheSpelling(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]bool{
		"Internal/TrustKeys/keys/x.asc": true, "internal/tru\u017ftkeys/keys/x.asc": true, "internal/trustkeys./keys/x.asc": true,
		"internal/trustkeys": true, ".GTB/ignore": true, ".gtb /ignore": true, "GO.MOD": true, "go.sum.": true, ".git./config": true,
		"internal/trustkeysfile/x": false, "internal/x": false, "sub/go.mod": false, "go.mod.tmpl": false, ".gtbx/y": false,
	} {
		assert.Equal(t, want, isProtectedOverlayPath(path), path)
	}
}
