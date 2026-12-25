package generator

import (
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatchesRule_ReadsAPatternAsGitignoreDoes(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ covers, leaves []string }{
		"justfile":         {covers: []string{"justfile", "sub/justfile"}, leaves: []string{"justfile.md"}},
		"*.yml":            {covers: []string{"a.yml", "x/y/a.yml"}, leaves: []string{"x.yml/README.md"}},
		"docs":             {covers: []string{"docs/a.md", "docs/a/b.md", "x/docs/a.md"}, leaves: []string{"docsite/a.md"}},
		"docs/":            {covers: []string{"docs/a.md", "docs/a/b.md", "x/docs/a.md"}, leaves: []string{"docsite/a.md"}},
		"/docs":            {covers: []string{"docs/a.md"}, leaves: []string{"x/docs/a.md"}},
		"/docs/":           {covers: []string{"docs/a/b.md"}, leaves: []string{"x/docs/a.md"}},
		"/justfile":        {covers: []string{"justfile"}, leaves: []string{"sub/justfile"}},
		"./justfile":       {covers: []string{"justfile"}, leaves: []string{"justfile.md"}},
		"./docs/a.md":      {covers: []string{"docs/a.md"}, leaves: []string{"docs/b.md"}},
		"pkg/cmd/deploy":   {covers: []string{"pkg/cmd/deploy/cmd.go", "pkg/cmd/deploy/push/cmd.go"}, leaves: []string{"pkg/cmd/deployer/cmd.go", "x/pkg/cmd/deploy/cmd.go"}},
		"pkg/cmd/deploy/":  {covers: []string{"pkg/cmd/deploy/cmd.go", "pkg/cmd/deploy/push/cmd.go"}, leaves: []string{"pkg/cmd/root/cmd.go"}},
		"pkg/cmd/deploy/*": {covers: []string{"pkg/cmd/deploy/cmd.go"}, leaves: []string{"pkg/cmd/deploy/push/cmd.go"}},
		"pkg/*/deploy/":    {covers: []string{"pkg/cmd/deploy/cmd.go"}, leaves: []string{"pkg/a/b/deploy/cmd.go"}},
		"pkg/cmd/*/":       {covers: []string{"pkg/cmd/deploy/cmd.go", "pkg/cmd/deploy/push/cmd.go"}, leaves: []string{"pkg/other/a/b.go"}},
		".github/**":       {covers: []string{".github", ".github/a", ".github/a/b"}, leaves: []string{".githubx/a"}},
		"**/testdata/":     {covers: []string{"testdata/a", "x/y/testdata/a/b"}, leaves: []string{"testdatax/a"}},
		"**/cmd.go":        {covers: []string{"cmd.go", "pkg/cmd/a/cmd.go"}, leaves: []string{"pkg/main.go"}},
		"docs/**/*.md":     {covers: []string{"docs/a.md", "docs/a/b/c.md"}, leaves: []string{"docs/a.txt", "x/docs/a.md"}},
		"a/**/b/c.go":      {covers: []string{"a/b/c.go", "a/x/y/b/c.go"}, leaves: []string{"a/c.go"}},
		"**":               {covers: []string{"a", "a/b"}},
		"[":                {leaves: []string{"[", "a"}},
	}

	for pattern, tt := range tests {
		t.Run(pattern, func(t *testing.T) {
			t.Parallel()

			rule := parseIgnoreRule(pattern)
			for _, path := range tt.covers {
				assert.True(t, matchesRule(path, rule), path)
			}

			for _, path := range tt.leaves {
				assert.False(t, matchesRule(path, rule), path)
			}
		})
	}
}

func TestRegenerateProject_AFolderRuleKeepsTheFilesInIt(t *testing.T) {
	t.Parallel()

	const (
		path   = "/work"
		edited = "package deploy // mine\n"
	)

	for rule, kept := range map[string]bool{"pkg/cmd/deploy/": true, "/pkg": true, "pkg/cmd/other/": false} {
		t.Run(rule, func(t *testing.T) {
			t.Parallel()

			p := setupTestProject(t, path)
			require.NoError(t, New(p, &Config{Path: path, Name: "deploy", Parent: "root", Short: "d", Force: true}).Generate(t.Context()))
			require.NoError(t, afero.WriteFile(p.FS, path+"/.gtb/ignore", []byte(rule+"\n"), DefaultFileMode))
			require.NoError(t, afero.WriteFile(p.FS, path+"/pkg/cmd/deploy/cmd.go", []byte(edited), DefaultFileMode))

			require.NoError(t, New(p, &Config{Path: path, Force: true}).RegenerateProject(t.Context()))

			got, err := afero.ReadFile(p.FS, path+"/pkg/cmd/deploy/cmd.go")
			require.NoError(t, err)
			assert.Equal(t, kept, string(got) == edited)
		})
	}
}
