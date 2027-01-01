package steps_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/cucumber/godog"

	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go-tool-base/cli/test/e2e/support"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"

	minisign "gitlab.com/phpboyscout/go/signing-minisign"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"
)

// The variables the e2e binary reads its plugin trust from (cli/cmd/e2e/plugins.go).
const (
	pluginKeyEnv       = "GTB_E2E_PLUGIN_KEY"
	pluginAuthorityEnv = "GTB_E2E_PLUGIN_AUTHORITY"
)

type pluginWorldKey struct{}

// pluginWorld is the plugin key a scenario's binary was built with, and a
// stranger's key it was not (spec 0223 D60).
type pluginWorld struct {
	key      *openpgp.Entity
	stranger *openpgp.Entity
}

func initPluginSteps(ctx *godog.ScenarioContext) {
	ctx.Step(`^the tool is built with a test plugin key$`, theToolIsBuiltWithATestPluginKey)
	ctx.Step(`^a plugin "([^"]*)" signed by the (plugin|stranger's) key$`, aPluginSignedBy)
	ctx.Step(`^a new build of the plugin "([^"]*)" signed by the plugin key$`, aNewBuildOfThePlugin)
	ctx.Step(`^a revocation list beside the plugin "([^"]*)" revokes the plugin key$`, aRevocationListBesideThePlugin)
	ctx.Step(`^a revocation list beside the plugin "([^"]*)" revokes its build$`, aRevocationListRevokesTheBuild)
	ctx.Step(`^a revocation list beside the plugin "([^"]*)" revokes version "([^"]*)" of the tool$`, aRevocationListRevokesTheVersion)
	ctx.Step(`^the noddy plugin is installed, built to refuse a revoked version of the tool$`, theCheckingNoddyPluginIsInstalled)
	ctx.Step(`^the noddy plugin is installed signed by the plugin key$`, theNoddyPluginIsInstalled)
	ctx.Step(`^the noddy plugin is installed unsigned$`, theNoddyPluginIsInstalledUnsigned)
	ctx.Step(`^the gtb binary is built with plugin verification off$`, theBinaryIsBuiltUnverified)
	ctx.Step(`^I run the noddy plugin directly$`, iRunTheNoddyPluginDirectly)
	ctx.Step(`^the trust record for "([^"]*)" approves no secrets$`, theTrustRecordApprovesNoSecrets)
	ctx.Step(`^the trust record for "([^"]*)" pins the "([^"]*)" transport$`, theTrustRecordPinsTheTransport)
	ctx.Step(`^the file "([^"]*)" in the project directory contains "([^"]*)"$`, theProjectFileContains)
	ctx.Step(`^stdout names a file that is gone$`, stdoutNamesAFileThatIsGone)
	ctx.Step(`^the gtb binary is running the noddy plugin's serve command$`, theBinaryIsRunningNoddyServe)
}

func getPluginWorld(ctx context.Context) (*pluginWorld, error) {
	pw, ok := ctx.Value(pluginWorldKey{}).(*pluginWorld)
	if !ok {
		return nil, fmt.Errorf("no test plugin key: start the scenario with \"the tool is built with a test plugin key\"")
	}

	return pw, nil
}

func theToolIsBuiltWithATestPluginKey(ctx context.Context) (context.Context, error) {
	key, err := newReleaseEntity("Test Plugin Key")
	if err != nil {
		return ctx, err
	}

	stranger, err := newReleaseEntity("Stranger's Key")
	if err != nil {
		return ctx, err
	}

	pub, err := armoredPublicKey(key)
	if err != nil {
		return ctx, err
	}

	w := getCLIWorld(ctx)
	if w.envVars == nil {
		w.envVars = make(map[string]string)
	}

	w.envVars[pluginKeyEnv] = pub

	return context.WithValue(ctx, pluginWorldKey{}, &pluginWorld{key: key, stranger: stranger}), nil
}

// pluginPath is where the binary, whose tool is gtb and whose HOME is the
// scenario's config directory, finds a plugin.
func pluginPath(ctx context.Context, name string) string {
	return filepath.Join(getCLIWorld(ctx).configDir, ".gtb", "plugins", "gtb-"+name)
}

func aPluginSignedBy(ctx context.Context, name, signer string) error {
	pw, err := getPluginWorld(ctx)
	if err != nil {
		return err
	}

	key := pw.key
	if signer == "stranger's" {
		key = pw.stranger
	}

	return installBuild(ctx, name, "build 1", key)
}

