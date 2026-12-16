package generate

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/internal/formpage"
	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/pluginkeys"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

var (
	// ErrPluginKeyWithoutPlugins is --plugin-key on a project that does not
	// host plugins.
	ErrPluginKeyWithoutPlugins = errors.NewSentinel("gtb.generate.plugin_key_without_plugins",
		"--plugin-key needs the plugins feature")
	// ErrPrivateKeyInProject is a private key sigillum would write inside the
	// new project, where it could be committed.
	ErrPrivateKeyInProject = errors.NewSentinel("gtb.generate.private_key_in_project",
		"the private key must be written outside the project")
)

// The ways the generate offer can make a plugin key (spec 0223 D70).
const (
	keyMintKMS  = "kms"
	keyMintPEM  = "pem"
	keyGenerate = "generate"
	keySkip     = "skip"
)

const sigillum = "sigillum"

// pluginKeyChoice is the author's answer to the generate offer.
type pluginKeyChoice struct {
	How           string
	KeyID         string
	PrivateOutput string
	Email         string
}

// pluginKeyRunner runs sigillum. Tests replace both functions.
type pluginKeyRunner struct {
	lookPath func(string) (string, error)
	command  func(ctx context.Context, name string, args ...string) *exec.Cmd
}

func (r pluginKeyRunner) orDefault() pluginKeyRunner {
	if r.lookPath == nil {
		r.lookPath = exec.LookPath
	}

	if r.command == nil {
		r.command = exec.CommandContext
	}

	return r
}

// sigillumRuns are the sigillum invocations that make the chosen key, the
// minted public half last, at outDir/plugin-key.asc.
func sigillumRuns(c pluginKeyChoice, tool, outDir string) [][]string {
	name := tool + " plugins"
	mint := func(backend, keyID string) []string {
		return []string{"keys", "mint", "--backend", backend, "--key-id", keyID,
			"--name", name, "--email", c.Email, "--output", filepath.Join(outDir, "plugin-key.asc")}
	}

	switch c.How {
	case keyMintKMS:
		return [][]string{mint("aws-kms", c.KeyID)}
	case keyMintPEM:
		return [][]string{mint("local", c.KeyID)}
	case keyGenerate:
		return [][]string{
			{"keys", "generate", "--algorithm", "rsa", "--name", name, "--email", c.Email,
				"--output", filepath.Join(outDir, "generated.asc"), "--private-output", c.PrivateOutput},
			mint("local", c.PrivateOutput),
		}
	}

	return nil
}

// checkPrivateOutput refuses a private key path inside the project.
func checkPrivateOutput(project, private string) error {
	inside, err := generator.Within(project, private)
	if err != nil {
		return err
	}

	if inside {
		return errors.Wrapf(ErrPrivateKeyInProject, "%s is under %s", private, project)
	}

	return nil
}

// makePluginKey runs sigillum for the choice and returns the minted public key.
func (r pluginKeyRunner) makePluginKey(ctx context.Context, c pluginKeyChoice, tool string, stderr io.Writer) ([]byte, error) {
	outDir, err := os.MkdirTemp("", "gtb-plugin-key-")
	if err != nil {
		return nil, errors.Wrap(err, "creating a directory for the plugin key")
	}

	defer func() { _ = os.RemoveAll(outDir) }()

	for _, args := range sigillumRuns(c, tool, outDir) {
		cmd := r.command(ctx, sigillum, args...)
		cmd.Stdout = stderr
		cmd.Stderr = stderr

		if err := cmd.Run(); err != nil {
			return nil, errors.Wrapf(err, "sigillum %s %s", args[0], args[1])
		}
	}

	key, err := os.ReadFile(filepath.Join(outDir, "plugin-key.asc"))
	if err != nil {
		return nil, errors.Wrap(err, "reading the minted plugin key")
	}

	if _, err := pluginkeys.Public(key); err != nil {
		return nil, err
	}

	return key, nil
}

func (o *SkeletonOptions) pluginsSelected() bool {
	return slices.Contains(o.Features, string(pluginfeature.ID))
}

// needsPluginKey: a host that runs plugins unchecked refuses none for want of
// a key.
func (o *SkeletonOptions) needsPluginKey() bool {
	return o.pluginsSelected() &&
		o.FeatureOptions[string(pluginfeature.ID)][pluginfeature.OptionVerification] != pluginfeature.VerificationOff
}

// readPluginKeys reads the --plugin-key files, checking each is one public key.
func (o *SkeletonOptions) readPluginKeys(fs afero.Fs) (map[string][]byte, error) {
	if len(o.PluginKeys) == 0 {
		return nil, nil
	}

	if !o.pluginsSelected() {
		return nil, ErrPluginKeyWithoutPlugins
	}

	return generator.ReadPluginKeys(fs, o.PluginKeys)
}

