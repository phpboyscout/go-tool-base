package config

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/output"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// configEntry represents a single resolved config key/value pair.
type configEntry struct {
	Key   string `json:"key"   yaml:"key"   table:"KEY,sortable"`
	Value string `json:"value" yaml:"value" table:"VALUE"`
}

// NewCmdList returns the "config list" subcommand. A nil masker
// means the one the config command uses.
func NewCmdList(props *p.Props, masker *Masker) *cobra.Command {
	masker = orToolMasker(props, masker)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all configuration values",
		Long: `Display every resolved configuration key and its value in dot-notation.

Useful for inspecting the effective configuration after merging flags, env
vars, file config, and defaults. Sensitive values are masked by default.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if props.Config == nil {
				return errors.New("no configuration loaded")
			}

			entries := flattenSettings(props.Config.Snapshot().Values(), "", masker)

			slices.SortFunc(entries, func(a, b configEntry) int {
				return cmp.Compare(a.Key, b.Key)
			})

			format, _ := cmd.Flags().GetString("output")
			tw := output.New(output.WithWriter(cmd.OutOrStdout()), output.WithFormat(output.Format(format)))

			return tw.Table(entries)
		},
	}

	return cmd
}

// flattenSettings recursively flattens a nested map into dot-notation configEntry slice.
func flattenSettings(m map[string]any, prefix string, masker *Masker) []configEntry {
	entries := make([]configEntry, 0, len(m))

	for k, v := range m {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}

		switch val := v.(type) {
		case map[string]any:
			entries = append(entries, flattenSettings(val, key, masker)...)
		default:
			entries = append(entries, configEntry{
				Key:   key,
				Value: fmt.Sprintf("%v", masker.MaskTree(key, val)),
			})
		}
	}

	return entries
}
