package config

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	cfg "gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go/output"
	ocobra "gitlab.com/phpboyscout/go/output/cobra"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// NewCmdUnset returns the "config unset <key>" subcommand — the inverse of
// "config set". It removes a single dot-notation key from the user's writable
// config file, re-validates the result, and persists atomically only if valid.
func NewCmdUnset(props *p.Props) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove a configuration value",
		Long: `Remove a single configuration value by its dot-notation key.

Only the writable config file layer is affected — values coming from
environment variables or flags are not file-backed and cannot be unset. The
result is re-validated (layered over the tool's embedded defaults, exactly as
"config validate" resolves it) before it is written: removing a key the
defaults supply simply falls back to the shipped default, while a removal
that would leave the resolved configuration invalid is refused and leaves the
file untouched.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := args[0]

			if props.Config == nil {
				return errors.New("no configuration loaded")
			}

			// Only file-sourced keys count — the file layer is the only one
			// unset can affect. A key that exists solely via env/flag is
			// refused rather than silently "succeeding". Origin reports the
			// winning layer and Shadowed every other layer defining the key,
			// so a file value hidden under an env override still qualifies.
			if !fileBacked(props.Config.View(), key) {
				return errors.Newf("config key %q not found", key)
			}

			trust := watchTrust(props)

			if err := persistUnset(cmd.Context(), props, key); err != nil {
				return err
			}

			trust.report(cmd.ErrOrStderr(), props)

			if ocobra.IsJSONOutput(cmd) {
				return ocobra.Emit(cmd, output.Response{
					Status:  output.StatusSuccess,
					Command: "config unset",
					Data:    map[string]string{"key": key},
				})
			}

			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "unset %s\n", key)

			return nil
		},
	}

	return cmd
}

// persistUnset removes key from the user's config file. The candidate result
// is validated against the base schema first, so an unset can never leave the
// file in a state "config validate" would reject; the removal itself then goes
// through the store's Apply, which edits the document in place (comments
// survive) and publishes the new snapshot.
func persistUnset(ctx context.Context, props *p.Props, key string) error {
	_, settings, err := loadWritableSettings(props)
	if err != nil {
		return err
	}

	deleteNestedKey(settings, key, props.Config.View().CaseSensitiveKeys())

	if err := validateCandidate(ctx, props, settings); err != nil {
		return err
	}

	if _, err := props.Config.Apply(ctx, cfg.Remove(key)); err != nil {
		return errors.Wrap(err, "removing config value")
	}

	return nil
}

// validateCandidate checks a candidate config document against the base
// schema without mutating the live store. The candidate is layered over the
// tool's merged embedded defaults — the same resolution "config validate"
// checks — so removing a defaults-supplied key is not refused just because
// the bare file no longer carries it. It loads the layers into a throwaway
// store (which is never watched). Returns a descriptive error when invalid.
func validateCandidate(ctx context.Context, props *p.Props, settings map[string]any) error {
	schema, err := buildBaseSchema()
	if err != nil {
		return errors.Wrap(err, "failed to build validation schema")
	}

	// The in-memory layer reads YAML, whatever format the file is in.
	data, err := yaml.Marshal(settings)
	if err != nil {
		return errors.Wrap(err, "marshalling config")
	}

	var sources []cfg.NamedSource
	if defaults := setup.AssetDocument(props, setup.DefaultsAssetPath); len(defaults) > 0 {
		sources = append(sources, cfg.NamedSource{Name: "defaults", Content: defaults})
	}

	sources = append(sources, cfg.NamedSource{Name: "candidate", Content: data})

	candidate, err := cfg.NewStore(ctx, props.Tool.ResolvedConfigSpec().WithKeyCase([]cfg.StoreOption{cfg.WithReaders(sources...)})...)
	if err != nil {
		return errors.Wrap(err, "loading candidate configuration")
	}

	result := candidate.View().Validate(schema)
	if !result.Valid() {
		return errors.WithHintf(
			errors.Newf("resulting configuration is invalid:\n%s", result.Error()),
			"run `config validate` to inspect the current configuration",
		)
	}

	return nil
}

// deleteNestedKey removes a dot-path entry from a nested map, matching each
// segment as the Store does: exactly, or folded. When the path resolves
// through non-map nodes, the call is a no-op — the caller is asking to delete
// something that isn't there.
func deleteNestedKey(m map[string]any, dotPath string, caseSensitive bool) {
	parts := strings.Split(dotPath, ".")
	current := m

	for i, part := range parts {
		key := segmentKey(current, part, caseSensitive)

		if i == len(parts)-1 {
			delete(current, key)

			return
		}

		next, ok := current[key].(map[string]any)
		if !ok {
			return
		}

		current = next
	}
}

// segmentKey is the key in m that part names. A folded Store refuses a
// layer holding two keys that fold alike, so at most one matches.
func segmentKey(m map[string]any, part string, caseSensitive bool) string {
	if caseSensitive {
		return part
	}

	for k := range m {
		if strings.EqualFold(k, part) {
			return k
		}
	}

	return part
}

// loadWritableSettings resolves the writable config file and reads it into a
// nested map ready for mutation — the candidate document unset validates
// before applying the removal. It returns an empty (non-nil) map when the
// file does not yet exist.
func loadWritableSettings(props *p.Props) (string, map[string]any, error) {
	fs := writableFS(props)

	path := resolveWritableConfigPath(props)
	if path == "" {
		return "", nil, errors.New("could not resolve a writable config path")
	}

	codec, err := fileCodec(props, path)
	if err != nil {
		return "", nil, err
	}

	settings := map[string]any{}
	if data, rerr := afero.ReadFile(fs, path); rerr == nil {
		if settings, err = setup.DecodeConfig(codec, path, data); err != nil {
			return "", nil, errors.Wrapf(err, "parsing existing config %q", path)
		}
	}

	return path, settings, nil
}
