package generator

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

const (
	frameworkLine = "gitlab.com/phpboyscout/go-tool-base v0.59.0"
	oldLine       = "gitlab.com/phpboyscout/go-tool-base v0.58.0"
)

// frameworkProject is a project with a hello command whose go.mod has a line for
// the framework, worked on by a gtb of the given version.
func frameworkProject(t *testing.T, line, gtb string) (*Generator, afero.Fs) {
	t.Helper()

	g, fs := seededProject(t, githubOnly)
	g.props.Version = version.NewInfo(gtb, "", "")

	manifest, err := afero.ReadFile(fs, "/work/.gtb/manifest.yaml")
	require.NoError(t, err)

	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/manifest.yaml",
		[]byte(strings.Replace(string(manifest), "commands: []", "commands:\n  - name: hello\n    description: says hello", 1)), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/hello/cmd.go", []byte("package hello\n"), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/work/go.mod", []byte(strings.Replace(settledGoMod, frameworkLine, line, 1)), 0o644))

	return g, fs
}

// pinGoEnv keeps the shell's own Go settings out of a test, which then can't be
// parallel.
func pinGoEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GOWORK", "")
	t.Setenv("GOFLAGS", "")
}

func treeOf(t *testing.T, fs afero.Fs) map[string]string {
	t.Helper()

	tree := map[string]string{}

	require.NoError(t, afero.Walk(fs, "/work", func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}

		src, err := afero.ReadFile(fs, path)
		tree[path] = string(src)

		return err
	}))

	return tree
}

func leavesGoMod(ctx context.Context) map[string]func(*Generator) error {
	return map[string]func(*Generator) error{
		"generate command":  func(g *Generator) error { g.config.Name = "zed"; return g.Generate(ctx) },
		"preview a command": func(g *Generator) error { g.config.Name = "zed"; _, err := g.GenerateDryRun(ctx); return err },
		"remove command":    func(g *Generator) error { g.config.Name = "hello"; return g.Remove(ctx) },
		"add flag":          func(g *Generator) error { return g.CheckCommandEditable("hello") },
		"annotate":          func(g *Generator) error { return g.SetMCPHints(ctx, "hello", setup.MCPHints{Title: "x"}, false) },
		"enable mcp": func(g *Generator) error {
			_, err := g.SetMCPExposure(ctx, []string{"hello"}, true, MCPExposureOptions{})
			return err
		},
		"disable a built-in on mcp": func(g *Generator) error {
			_, err := g.SetMCPExposure(ctx, []string{"doctor"}, false, MCPExposureOptions{})
			return err
		},
		"regenerate manifest": func(g *Generator) error { return g.RegenerateManifest(ctx) },
	}
}

func raisesGoMod(ctx context.Context) map[string]func(*Generator) error {
	return map[string]func(*Generator) error{
		"regenerate project":   func(g *Generator) error { return g.RegenerateProject(ctx) },
		"preview a regenerate": func(g *Generator) error { _, err := g.RegenerateProjectDryRun(ctx); return err },
		"enable a feature":     func(g *Generator) error { _, err := g.ApplyFeatures(ctx, map[string]bool{"gitlab": true}); return err },
		"set":                  func(g *Generator) error { return g.SetSetting(ctx, "properties.description", []string{"x"}) },
		"enable signing": func(g *Generator) error {
			return g.EnableSigning(ctx, ManifestSigning{Backend: "local", KeyID: "k", PublicKey: "k.pem"})
		},
		"detach": func(g *Generator) error { return g.DetachExternalCommand(ctx, "example.com/x") },
		"wizard": func(g *Generator) error { return g.ApplyAuthorSettings(ctx, SkeletonConfig{Name: "mytool"}) },
		"generate project": func(g *Generator) error {
			return g.GenerateSkeleton(ctx, SkeletonConfig{Name: "mytool", Path: "/work"})
		},
		"preview a project": func(g *Generator) error {
			_, err := g.GenerateSkeletonDryRun(ctx, SkeletonConfig{Name: "mytool", Path: "/work"})
			return err
		},
		"template": func(g *Generator) error { _, err := g.UnpinnedTemplateSources(""); return err },
	}
}

