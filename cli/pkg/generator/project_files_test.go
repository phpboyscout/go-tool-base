package generator

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

const (
	gtbWrote   = "package widget\n"
	authorEdit = generatedGoHeader + "\n\npackage widget // edited\n"
	incoming   = generatedGoHeader + "\n\npackage widget // incoming\n"
)

// recordHash gives the widget command a manifest entry with one file hash.
func recordHash(t *testing.T, fs afero.Fs, filename, hash string) {
	t.Helper()

	out, err := yaml.Marshal(&Manifest{Commands: []ManifestCommand{{Name: "widget", Hashes: map[string]string{filename: hash}}}})
	require.NoError(t, err)
	require.NoError(t, afero.WriteFile(fs, ManifestPathFor(filesRoot), out, DefaultFileMode))
}

func renderInitialiser(t *testing.T, name string) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, templates.CommandInitializer(templates.CommandData{
		Package: name, Name: name, PascalName: PascalCase(name),
	}).Render(&buf))

	return buf.String()
}

func writeRule(t *testing.T, fs afero.Fs, rule string) {
	t.Helper()
	require.NoError(t, afero.WriteFile(fs, filepath.Join(filesRoot, ".gtb", "ignore"), []byte(rule+"\n"), DefaultFileMode))
}

func contentOf(t *testing.T, fs afero.Fs, path string) string {
	t.Helper()

	exists, err := afero.Exists(fs, path)
	require.NoError(t, err)

	if !exists {
		return ""
	}

	got, err := afero.ReadFile(fs, path)
	require.NoError(t, err)

	return string(got)
}

// Spec 0234 D4, on both filesystems the generator installs. Empty content means
// the file is not there.
func TestProjectFiles_WhatEachOperationDoes(t *testing.T) {
	t.Parallel()

	const rel = "pkg/cmd/widget/init.go"

	render := func(p projectFiles, path string) error {
		_, err := p.render(path, ownedByHash, []byte(incoming))

		return err
	}
	wire := func(p projectFiles, path string) error { return p.wire(path, "test", []byte(incoming)) }
	cleanUp := func(p projectFiles, path string) error {
		_, err := p.cleanUp(path, calculateHash([]byte(gtbWrote)))

		return err
	}

	tests := map[string]struct {
		do                func(projectFiles, string) error
		rule, before      string
		want, wantOnForce string
	}{
		"render, missing":           {do: render, want: incoming, wantOnForce: incoming},
		"render, gtb's":             {do: render, before: gtbWrote, want: incoming, wantOnForce: incoming},
		"render, the author's":      {do: render, before: authorEdit, want: authorEdit, wantOnForce: incoming},
		"render, plain":             {do: render, rule: rel, before: gtbWrote, want: gtbWrote, wantOnForce: gtbWrote},
		"render, plain, missing":    {do: render, rule: rel},
		"render, sealed":            {do: render, rule: rel + " sealed", before: gtbWrote, want: gtbWrote, wantOnForce: gtbWrote},
		"render, sealed, missing":   {do: render, rule: rel + " sealed"},
		"wire, gtb's":               {do: wire, before: gtbWrote, want: incoming, wantOnForce: incoming},
		"wire, the author's":        {do: wire, before: authorEdit, want: incoming, wantOnForce: incoming},
		"wire, plain":               {do: wire, rule: rel, before: authorEdit, want: incoming, wantOnForce: incoming},
		"wire, sealed":              {do: wire, rule: rel + " sealed", before: gtbWrote, want: gtbWrote, wantOnForce: gtbWrote},
		"clean up, missing":         {do: cleanUp},
		"clean up, gtb's":           {do: cleanUp, before: gtbWrote},
		"clean up, the author's":    {do: cleanUp, before: authorEdit, want: authorEdit, wantOnForce: authorEdit},
		"clean up, plain":           {do: cleanUp, rule: rel, before: gtbWrote, want: gtbWrote, wantOnForce: gtbWrote},
		"clean up, sealed":          {do: cleanUp, rule: rel + " sealed", before: gtbWrote, want: gtbWrote, wantOnForce: gtbWrote},
		"clean up, folder's sealed": {do: cleanUp, rule: "pkg/cmd/widget/** sealed", before: gtbWrote, want: gtbWrote, wantOnForce: gtbWrote},
	}

	for name, tt := range tests {
		for mode, force := range map[string]bool{"": false, ", --force": true} {
			for _, staged := range []bool{false, true} {
				t.Run(name+mode+map[bool]string{false: ", direct", true: ", staged"}[staged], func(t *testing.T) {
					t.Parallel()

					base := afero.NewMemMapFs()
					path := filepath.Join(filesRoot, rel)

					recordHash(t, base, "init.go", calculateHash([]byte(gtbWrote)))

					if tt.rule != "" {
						writeRule(t, base, tt.rule)
					}

					if tt.before != "" {
						require.NoError(t, afero.WriteFile(base, path, []byte(tt.before), DefaultFileMode))
					}

					fs, commit := base, func() error { return nil }
					if staged {
						layered := newStagedFS(base)
						fs, commit = layered, layered.materialise
					}

					g := newFilesGenerator(t, fs, &Config{Force: force, Overwrite: OverwriteDeny})
					require.NoError(t, tt.do(g.files(), path))
					require.NoError(t, commit())

					want := tt.want
					if force {
						want = tt.wantOnForce
					}

					assert.Equal(t, want, contentOf(t, base, path))
				})
			}
		}
	}
}