func aNewBuildOfThePlugin(ctx context.Context, name string) error {
	pw, err := getPluginWorld(ctx)
	if err != nil {
		return err
	}

	return installBuild(ctx, name, "build 2", pw.key)
}

// installBuild installs the test plugin as name, with marker appended so each
// build has its own digest, and signs it. Trusting a plugin launches it to
// record its commands (spec 0223 D45), so a build must be one that runs.
func installBuild(ctx context.Context, name, marker string, key *openpgp.Entity) error {
	built, err := support.PluginBinaryPath(ctx, name)
	if err != nil {
		return err
	}

	path := pluginPath(ctx, name)

	if err := copyPlugin(built, path); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}

	if _, err := f.WriteString(marker); err != nil {
		_ = f.Close()

		return err
	}

	if err := f.Close(); err != nil {
		return err
	}

	return signPlugin(path, key)
}

// theNoddyPluginIsInstalled puts the real test plugin (cli/cmd/e2e/noddy) in
// the plugin directory, signed by the scenario's plugin key.
func theNoddyPluginIsInstalled(ctx context.Context) error {
	built, err := support.PluginBinaryPath(ctx, "noddy")
	if err != nil {
		return err
	}

	return installNoddy(ctx, built)
}

// checkingNoddy is noddy with the run's authority built in.
var checkingNoddy = sync.OnceValues(func() (string, error) {
	authority, err := revocationAuthority()
	if err != nil {
		return "", err
	}

	return support.CheckingPluginBinaryPath(authority.public)
})

func theCheckingNoddyPluginIsInstalled(ctx context.Context) error {
	built, err := checkingNoddy()
	if err != nil {
		return err
	}

	return installNoddy(ctx, built)
}

func installNoddy(ctx context.Context, built string) error {
	pw, err := getPluginWorld(ctx)
	if err != nil {
		return err
	}

	path := pluginPath(ctx, "noddy")
	if err := copyPlugin(built, path); err != nil {
		return err
	}

	return signPlugin(path, pw.key)
}

func theNoddyPluginIsInstalledUnsigned(ctx context.Context) error {
	built, err := support.PluginBinaryPath(ctx, "noddy")
	if err != nil {
		return err
	}

	return copyPlugin(built, pluginPath(ctx, "noddy"))
}

// theBinaryIsBuiltUnverified selects the second e2e build, whose host has
// plugin verification off (spec 0223 D60).
func theBinaryIsBuiltUnverified(ctx context.Context) (context.Context, error) {
	path, err := support.UnverifiedBinaryPath()
	if err != nil {
		return ctx, err
	}

	getCLIWorld(ctx).binaryPath = path

	return ctx, nil
}

func copyPlugin(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}

	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()

	dst, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}

	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()

		return err
	}

	return dst.Close()
}

// signPlugin writes the detached signature beside the plugin at path.
func signPlugin(path string, key *openpgp.Entity) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var sig bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&sig, key, bytes.NewReader(content), nil); err != nil {
		return err
	}

	return os.WriteFile(path+".sig", sig.Bytes(), 0o600)
}

// aRevocationListBesideThePlugin revokes the plugin key.
func aRevocationListBesideThePlugin(ctx context.Context, name string) error {
	pw, err := getPluginWorld(ctx)
	if err != nil {
		return err
	}

	revoked, err := fingerprint(pw.key)
	if err != nil {
		return err
	}

	return putRevocationList(ctx, name, revocation.List{Keys: []revocation.Key{{Fingerprint: revoked, Since: revokedAt()}}})
}

// aRevocationListRevokesTheBuild revokes only the plugin's installed build.
func aRevocationListRevokesTheBuild(ctx context.Context, name string) error {
	binary, err := os.ReadFile(pluginPath(ctx, name))
	if err != nil {
		return err
	}

	return putRevocationList(ctx, name, revocation.List{
		Builds: []revocation.Build{{Digest: pluginhost.Digest(binary), Since: revokedAt()}},
	})
}

// aRevocationListRevokesTheVersion revokes a version of the tool, which only a
// plugin's own check acts on (spec 0223 D84).
func aRevocationListRevokesTheVersion(ctx context.Context, name, version string) error {
	return putRevocationList(ctx, name, revocation.List{
		HostVersions: []revocation.HostVersion{{Version: version, Since: revokedAt()}},
	})
}

func revokedAt() time.Time { return time.Now().Add(-time.Hour).UTC().Truncate(time.Second) }