func TestFrameworkTooOld_RefusedBeforeAnyWrite(t *testing.T) {
	pinGoEnv(t)

	check := func(name, ignore string, run func(*Generator) error) {
		t.Run(name, func(t *testing.T) {
			g, fs := frameworkProject(t, oldLine, "v0.59.0")
			g.config.Force = true

			if ignore != "" {
				require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(ignore), 0o644))
			}

			before := treeOf(t, fs)
			err := run(g)

			require.ErrorIs(t, err, ErrFrameworkTooOld)
			assert.Contains(t, errors.FlattenHints(err), "go get gitlab.com/phpboyscout/go-tool-base@v0.59.0 && go mod tidy")
			assert.Equal(t, ignore != "", strings.Contains(errors.FlattenHints(err), ".gtb/ignore covers go.mod"))
			assert.Equal(t, before, treeOf(t, fs))
		})
	}

	for name, run := range leavesGoMod(t.Context()) {
		check(name, "", run)
		check(name+", go.mod ignored", "go.mod\n", run)
	}

	for name, run := range raisesGoMod(t.Context()) {
		check(name+", go.mod ignored", "go.mod\n", run)
		check(name+", go.mod sealed", "go.mod sealed\n", run)
	}
}

func TestRegenerateProject_RaisesTheFrameworkInOneRun(t *testing.T) {
	pinGoEnv(t)

	g, fs := frameworkProject(t, oldLine, "v0.59.0")
	require.NoError(t, g.RegenerateProject(t.Context()))

	out, err := afero.ReadFile(fs, "/work/go.mod")
	require.NoError(t, err)
	assert.Contains(t, string(out), frameworkLine)

	require.NoError(t, g.SetMCPEnabled(t.Context(), "hello", true), "what comes after isn't refused")
}

func TestCheckFramework(t *testing.T) {
	pinGoEnv(t)

	const at = "gitlab.com/phpboyscout/go-tool-base "

	tests := map[string]struct {
		line, extra, gtb string
		write            frameworkWrite
		want             error
		hint, warn       string
	}{
		"the release":                     {line: at + "v0.59.0"},
		"a later one":                     {line: at + "v0.60.1"},
		"a pre-release of it":             {line: at + "v0.59.0-rc.1"},
		"the release before":              {line: at + "v0.58.0", want: ErrFrameworkTooOld},
		"a patch of the one before":       {line: at + "v0.58.7", want: ErrFrameworkTooOld},
		"a commit with the change":        {line: at + "v0.58.1-0.20261221122553-f8cb25f78c34"},
		"a commit before the change":      {line: at + "v0.58.1-0.20261221122552-f8cb25f78c34", want: ErrFrameworkTooOld},
		"no line":                         {line: "example.com/other v1.0.0", want: ErrFrameworkUnknown, hint: "go get"},
		"no line, a development gtb":      {line: "example.com/other v1.0.0", gtb: "dev", warn: "wasn't checked"},
		"old, a development gtb":          {line: at + "v0.58.0", gtb: "dev", write: raisesFramework, want: ErrFrameworkTooOld, hint: "@v0.59.0"},
		"a local copy":                    {line: at + "v0.58.0", extra: "replace gitlab.com/phpboyscout/go-tool-base => ../gtb\n", warn: "local copy"},
		"pinned to an old one by replace": {line: at + "v0.59.0", extra: "replace " + strings.TrimSpace(at) + " => " + at + "v0.58.0\n", write: raisesFramework, want: ErrFrameworkTooOld, hint: "Change the replace directive"},
		"a fork":                          {line: at + "v0.59.0", extra: "replace " + strings.TrimSpace(at) + " => example.com/fork v0.59.0\n", want: ErrFrameworkUnknown, hint: "Remove that replace"},
		"unreadable":                      {line: at + "v0.59.0", extra: "nonsense\n", want: ErrFrameworkUnknown, hint: "Fix the file"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if tt.gtb == "" {
				tt.gtb = "v0.59.0"
			}

			g, fs := frameworkProject(t, tt.line, tt.gtb)
			log := logger.NewBuffer()
			g.props.Logger = log

			mod, err := afero.ReadFile(fs, "/work/go.mod")
			require.NoError(t, err)
			require.NoError(t, afero.WriteFile(fs, "/work/go.mod", append(mod, "\n"+tt.extra...), 0o644))

			_ = g.checkFramework(tt.write)

			err = g.checkFramework(tt.write)
			if tt.want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tt.want)
				assert.Contains(t, errors.FlattenHints(err), tt.hint)
			}

			if tt.warn == "" {
				assert.Empty(t, log.Entries())
			} else {
				require.Len(t, log.Entries(), 1)
				assert.Contains(t, log.Entries()[0].Message, tt.warn)
			}
		})
	}
}