// Spec 0234 D3: a file handed to the author is never asked about, and only a
// command's main.go gives way to --force.
func TestProjectFiles_AHandedOverFileIsTheAuthors(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		owner       fileOwner
		wantOnForce string
	}{
		"main.go":      {commandMain, incoming},
		"config.go":    {commandConfig, gtbWrote},
		"starter file": {starterFile, gtbWrote},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(filesCmdDir(), "file.go")
			fs := afero.NewMemMapFs()

			g := newFilesGenerator(t, fs, &Config{Overwrite: OverwriteAllow})

			_, err := g.files().render(path, tt.owner, []byte(gtbWrote))
			require.NoError(t, err)
			require.Equal(t, gtbWrote, contentOf(t, fs, path), "created when missing")

			_, err = g.files().render(path, tt.owner, []byte(incoming))
			require.NoError(t, err)
			assert.Equal(t, gtbWrote, contentOf(t, fs, path), "--overwrite allow does not replace it")

			g.config.Force = true
			_, err = g.files().render(path, tt.owner, []byte(incoming))
			require.NoError(t, err)
			assert.Equal(t, tt.wantOnForce, contentOf(t, fs, path))
		})
	}
}

func TestProjectFiles_RefusesAPathOutsideTheProject(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	outside := filepath.Join(filesRoot, "..", "elsewhere", "init.go")
	require.NoError(t, afero.WriteFile(fs, outside, []byte(gtbWrote), DefaultFileMode))

	p := newFilesGenerator(t, fs, &Config{Force: true}).files()

	_, err := p.render(outside, ownedByHash, []byte(incoming))
	require.ErrorContains(t, err, "outside the project")
	require.ErrorContains(t, p.wire(outside, "test", []byte(incoming)), "outside the project")

	_, err = p.cleanUp(outside, calculateHash([]byte(gtbWrote)))
	require.ErrorContains(t, err, "outside the project")

	assert.Equal(t, gtbWrote, contentOf(t, fs, outside))
}

// #319: the commands of the ticket, with the initialiser off throughout.
func TestGenerateCommandFile_LeavesAHandWrittenInitFile(t *testing.T) {
	t.Parallel()

	const handWritten = "package widget\n\nvar defaultRegion = \"eu\"\n"

	for name, tt := range map[string]struct{ content, stored, rule string }{
		"never recorded":            {content: handWritten},
		"recorded, then replaced":   {content: handWritten, stored: calculateHash([]byte(gtbWrote))},
		"gtb's, under a plain rule": {content: gtbWrote, stored: calculateHash([]byte(gtbWrote)), rule: "pkg/cmd/widget/init.go"},
		"gtb's, folder sealed":      {content: gtbWrote, stored: calculateHash([]byte(gtbWrote)), rule: "pkg/cmd/widget/** sealed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			g := newFilesGenerator(t, fs, &Config{Force: true})
			initFile := filepath.Join(filesCmdDir(), "init.go")
			require.NoError(t, afero.WriteFile(fs, initFile, []byte(tt.content), DefaultFileMode))
			recordHash(t, fs, "init.go", tt.stored)

			if tt.rule != "" {
				writeRule(t, fs, tt.rule)
			}

			data := widgetData()
			require.NoError(t, g.GenerateCommandFile(context.Background(), filesCmdDir(), data))

			assert.Equal(t, tt.content, contentOf(t, fs, initFile))
			assert.Equal(t, tt.stored, data.Hashes["init.go"], "the recorded hash stays as it was")
		})
	}
}

