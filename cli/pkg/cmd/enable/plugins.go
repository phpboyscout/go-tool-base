package enable

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"

	icmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

var (
	// ErrPluginFlags is a gtb enable plugins invocation whose flags cannot
	// hold together.
	ErrPluginFlags = errors.NewSentinel("gtb.enable.plugin_flags", "conflicting plugin flags")
	// ErrPluginKeyEmail is a key source that needs a WKD address the plugin
	// keys cannot give, or --email naming another one.
	ErrPluginKeyEmail = errors.NewSentinel("gtb.enable.plugin_key_email",
		"the plugin keys give no WKD address for this key source")
)

type pluginsOptions struct {
	Path            string
	PublicKeys      []string
	Partners        []string
	Endorsements    []string
	KeySource       string
	AllowUnverified bool
	NoKey           bool
	Email           string
	Backend         string
	KeyID           string
}

// NewCmdEnablePlugins returns `gtb enable plugins`: it makes the project a
// plugin host and embeds its plugin keys and partners (spec 0223 D57, D67,
// D68, D72).
func NewCmdEnablePlugins(p *props.Props) *setup.Command {
	opts := pluginsOptions{}

	cmd := &cobra.Command{
		Use:   "plugins",
		Short: "Make the project a plugin host (preview)",
		Long: `Make a generated project a plugin host, and embed the keys its plugins are
signed with. Plugins are a preview: the plugin transport's credentials are
still under review.

--public-key copies a plugin key (an armored OpenPGP public key) into
internal/trustkeys/plugins/. --partner adds a partner whose plugins also run,
with --endorsement, the plugin key's detached signature over the partner key's
fingerprint; give them in pairs. Every file is checked before anything is
written. A re-run adds keys and partners and keeps the ones already there; a
file already embedded with other content is refused.

The key source and verification are fixed when the tool is built.
--key-source external or both also checks the key published over WKD, at the
one email every plugin key carries. --allow-unverified builds a host that runs
any plugin, and says so on every run. --no-key confirms a host with no plugin
key, which needs --allow-unverified.

gtb mints nothing. With no plugin key it prints the sigillum commands that
make one; --backend, --key-id and --email fill them in.`,
		Example: `  gtb enable plugins --public-key plugin-key.asc
  gtb enable plugins --public-key plugin-key.asc --key-source both
  gtb enable plugins --partner acme.asc --endorsement acme.asc.endorsement
  gtb enable plugins --allow-unverified --no-key`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runEnablePlugins(cmd, p, &opts)
		},
	}

	f := cmd.Flags()
	f.StringVarP(&opts.Path, "path", "p", ".", "Path to project root")
	f.StringArrayVar(&opts.PublicKeys, "public-key", nil, "A plugin key to embed: an armored OpenPGP public key file; repeatable")
	f.StringArrayVar(&opts.Partners, "partner", nil, "A partner key to embed, named after its file; repeatable, each with --endorsement")
	f.StringArrayVar(&opts.Endorsements, "endorsement", nil, "The plugin key's endorsement of the --partner in the same position")
	f.StringVar(&opts.KeySource, "key-source", props.PluginKeySourceDefault, "Where plugin keys are trusted from: embedded, external or both")
	f.BoolVar(&opts.AllowUnverified, "allow-unverified", false, "Build a host that runs plugins without checking who signed them")
	f.BoolVar(&opts.NoKey, "no-key", false, "Confirm a host with no plugin key; needs --allow-unverified")
	f.StringVar(&opts.Email, "email", "", "The plugin key's email, checked against the keys and printed into the sigillum commands")
	f.StringVar(&opts.Backend, "backend", "", "sigillum backend for the printed mint command: "+strings.Join(generator.SigningBackends(), " or "))
	f.StringVar(&opts.KeyID, "key-id", "", "Key id, ARN or PEM path for the printed mint command")

	return setup.Wrap("", cmd)
}

