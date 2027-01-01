package config_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/config"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

const nestedConfig = `log:
  level: info
github:
  url: https://ALICE@git.example.org/x
  auth:
    env: GITHUB_TOKEN
    value: nested-literal-one
servers:
  - name: first
    token: nested-literal-two
    hosts:
      - https://BOB@one.example.org
      - two.example.org
tokens:
  - nested-literal-three
  - name: laptop
    value: nested-literal-four
passwords:
  laptop: section-member
accounts:
  tokens:
    - name: nested-literal-five
`

var hiddenLiterals = []string{
	"nested-literal-one", "nested-literal-two", "nested-literal-three", "nested-literal-four",
	"nested-literal-five", "urlpass-one", "urlpass-two",
}

func runConfig(t *testing.T, args ...string) string {
	t.Helper()

	// Joined here so the fixture holds no URL a secret scanner reports.
	yaml := strings.NewReplacer("ALICE", "alice:urlpass-one", "BOB", "bob:urlpass-two").Replace(nestedConfig)
	p := newTestProps(t, yaml)
	masker := config.NewMasker(config.WithLiteralKeys("github.auth.value"))

	cmd := config.NewCmdList(p, masker)
	if args[0] == "get" {
		cmd = config.NewCmdGet(p, masker)
	}

	var buf bytes.Buffer

	cmd.SetOut(&buf)
	cmd.SetArgs(args[1:])
	require.NoError(t, cmd.Execute())

	return buf.String()
}

func TestConfigOutput_MasksInsideSectionsAndLists(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		args   []string
		shown  []string
		hidden []string
	}{
		"list":                  {args: []string{"list"}, shown: []string{"info", "GITHUB_TOKEN", "first", "two.example.org", "git.example.org"}, hidden: []string{"section-member"}},
		"a section":             {args: []string{"get", "github"}, shown: []string{"GITHUB_TOKEN", "git.example.org"}},
		"a section, upper case": {args: []string{"get", "GITHUB"}},
		"a sensitive section":   {args: []string{"get", "github.auth"}, hidden: []string{"GITHUB_TOKEN"}},
		"a section of secrets":  {args: []string{"get", "passwords"}, hidden: []string{"section-member"}},
		"a list in a section":   {args: []string{"get", "accounts"}},
		"a list of sections":    {args: []string{"get", "servers"}, shown: []string{"first", "two.example.org"}},
		"a sensitive list":      {args: []string{"get", "tokens"}},
		"a URL":                 {args: []string{"get", "github.url"}, shown: []string{"git.example.org"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			out := runConfig(t, tt.args...)

			for _, hidden := range slices.Concat(hiddenLiterals, tt.hidden) {
				assert.NotContains(t, out, hidden)
			}

			for _, shown := range tt.shown {
				assert.Contains(t, out, shown)
			}
		})
	}
}

func TestConfigOutput_EveryCommandMasksTheSameValues(t *testing.T) {
	t.Parallel()

	const secret = "hunter22-example"

	masked := map[string]string{
		"db.passwd": secret, "db.pwd": secret, "x.token.y": secret,
		"x.header": "Bearer " + secret, "x.inline": "{token: " + secret + "}",
	}
	shown := map[string]string{
		"usage.token_count": "4201", "chat.max_tokens": "4202", "book.author": "someone",
		"x.token.env": "THE_TOKEN", "x.token.keychain": "tool/x",
	}

	run := func(build func(*props.Props, *config.Masker) *cobra.Command, yaml string, args ...string) string {
		cmd := build(newTestProps(t, yaml), nil)

		var buf bytes.Buffer

		cmd.SetOut(&buf)
		cmd.SetArgs(args)
		require.NoError(t, cmd.Execute())

		return buf.String()
	}

	check := func(key, value string, hidden bool) {
		section, leaf, _ := strings.Cut(key, ".")
		yaml := section + ": {" + strings.ReplaceAll(leaf, ".", ": {") + ": '" + value + "'" + strings.Repeat("}", strings.Count(key, "."))

		p, _, _ := newFileConfig(t, "log:\n  level: info\n")
		setCmd := func(*props.Props, *config.Masker) *cobra.Command { return config.NewCmdSet(p, nil) }

		for name, out := range map[string]string{
			"get":  run(config.NewCmdGet, yaml, key),
			"list": run(config.NewCmdList, yaml),
			"set":  run(setCmd, yaml, key, value),
		} {
			if hidden {
				assert.NotContains(t, out, secret, "config %s %s", name, key)
			} else {
				assert.Contains(t, out, value, "config %s %s", name, key)
			}
		}
	}

	for key, value := range masked {
		check(key, value, true)
	}

	for key, value := range shown {
		check(key, value, false)
	}
}

func TestCmdGet_UnmaskShowsASectionAsItIs(t *testing.T) {
	t.Parallel()

	assert.Contains(t, runConfig(t, "get", "servers", "--unmask"), "nested-literal-two")
	assert.Contains(t, runConfig(t, "get", "github.url", "--unmask"), "alice:urlpass-one@")
}

func TestMasker_MaskTree(t *testing.T) {
	t.Parallel()

	m := config.NewMasker()

	assert.Equal(t, []any{"****word"}, m.MaskTree("db.passwords", []string{"hashword"}))
	assert.Equal(t, []any{"one", "two"}, m.MaskTree("hosts", []string{"one", "two"}))
	assert.Equal(t, "42", m.MaskTree("log.lines", 42))
	assert.Equal(t, map[string]any{"laptop": "****word"}, m.MaskTree("tokens", map[string]any{"laptop": "hashword"}))
	assert.Equal(t, map[string]any{"tokens": []any{map[string]any{"name": "****word"}}},
		m.MaskTree("n", map[string]any{"tokens": []any{map[string]any{"name": "hashword"}}}))
}