func TestDropInitializerFile_SaysAKeptInitialiserStillRuns(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	buf := logger.NewBuffer()
	g := newFilesGenerator(t, fs, nil)
	g.props.Logger = buf

	content := renderInitialiser(t, "widget")
	initFile := filepath.Join(filesCmdDir(), "init.go")
	require.NoError(t, afero.WriteFile(fs, initFile, []byte(content), DefaultFileMode))
	recordHash(t, fs, "init.go", calculateHash([]byte(content)))
	writeRule(t, fs, "pkg/cmd/widget/init.go")

	require.NoError(t, g.GenerateCommandFile(context.Background(), filesCmdDir(), widgetData()))

	assert.Equal(t, content, contentOf(t, fs, initFile))
	assert.True(t, buf.Contains("so it still runs"))
}

// --force writes main.go afresh, and what a kept file beside it calls has to be
// in the new one or the package does not compile.
func TestGenerateCommandFile_ForceKeepsWhatAKeptFileCalls(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		main  string
		group bool
	}{
		"a command": {main: "package widget\n\nfunc InitWidget() {}\n"},
		"a group":   {main: "package widget\n\nfunc InitWidget() {}\n", group: true},
		"no main.go, and nothing else for one to hold": {group: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			g := newFilesGenerator(t, fs, nil)
			g.config.Force = true

			mainFile := filepath.Join(filesCmdDir(), "main.go")
			initFile := filepath.Join(filesCmdDir(), "init.go")
			edited := renderInitialiser(t, "widget") + "\n// mine\n"

			require.NoError(t, afero.WriteFile(fs, initFile, []byte(edited), DefaultFileMode))

			if tt.main != "" {
				require.NoError(t, afero.WriteFile(fs, mainFile, []byte(tt.main), DefaultFileMode))
			}

			data := widgetData()
			data.HasSubcommands = tt.group

			require.NoError(t, g.GenerateCommandFile(context.Background(), filesCmdDir(), data))

			assert.Equal(t, edited, contentOf(t, fs, initFile))
			assert.Contains(t, contentOf(t, fs, mainFile), "func InitWidget(ctx context.Context")
			assert.False(t, data.WithInitializer, "the manifest still records the initialiser as off")
		})
	}

	t.Run("a cmd.go under a rule, with its hooks since turned off", func(t *testing.T) {
		t.Parallel()

		fs := afero.NewMemMapFs()
		g := newFilesGenerator(t, fs, nil)
		g.config.Force = true

		mainFile := filepath.Join(filesCmdDir(), "main.go")
		require.NoError(t, afero.WriteFile(fs, filepath.Join(filesCmdDir(), "cmd.go"),
			[]byte("package widget\n\nvar _ = []any{RunWidget, PreRunWidget, PersistentPreRunWidget, FlagsWidget}\n"), DefaultFileMode))
		require.NoError(t, afero.WriteFile(fs, mainFile, []byte("package widget\n"), DefaultFileMode))
		writeRule(t, fs, "pkg/cmd/widget/cmd.go")

		data := widgetData()
		data.HasSubcommands = true // a group, so its own Run is left out

		require.NoError(t, g.GenerateCommandFile(context.Background(), filesCmdDir(), data))

		for _, fn := range []string{"RunWidget", "PreRunWidget", "PersistentPreRunWidget", "FlagsWidget"} {
			assert.Contains(t, contentOf(t, fs, mainFile), "func "+fn+"(")
		}
	})
}