func runEnablePlugins(cmd *cobra.Command, p *props.Props, opts *pluginsOptions) error {
	opts.Path = icmd.ResolveProjectPath(p, opts.Path)
	gen := generator.New(p, &generator.Config{Path: opts.Path, Overwrite: "allow"})

	setOptions, err := pluginOptionFlags(cmd, opts)
	if err != nil {
		return err
	}

	current, err := gen.FeatureOptions(string(pluginfeature.ID))
	if err != nil {
		return err
	}

	merged := current
	for k, v := range setOptions {
		merged[k] = v
	}

	change, err := readPluginKeyChange(p.FS, opts)
	if err != nil {
		return err
	}

	plan, err := gen.PlanPluginKeys(change)
	if err != nil {
		return err
	}

	email, err := checkPluginKeys(opts, merged, plan)
	if err != nil {
		return err
	}

	if err := plan.Write(); err != nil {
		return err
	}

	if err := gen.EnableFeatureWithOptions(cmd.Context(), string(pluginfeature.ID), setOptions); err != nil {
		return err
	}

	m, err := gen.LoadManifest()
	if err != nil {
		return err
	}

	reportEnablePlugins(cmd.OutOrStdout(), p, opts, pluginReport{
		tool: m.Properties.Name, options: merged, added: plan.Added, keys: len(plan.Keys), email: email,
	})

	return nil
}

// pluginOptionFlags are the feature options the flags given set.
func pluginOptionFlags(cmd *cobra.Command, opts *pluginsOptions) (map[string]string, error) {
	set := map[string]string{}

	if cmd.Flags().Changed("key-source") {
		if !validKeySources[opts.KeySource] {
			return nil, errors.Wrapf(ErrInvalidKeySource, "%q", opts.KeySource)
		}

		set[pluginfeature.OptionKeySource] = opts.KeySource
	}

	if cmd.Flags().Changed("allow-unverified") {
		set[pluginfeature.OptionVerification] = pluginfeature.VerificationOn
		if opts.AllowUnverified {
			set[pluginfeature.OptionVerification] = pluginfeature.VerificationOff
		}
	}

	return set, checkPluginFlags(cmd, opts)
}

func checkPluginFlags(cmd *cobra.Command, opts *pluginsOptions) error {
	switch {
	case cmd.Flags().Changed("backend") && !slices.Contains(generator.SigningBackends(), opts.Backend):
		return errors.Wrapf(ErrInvalidBackend, "%q (available: %s)", opts.Backend, strings.Join(generator.SigningBackends(), ", "))
	case len(opts.Partners) != len(opts.Endorsements):
		return errors.WithHint(errors.Wrapf(ErrPluginFlags, "%d --partner and %d --endorsement", len(opts.Partners), len(opts.Endorsements)),
			"Give each --partner its --endorsement, in the same order.")
	case opts.NoKey && (len(opts.PublicKeys) > 0 || len(opts.Partners) > 0):
		return errors.Wrap(ErrPluginFlags, "--no-key cannot embed a key")
	}

	return nil
}

func readPluginKeyChange(fs afero.Fs, opts *pluginsOptions) (generator.PluginKeyChange, error) {
	change := generator.PluginKeyChange{Keys: map[string][]byte{}}

	for _, src := range opts.PublicKeys {
		body, err := afero.ReadFile(fs, src)
		if err != nil {
			return change, errors.Wrapf(err, "reading plugin key %s", src)
		}

		name := generator.PluginKeyFileName(src)
		if _, dup := change.Keys[name]; dup {
			return change, errors.Wrapf(ErrPluginFlags, "two plugin keys are both named %s", name)
		}

		change.Keys[name] = body
	}

	for i, src := range opts.Partners {
		key, err := afero.ReadFile(fs, src)
		if err != nil {
			return change, errors.Wrapf(err, "reading partner key %s", src)
		}

		endorsement, err := afero.ReadFile(fs, opts.Endorsements[i])
		if err != nil {
			return change, errors.Wrapf(err, "reading endorsement %s", opts.Endorsements[i])
		}

		change.Partners = append(change.Partners, generator.PluginPartnerFiles{
			Name:        strings.TrimSuffix(filepath.Base(src), ".asc"),
			Key:         key,
			Endorsement: endorsement,
		})
	}

	return change, nil
}