// resolvePluginKeys settles the keys a new plugin host embeds: the
// --plugin-key files, or one sigillum makes on the author's choice. An empty
// result leaves the host keyless, which Run warns about (spec 0223 D70).
func (o *SkeletonOptions) resolvePluginKeys(ctx context.Context, p *props.Props) (map[string][]byte, error) {
	keys, err := o.readPluginKeys(p.FS)
	if err != nil || len(keys) > 0 || !o.canOfferPluginKey(p) {
		return keys, err
	}

	return o.offerPluginKey(ctx, p)
}

// canOfferPluginKey: the offer needs a person to answer it and sigillum to
// run, and a dry run makes nothing.
func (o *SkeletonOptions) canOfferPluginKey(p *props.Props) bool {
	if !o.needsPluginKey() || o.shared.dryRun() || !promptable(p) || isCIEnv(p) {
		return false
	}

	_, err := o.pluginKeys.orDefault().lookPath(sigillum)

	return err == nil
}

func (o *SkeletonOptions) offerPluginKey(ctx context.Context, p *props.Props) (map[string][]byte, error) {
	choice, err := o.askPluginKey(ctx, p)
	if err != nil || choice.How == keySkip {
		return nil, err
	}

	if choice.How == keyGenerate {
		if err := checkPrivateOutput(o.Path, choice.PrivateOutput); err != nil {
			return nil, err
		}
	}

	key, err := o.pluginKeys.orDefault().makePluginKey(ctx, choice, o.Name, p.GetIO().Err())
	if err != nil {
		return nil, err
	}

	return map[string][]byte{"plugin-key.asc": key}, nil
}

func (o *SkeletonOptions) askPluginKey(ctx context.Context, p *props.Props) (pluginKeyChoice, error) {
	home, _ := os.UserHomeDir()
	c := pluginKeyChoice{How: keyMintKMS, PrivateOutput: filepath.Join(home, "."+o.Name+"-plugin-key.pem")}

	how := huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().
			Title("Plugin key (preview)").
			Description("The tool checks every plugin's signature against this key. sigillum is on your PATH, so gtb can make it now.").
			Options(
				huh.NewOption("Mint from an existing AWS KMS key", keyMintKMS),
				huh.NewOption("Mint from an existing PEM private key", keyMintPEM),
				huh.NewOption("Generate a local RSA key, then mint (the private half is written unencrypted)", keyGenerate),
				huh.NewOption("Skip: the tool refuses every plugin until a key is embedded", keySkip),
			).
			Value(&c.How),
	))

	if err := runForm(ctx, p, how); err != nil || c.How == keySkip {
		return c, err
	}

	return c, runForm(ctx, p, huh.NewForm(huh.NewGroup(o.pluginKeyFields(&c)...)))
}

// pluginKeyFields are the questions the chosen way of making the key needs.
func (o *SkeletonOptions) pluginKeyFields(c *pluginKeyChoice) []huh.Field {
	required := func(what string) func(string) error {
		return func(s string) error {
			if strings.TrimSpace(s) == "" {
				return errors.Newf("%s is required", what)
			}

			return nil
		}
	}

	var fields []huh.Field

	switch c.How {
	case keyMintKMS:
		fields = append(fields, huh.NewInput().Title("AWS KMS key").Description("Key id, ARN or alias").
			Validate(formpage.ValidateAnswer(&c.KeyID, required("the key"))).Value(&c.KeyID))
	case keyMintPEM:
		fields = append(fields, huh.NewInput().Title("PEM private key").Description("Path to the existing private key").
			Validate(formpage.ValidateAnswer(&c.KeyID, required("the path"))).Value(&c.KeyID))
	case keyGenerate:
		fields = append(fields, huh.NewInput().Title("Private key file").
			Description("Written unencrypted, outside the project. Move it to offline storage.").
			Validate(formpage.ValidateAnswer(&c.PrivateOutput, func(s string) error { return checkPrivateOutput(o.Path, s) })).
			Value(&c.PrivateOutput))
	}

	return append(fields, huh.NewInput().Title("Plugin key email").
		Description("The key's user ID, and where the tool looks it up over WKD.").
		Validate(formpage.ValidateAnswer(&c.Email, func(s string) error {
			if err := required("the email")(s); err != nil {
				return err
			}

			return generator.ValidateSigningExternalKeyEmail(s)
		})).
		Value(&c.Email))
}

// reportKeylessHost warns that a new host has no plugin key and prints the
// commands to make one.
func (o *SkeletonOptions) reportKeylessHost(p *props.Props, w io.Writer) {
	p.Logger.Warn("The plugin host has no plugin key, so it refuses every plugin until one is embedded.")

	_, _ = fmt.Fprint(w, generator.PluginKeyCommands(o.Name, "", "", ""))
}