// Spec 0234 D5: a plain rule covers a main.go that is not there, unless another
// file of the package calls a function nothing declares.
func TestHandleExecutionFile_PlainRuleCreatesOnlyWhatIsCalled(t *testing.T) {
	t.Parallel()

	const handWritten = "package widget\n\nfunc NewCmdWidget() {}\n"

	for name, tt := range map[string]struct {
		files       map[string]string
		want, never []string
	}{
		"nothing calls it": {files: map[string]string{"cmd.go": handWritten}},
		"cmd.go calls Run": {
			files: map[string]string{"cmd.go": handWritten + "\nvar _ = RunWidget\n"},
			want:  []string{"func RunWidget("},
			never: []string{"func InitWidget("},
		},
		"only init.go calls it": {
			files: map[string]string{"cmd.go": handWritten, "init.go": renderInitialiser(t, "widget")},
			want:  []string{"func InitWidget("},
			never: []string{"func RunWidget("},
		},
		"cmd.go declares what it calls": {
			files: map[string]string{"cmd.go": handWritten + "\nfunc RunWidget() {}\n\nvar _ = RunWidget\n"},
		},
		"another package's symbol": {
			files: map[string]string{"cmd.go": handWritten + "\nvar _ = other.RunWidget\n"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			g := newFilesGenerator(t, fs, nil)
			writeRule(t, fs, "pkg/cmd/widget/*")

			for file, content := range tt.files {
				require.NoError(t, afero.WriteFile(fs, filepath.Join(filesCmdDir(), file), []byte(content), DefaultFileMode))
			}

			require.NoError(t, g.GenerateCommandFile(context.Background(), filesCmdDir(), widgetData()))

			got := contentOf(t, fs, filepath.Join(filesCmdDir(), "main.go"))
			if len(tt.want) == 0 {
				assert.Empty(t, got)
			}

			for _, want := range tt.want {
				assert.Contains(t, got, want)
			}

			for _, never := range tt.never {
				assert.NotContains(t, got, never)
			}
		})
	}
}

func TestHandleExecutionFile_ForceDoesNotReplaceAMainFileUnderAPlainRule(t *testing.T) {
	t.Parallel()

	const mine = "package widget\n\nfunc RunWidget() {} // mine\n"

	fs := afero.NewMemMapFs()
	g := newFilesGenerator(t, fs, &Config{Force: true})
	mainFile := filepath.Join(filesCmdDir(), "main.go")
	require.NoError(t, afero.WriteFile(fs, mainFile, []byte(mine), DefaultFileMode))
	writeRule(t, fs, "pkg/cmd/widget/main.go")

	require.NoError(t, g.GenerateCommandFile(context.Background(), filesCmdDir(), widgetData()))
	assert.Equal(t, mine, contentOf(t, fs, mainFile))
}

// Spec 0234 D3: rebuilding .gtb/ recovers the initialisers gtb generated and
// takes no hand-written init.go for one.
func TestRegenerateManifest_TellsAnInitialiserFromAnInitFile(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	p := &props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Config: emptyTestStore(t)}

	g := New(p, &Config{})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }

	require.NoError(t, g.GenerateSkeleton(t.Context(), SkeletonConfig{
		Name: "probe", Repo: "test/probe", Host: "github.com", Description: "d", Path: path,
	}))
	addCmd(t, p, path, "greet", "root", func(c *Config) { c.WithInitializer = true })
	addCmd(t, p, path, "deploy", "root")
	require.NoError(t, afero.WriteFile(p.FS, filepath.Join(path, "pkg", "cmd", "deploy", "init.go"),
		[]byte("package deploy\n\nfunc init() {}\n"), DefaultFileMode))
	require.NoError(t, p.FS.RemoveAll(filepath.Join(path, ".gtb")))

	require.NoError(t, New(p, &Config{Path: path}).RegenerateManifest(t.Context()))

	m, err := New(p, &Config{Path: path}).loadManifest()
	require.NoError(t, err)

	got := map[string]bool{}
	for _, cmd := range m.Commands {
		got[cmd.Name] = cmd.WithInitializer
	}

	assert.Equal(t, map[string]bool{"greet": true, "deploy": false}, got)
}
