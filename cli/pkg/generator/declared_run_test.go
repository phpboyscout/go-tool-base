package generator

import (
	"context"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
)

const (
	callsRun    = "package config\n\nfunc NewCmdConfig() { RunConfig() }\n"
	declaresRun = "package config\n\nfunc RunConfig() {}\n"
	helperOnly  = "package config\n\nfunc helper() {}\n"
)

const unprotectedManifest = `properties:
  name: tool
  module_path: test-mod
version:
  gtb: v1.0.0
commands:
  - name: config
`

// A run function the author moved out of main.go is left where it is: a stub
// beside it would declare it twice.
func TestRegenerateProject_RunDeclaredInAnotherFile(t *testing.T) {
	t.Parallel()

	const mainFile = "/work/pkg/cmd/config/main.go"

	for name, tt := range map[string]struct {
		manifest  string
		overwrite OverwriteMode
		files     map[string]string
		want      string
		wantStub  bool
	}{
		"protected, declared in run.go": {
			manifest: flaggedManifest, overwrite: OverwriteAllow,
			files: map[string]string{"cmd.go": callsRun, "run.go": declaresRun, "main.go": helperOnly},
			want:  helperOnly,
		},
		"protected, nothing calls it": {
			manifest: flaggedManifest, overwrite: OverwriteAllow,
			files: map[string]string{"cmd.go": "package config\n\nfunc NewCmdConfig() {}\n", "main.go": helperOnly},
			want:  helperOnly,
		},
		"protected, called and declared nowhere": {
			manifest: flaggedManifest, overwrite: OverwriteAllow,
			files:    map[string]string{"cmd.go": callsRun, "main.go": helperOnly},
			wantStub: true,
		},
		"unprotected and kept": {
			manifest: unprotectedManifest, overwrite: OverwriteDeny,
			files: map[string]string{"run.go": declaresRun, "main.go": helperOnly},
			want:  helperOnly,
		},
		"unprotected and overwritten": {
			manifest: unprotectedManifest, overwrite: OverwriteAllow,
			files: map[string]string{"run.go": declaresRun, "main.go": helperOnly},
		},
		"unprotected with no main.go": {
			manifest: unprotectedManifest, overwrite: OverwriteAllow,
			files: map[string]string{"run.go": declaresRun},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs, _ := newPerimeterTestProject(t, tt.manifest)
			g.config.Force = tt.overwrite == OverwriteAllow
			g.config.Overwrite = tt.overwrite

			for file, content := range tt.files {
				require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/config/"+file, []byte(content), DefaultFileMode))
			}

			require.NoError(t, g.RegenerateProject(context.Background()))

			got := contentOf(t, fs, mainFile)

			if tt.wantStub {
				assert.Contains(t, got, "func RunConfig(")

				return
			}

			assert.NotContains(t, got, "func RunConfig(")

			if tt.want != "" {
				assert.Equal(t, tt.want, got)
			}
		})
	}
}

// With no main.go in the way, a file written from a script or a prompt is still
// written. The clash then shows in the build, where it can be settled.
func TestGenerateCommandFile_WritesTheRequestedFileBesideADeclaredRun(t *testing.T) {
	t.Parallel()

	const requested = "package config\n\nfunc RunConfig() { println(\"requested\") }\n"

	g, fs, _ := newPerimeterTestProject(t, unprotectedManifest)
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/config/run.go", []byte(declaresRun), DefaultFileMode))

	data := &templates.CommandData{Name: "config", PascalName: "Config", Package: "config", FullFileContent: requested}
	require.NoError(t, g.GenerateCommandFile(context.Background(), "/work/pkg/cmd/config", data))

	assert.Equal(t, requested, contentOf(t, fs, "/work/pkg/cmd/config/main.go"))
}