// checkPluginKeys refuses a host its settings cannot run, and returns the
// plugin keys' shared email when they have one.
func checkPluginKeys(opts *pluginsOptions, options map[string]string, plan *generator.PluginKeyPlan) (string, error) {
	if err := checkNoKey(opts, options, len(plan.Keys)); err != nil {
		return "", err
	}

	if len(plan.Keys) == 0 {
		return "", nil
	}

	email, emailErr := plan.Email()

	if source := options[pluginfeature.OptionKeySource]; source != props.PluginKeySourceDefault && emailErr != nil {
		return "", errors.WithHint(errors.Wrapf(ErrPluginKeyEmail, "key source %s: %v", source, emailErr),
			"Mint the plugin keys with one shared --email, or keep the key source embedded.")
	}

	if opts.Email != "" && emailErr == nil && !strings.EqualFold(opts.Email, email) {
		return "", errors.Wrapf(ErrPluginKeyEmail, "--email %s, but the plugin keys carry %s", opts.Email, email)
	}

	return email, nil
}

func checkNoKey(opts *pluginsOptions, options map[string]string, keys int) error {
	switch {
	case !opts.NoKey:
		return nil
	case keys > 0:
		return errors.Wrapf(ErrPluginFlags, "--no-key, but the project already embeds %d plugin key(s)", keys)
	case options[pluginfeature.OptionVerification] != pluginfeature.VerificationOff:
		return errors.WithHint(errors.Wrap(ErrPluginFlags, "--no-key builds a host that checks plugins against no key"),
			"Add --allow-unverified to build a host that runs plugins unchecked, or embed a key with --public-key.")
	}

	return nil
}

type pluginReport struct {
	tool    string
	options map[string]string
	added   []string
	keys    int
	email   string
}

func reportEnablePlugins(w io.Writer, p *props.Props, opts *pluginsOptions, r pluginReport) {
	p.Logger.Warn("Plugins are a preview: the plugin transport's credentials are still under review.")

	for _, path := range r.added {
		p.Logger.Info("Embedded " + path)
	}

	if r.options[pluginfeature.OptionVerification] == pluginfeature.VerificationOff {
		p.Logger.Warn("This host runs plugins without checking who signed them, and says so on every plugin run, in version and in doctor.")
	}

	email := opts.Email
	if email == "" {
		email = r.email
	}

	switch {
	case r.keys == 0 && opts.NoKey:
		return
	case r.keys == 0:
		p.Logger.Warn("The host has no plugin key, so every plugin is refused until one is embedded.")

		_, _ = fmt.Fprint(w, mintCommands(r.tool, opts, email))
	case r.options[pluginfeature.OptionKeySource] != props.PluginKeySourceDefault:
		_, _ = fmt.Fprint(w, wkdCommand(email))
	}
}

func mintCommands(tool string, opts *pluginsOptions, email string) string {
	backend := opts.Backend
	if backend == "" {
		backend = "aws-kms"
	}

	keyID := opts.KeyID
	if keyID == "" {
		keyID = "<key id, ARN or PEM path>"
	}

	if email == "" {
		email = "<plugins@your-domain>"
	}

	return fmt.Sprintf(`Make the plugin key with sigillum, then embed it:

  sigillum keys mint --backend %s --key-id %s \
      --name %q --email %s --output plugin-key.asc
  gtb enable plugins --public-key plugin-key.asc

`, backend, keyID, tool+" plugins", email) + wkdCommand(email)
}

func wkdCommand(email string) string {
	if email == "" {
		email = "<plugins@your-domain>"
	}

	return fmt.Sprintf(`For key source external or both, publish the key over WKD:

  sigillum keys wkd --domain <your-domain> --email %s \
      --output ./wkd-staging %s/*.asc

`, email, pluginfeature.TrustKeysDir)
}
