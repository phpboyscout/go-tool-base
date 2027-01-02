package generator

import (
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
)

// readArgNames reads the labels back out of a command's Use, by comparing it
// with the usage gtb renders for the validator. It reports false for a usage
// line gtb would not have rendered, where nothing can be said about the labels
// (spec 0229 D4).
func readArgNames(use, args string) ([]string, bool) {
	generic := templates.UsageWords(args, nil)
	if len(generic) == 0 {
		return nil, false
	}

	fields := strings.Fields(use)
	if len(fields) != len(generic)+1 {
		return nil, false
	}

	words := fields[1:]

	var names []string

	for i, word := range words {
		if word == generic[i] {
			break
		}

		names = append(names, strings.TrimSuffix(strings.Trim(word, "<>[]"), "..."))
	}

	if ValidateArgNames(names, args) != nil || !slices.Equal(words, templates.UsageWords(args, names)) {
		return nil, false
	}

	return names, true
}

// keepUnreadArgNames keeps old's labels where cmd's usage line couldn't be
// read, unless the validator no longer has room for them: the manifest would
// then be invalid.
func (g *Generator) keepUnreadArgNames(old ManifestCommand, cmd *ManifestCommand) {
	read := cmd.argNamesRead
	cmd.argNamesRead = false

	if read || len(old.ArgNames) == 0 {
		return
	}

	if err := ValidateArgNames(old.ArgNames, cmd.Args); err != nil {
		g.props.Logger.Warn("dropping a command's argument names: its validator has no room for them",
			"command", cmd.Name, "names", strings.Join(old.ArgNames, ", "), "validator", cmd.Args)

		return
	}

	cmd.ArgNames = old.ArgNames
}