type listAuthority struct {
	public  string
	private ed25519.PrivateKey
}

// revocationAuthority is the run's one authority, since a plugin that checks
// its host has the public half built in.
var revocationAuthority = sync.OnceValues(func() (listAuthority, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return listAuthority{}, err
	}

	key, err := minisign.NewPublicKey(pub)
	if err != nil {
		return listAuthority{}, err
	}

	return listAuthority{public: key.Encode(), private: priv}, nil
})

// putRevocationList signs list with the run's authority, which the binary is
// then built to trust, and puts it beside the plugin, where an offline host
// finds it (spec 0223 D65).
func putRevocationList(ctx context.Context, name string, list revocation.List) error {
	authority, err := revocationAuthority()
	if err != nil {
		return err
	}

	list.Schema, list.Tool, list.Epoch, list.IssuedAt = revocation.Schema, "gtb", 1, time.Now()

	signed, sig, err := revocation.Sign(authority.private, list, nil)
	if err != nil {
		return err
	}

	getCLIWorld(ctx).envVars[pluginAuthorityEnv] = authority.public

	listPath, sigPath := pluginhost.RevocationFiles(pluginPath(ctx, name))
	if err := os.WriteFile(listPath, signed, 0o600); err != nil {
		return err
	}

	return os.WriteFile(sigPath, sig, 0o600)
}

// iRunTheNoddyPluginDirectly runs the installed plugin as a person would,
// without its host (spec 0223 D3).
func iRunTheNoddyPluginDirectly(ctx context.Context) {
	w := getCLIWorld(ctx)

	cmd := exec.CommandContext(ctx, pluginPath(ctx, "noddy"), "echo", "hello") //nolint:gosec // test-only: the scenario's own plugin
	cmd.Stdin = strings.NewReader("")

	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	w.stdout, w.stderr, w.exitCode = stdout.String(), stderr.String(), 0

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		w.exitCode = exitErr.ExitCode()
	} else if err != nil {
		w.exitCode = -1
	}
}

// theBinaryIsRunningNoddyServe starts "noddy serve" as a signal fixture, with
// the plugin scenario's home and plugin key.
func theBinaryIsRunningNoddyServe(ctx context.Context) (context.Context, error) {
	cw := getCLIWorld(ctx)
	sw := getSignalWorld(ctx)

	sw.home = cw.configDir
	for k, v := range cw.envVars {
		sw.env = append(sw.env, k+"="+v)
	}

	return startSignalFixture(ctx, "noddy serve", false)
}

// theTrustFileApprovesTheSecret adds key to the plugin's approved_secrets in
// the user's trust file, as a person editing it would (spec 0223 D35).
func theTrustRecordApprovesNoSecrets(ctx context.Context, name string) error {
	return editTrustRecord(ctx, name, func(r *pluginhost.Record) { r.ApprovedSecrets = nil })
}

func theTrustRecordPinsTheTransport(ctx context.Context, name, transport string) error {
	return editTrustRecord(ctx, name, func(r *pluginhost.Record) { r.Transport = pluginhost.Transport(transport) })
}

func theProjectFileContains(ctx context.Context, name, want string) error {
	data, err := os.ReadFile(filepath.Join(getCLIWorld(ctx).projectDir, name))
	if err != nil {
		return err
	}

	if !strings.Contains(string(data), want) {
		return fmt.Errorf("%s does not contain %q:\n%s", name, want, data)
	}

	return nil
}

func stdoutNamesAFileThatIsGone(ctx context.Context) error {
	path := strings.TrimSpace(getCLIWorld(ctx).stdout)
	if !filepath.IsAbs(path) {
		return fmt.Errorf("stdout is not a path: %q", path)
	}

	_, err := os.Stat(path)
	if err == nil {
		return fmt.Errorf("%s is still there", path)
	}

	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
}

func editTrustRecord(ctx context.Context, name string, edit func(*pluginhost.Record)) error {
	path := filepath.Join(getCLIWorld(ctx).configDir, ".gtb", "plugins.yaml")

	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var file pluginhost.TrustFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return err
	}

	record, ok := file.Plugins[name]
	if !ok {
		return fmt.Errorf("%s has no trust record: trust it first", name)
	}

	edit(&record)
	file.Plugins[name] = record

	out, err := yaml.Marshal(&file)
	if err != nil {
		return err
	}

	return os.WriteFile(path, out, 0o600)
}