// A workspace can give a newer framework than the project's own go.mod, which
// is all a build elsewhere has.
func TestCheckFramework_InAWorkspace(t *testing.T) {
	pinGoEnv(t)

	const (
		name = "gitlab.com/phpboyscout/go-tool-base"
		at   = name + " "
	)

	tests := map[string]struct {
		line, work, sibling string
		ignored             bool
		write               frameworkWrite
		want                error
		hint, warn          string
	}{
		"a sibling requires a newer one":    {line: at + "v0.58.0", sibling: "module example.com/s\n\nrequire " + frameworkLine + "\n", want: ErrFrameworkTooOld, hint: "GOWORK=off go get " + name + "@v0.59.0 && GOWORK=off go mod tidy"},
		"a framework checkout":              {line: at + "v0.58.0", sibling: "module " + name + "\n", want: ErrFrameworkTooOld, hint: "GOWORK=off go get"},
		"an ignored go.mod":                 {line: at + "v0.58.0", sibling: "module " + name + "\n", ignored: true, write: raisesFramework, want: ErrFrameworkTooOld, hint: "GOWORK=off go get"},
		"a go.mod this run raises":          {line: at + "v0.58.0", sibling: "module example.com/s\n", write: raisesFramework},
		"no line in the project":            {line: "example.com/other v1.0.0", sibling: "module example.com/s\n\nrequire " + frameworkLine + "\n", want: ErrFrameworkUnknown, hint: "GOWORK=off go get"},
		"new enough, a checkout":            {line: at + "v0.59.0", sibling: "module " + name + "\n", warn: "local copy"},
		"new enough both ways":              {line: at + "v0.59.0", sibling: "module example.com/s\n"},
		"only the workspace is too old":     {line: at + "v0.59.0", sibling: "module example.com/s\n", work: "replace " + name + " => " + at + "v0.58.0\n", want: ErrFrameworkTooOld, hint: "in /go.work to v0.59.0"},
		"the workspace replaces an old one": {line: at + "v0.58.0", sibling: "module example.com/s\n", work: "replace " + name + " => " + at + "v0.59.0\n", want: ErrFrameworkTooOld, hint: "GOWORK=off go get"},
	}

	for title, tt := range tests {
		t.Run(title, func(t *testing.T) {
			g, fs := frameworkProject(t, tt.line, "v0.59.0")
			log := logger.NewBuffer()
			g.props.Logger = log

			require.NoError(t, afero.WriteFile(fs, "/go.work", []byte("go 1.26\n\nuse (\n\t./work\n\t./sibling\n)\n\n"+tt.work), 0o644))
			require.NoError(t, afero.WriteFile(fs, "/sibling/go.mod", []byte(tt.sibling), 0o644))

			if tt.ignored {
				require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte("go.mod\n"), 0o644))
			}

			err := g.checkFramework(tt.write)
			if tt.want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tt.want)
				assert.Contains(t, errors.FlattenHints(err), tt.hint)
			}

			if tt.warn == "" {
				assert.Empty(t, log.Entries())
			} else {
				require.Len(t, log.Entries(), 1)
				assert.Contains(t, log.Entries()[0].Message, tt.warn)
			}
		})
	}
}

func TestCheckFramework_AnotherModFile(t *testing.T) {
	pinGoEnv(t)
	t.Setenv("GOFLAGS", "-mod=mod -modfile=alt.mod")

	g, _ := frameworkProject(t, frameworkLine, "v0.59.0")

	err := g.checkFramework(leavesFramework)
	require.ErrorIs(t, err, ErrFrameworkUnknown)
	assert.Contains(t, errors.FlattenHints(err), "Take -modfile out of GOFLAGS")
}
