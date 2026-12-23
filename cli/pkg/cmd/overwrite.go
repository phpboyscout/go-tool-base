package cmd

import (
	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// OverwriteUsage is the usage text of every --overwrite flag on a command that
// changes an existing project.
const OverwriteUsage = "What to do with a file that was edited by hand: allow, deny, or ask"

// AddOverwriteFlag gives cmd the --overwrite flag. The default asks, which
// keeps the file when there is no terminal to ask on (spec 0234 D9).
func AddOverwriteFlag(cmd *cobra.Command, value *string) {
	cmd.Flags().StringVar(value, "overwrite", string(generator.OverwriteAsk), OverwriteUsage)
}

// NewGenerator returns a generator for the project at path that treats edited
// files as the --overwrite value says.
func NewGenerator(p *props.Props, path, overwrite string) (*generator.Generator, error) {
	mode, err := generator.ParseOverwriteMode(overwrite)
	if err != nil {
		return nil, err
	}

	return generator.New(p, &generator.Config{Path: path, Overwrite: mode}), nil
}
