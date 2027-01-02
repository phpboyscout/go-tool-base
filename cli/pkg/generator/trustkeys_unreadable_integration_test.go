package generator

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// readersTest runs inside a generated project's trustkeys package, over a file
// system that fails for one name. A refusal stays recorded, so the readers are
// checked before orRefuse is.
const readersTest = `package trustkeys

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

type failing struct {
	fs.FS
	name string
}

func (f failing) Open(name string) (fs.File, error) {
	if name == f.name {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
	}

	return f.FS.Open(name)
}

func files(names ...string) fstest.MapFS {
	m := fstest.MapFS{}
	for _, n := range names {
		m[n] = &fstest.MapFile{Data: []byte(n)}
	}

	return m
}

func TestReaders(t *testing.T) {
	const list, sig, authority = "plugin-revocation/revocations.json", "plugin-revocation/revocations.json.minisig", "plugin-revocation/authority.pub"

	all := files("keys/a.asc", "keys/2026/b.asc", "plugins/a.asc", "plugins/b.asc",
		"plugins/partners/p.asc", "plugins/partners/p.asc.endorsement", "plugins/partners/q.asc", list, sig, authority)

	readers := map[string]func(fs.FS) (int, error){
		"keys":     func(f fs.FS) (int, error) { v, err := keysIn(f, "keys"); return len(v), err },
		"plugins":  func(f fs.FS) (int, error) { v, err := pluginKeysIn(f); return len(v), err },
		"partners": func(f fs.FS) (int, error) { v, err := pluginPartnersIn(f); return len(v), err },
		"list":     func(f fs.FS) (int, error) { v, err := optionalFile(f, list); return len(v), err },
		"sig":      func(f fs.FS) (int, error) { v, err := besideRevocationList(f, sig); return len(v), err },
	}

	for _, c := range []struct {
		reader string
		fsys   fs.FS
		want   int
		err    error
	}{
		{"keys", all, 2, nil},
		{"plugins", all, 2, nil},
		{"partners", all, 2, nil},
		{"plugins", failing{all, "plugins/b.asc"}, 0, fs.ErrPermission},
		{"plugins", failing{all, "plugins"}, 0, fs.ErrPermission},
		{"partners", failing{all, "plugins/partners/q.asc"}, 0, fs.ErrPermission},
		{"partners", failing{all, "plugins/partners/p.asc.endorsement"}, 0, fs.ErrPermission},
		{"partners", files("plugins/a.asc"), 0, nil},
		{"list", failing{all, list}, 0, fs.ErrPermission},
		{"list", files(sig), 0, nil},
		{"sig", files(list), 0, fs.ErrNotExist},
		{"sig", files(authority), 0, nil},
	} {
		got, err := readers[c.reader](c.fsys)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s over %v: got %d, %v; want %d, %v", c.reader, c.fsys, got, err, c.want, c.err)
		}
	}

	if _, err := keysIn(failing{all, "keys/2026/b.asc"}, "keys"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("an unreadable key: %v", err)
	}

	if err := props.StartRefusal(); err != nil {
		t.Fatalf("nothing is recorded yet: %v", err)
	}

	if got := orRefuse([]string{"partial"}, errors.New("unreadable key")); got != nil {
		t.Errorf("got %v", got)
	}

	if got := pluginsOrRefuse([]string{"partial"}, errors.New("unreadable plugin key")); got != nil {
		t.Errorf("got %v", got)
	}

	want := "this tool was built with a mistake in its start-up code: unreadable key; unreadable plugin key"
	if err := props.StartRefusal(); err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
}
`

// A generated project that can't read its keys, or declares a link twice, says
// so and exits 2. Its own key test fails on it too (spec 0237 D4).
func TestGeneratedProject_RefusesAStartUpMistake(t *testing.T) {
	t.Parallel()

	testutil.SkipIfNotIntegration(t, "generator", "generator_build")

	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("go not on PATH: %v", err)
	}

	path := t.TempDir()
	g := New(&props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Config: emptyTestStore(t)}, &Config{})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }

	require.NoError(t, g.GenerateSkeleton(context.Background(), SkeletonConfig{
		Name: "mistaken", Repo: "test/mistaken", Host: "github.com", Path: path,
		ForgeBackend: "github", ReleaseChannel: ReleaseChannelForge,
		Features: []ManifestFeature{{Name: "github", Enabled: true}, {Name: "plugins", Enabled: true}},
		Signing:  ManifestSigning{Enabled: true},
	}))

	injectGoToolBaseReplace(t, path, localGoToolBasePath(t))
	runGo(t, path, "mod", "tidy")

	keys := filepath.Join(path, "internal", "trustkeys")
	write := func(name, body string) { require.NoError(t, os.WriteFile(name, []byte(body), 0o600)) }

	write(filepath.Join(keys, "readers_test.go"), readersTest)
	runGo(t, path, "test", "-run", "TestReaders", "./internal/trustkeys/")

	// A tool whose every declaration is sound starts.
	out, code := runMistaken(t, path)
	require.Zero(t, code, out)

	write(filepath.Join(path, "cmd", "mistaken", "twice.go"), `package main

import "gitlab.com/phpboyscout/go-tool-base/pkg/props"

func init() { props.DeclareLinks("forge-", "github") }
`)

	out, code = runMistaken(t, path)
	assert.Equal(t, 2, code, out)
	assert.Contains(t, out, `this tool was built with a mistake in its start-up code: "forge-github": features: feature is already declared`)
	assert.NotContains(t, out, "goroutine")

	// The generated key test, with a mistake recorded as an unreadable key would be.
	write(filepath.Join(keys, "readers_test.go"), `package trustkeys

import "io/fs"

func init() { orRefuse[string](nil, fs.ErrPermission) }
`)

	cmd := exec.CommandContext(t.Context(), "go", "test", "-run", "TestTrustKeys_NoKeyEmbeddedTwice", "./internal/trustkeys/")
	cmd.Dir = path
	tested, err := cmd.CombinedOutput()
	require.Error(t, err, string(tested))
	assert.Contains(t, string(tested), "start-up code: permission denied")
}

func runMistaken(t *testing.T, path string) (string, int) {
	t.Helper()

	bin := filepath.Join(t.TempDir(), "mistaken")
	runGo(t, path, "build", "-buildvcs=false", "-o", bin, "./cmd/mistaken")

	var out bytes.Buffer

	cmd := exec.CommandContext(t.Context(), bin, "--help")
	cmd.Stdout, cmd.Stderr = &out, &out
	_ = cmd.Run()

	return out.String(), cmd.ProcessState.ExitCode()
}
