package generator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
)

// The generated accessors are run against the files gtb wrote, so what the
// host reads, and the URL it checks before every fetch, is what gtb recorded.
func TestPluginRevocationAccessorsAsBuilt(t *testing.T) {
	t.Parallel()

	testutil.SkipIfNotIntegration(t, "generator", "generator_build")

	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("`go` not on PATH: %v", err)
	}

	authority := newListSigner(t)
	g, memFS := revocationProject(t, authority, true)
	manifest, signature := authority.list(t, 3)
	url := "https://keys.phpboyscout.uk/tool/plugin-revocations.json"

	change := planList(manifest, signature)
	change.URL = &url
	plan, err := g.PlanPluginRevocation(change)
	require.NoError(t, err)
	require.NoError(t, plan.Write())

	dir := t.TempDir()
	write := func(name string, body []byte) {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, body, 0o600))
	}

	for _, name := range []string{
		pluginfeature.RevocationAuthorityFile, pluginfeature.RevocationListFile,
		pluginfeature.RevocationSignatureFile, pluginfeature.RevocationURLFile,
	} {
		body, err := afero.ReadFile(memFS, revocationFile(name))
		require.NoError(t, err)
		write(filepath.Join(filepath.Base(pluginfeature.RevocationDir), name), body)
	}

	spec, err := pluginfeature.Feature{}.Spec(nil)
	require.NoError(t, err)

	for _, f := range spec.Files {
		rel, err := filepath.Rel("internal/trustkeys", f.Path)
		require.NoError(t, err)
		write(rel, []byte(f.Body))
	}

	local := localGoToolBasePath(t)
	write("go.mod", []byte(fmt.Sprintf("module example.org/trustkeys\n\ngo %s\n\nrequire gitlab.com/phpboyscout/go-tool-base v0.0.0\n\nreplace gitlab.com/phpboyscout/go-tool-base => %s\n",
		goDirective(t, local), local)))
	write("accessors_test.go", []byte(fmt.Sprintf(`package trustkeys

import (
	"bytes"
	"testing"

	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
)

func TestAccessors(t *testing.T) {
	if got := PluginRevocationListURL(); got != %q {
		t.Fatalf("URL: got %%q", got)
	}
	if err := pluginfeature.CheckRevocationURL(PluginRevocationListURL()); err != nil {
		t.Fatalf("the host refuses the URL gtb wrote: %%v", err)
	}
	if got := PluginRevocationAuthority(); got != %q {
		t.Fatalf("authority: got %%q", got)
	}
	if !bytes.Equal(PluginRevocationList(), []byte(%q)) {
		t.Fatal("the list is not the one gtb wrote")
	}
	if !bytes.Equal(PluginRevocationListSignature(), []byte(%q)) {
		t.Fatal("the signature is not the one gtb wrote")
	}
}
`, url, authority.public+"\n", manifest, signature)))

	cmd := exec.CommandContext(t.Context(), "go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")

	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func goDirective(t *testing.T, module string) string {
	t.Helper()

	mod, err := os.ReadFile(filepath.Join(module, "go.mod"))
	require.NoError(t, err)

	m := regexp.MustCompile(`(?m)^go (\S+)$`).FindSubmatch(mod)
	require.NotNil(t, m)

	return string(m[1])
}
