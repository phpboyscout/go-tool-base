package generator

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
)

// ErrCommandProtected is a command whose cmd.go a .gtb/ignore rule covers, so
// gtb may not rewrite it.
var ErrCommandProtected = errors.NewSentinel("gtb.generator.command_protected", "command is protected")

const commandsRoot = "pkg/cmd"

// protectionRule is the .gtb/ignore line that protects one command: the files
// in its folder, and not its subcommands (spec 0234 D7).
func protectionRule(commandPath string) string {
	return path.Join(commandsRoot, commandPath) + "/*"
}

func commandFileOf(commandPath string) string {
	return path.Join(commandsRoot, commandPath, "cmd.go")
}

// flaggedCommands are the paths of the commands that still carry the manifest's
// retired protected: true. gtb reads it until v1.0.
func flaggedCommands(commands []ManifestCommand) []string {
	var flagged []string

	var walk func(parent string, commands []ManifestCommand)

	walk = func(parent string, commands []ManifestCommand) {
		for _, c := range commands {
			at := path.Join(parent, c.Name)
			if c.Protected != nil && *c.Protected {
				flagged = append(flagged, at)
			}

			walk(at, c.Commands)
		}
	}

	walk("", commands)

	return flagged
}

func dropProtectedFlags(commands []ManifestCommand) {
	for i := range commands {
		if commands[i].Protected != nil {
			commands[i].Protected = nil
		}

		dropProtectedFlags(commands[i].Commands)
	}
}

// withFlagged adds the rule each flagged command stands for, as the migration
// would write it.
func (r *IgnoreRules) withFlagged(commands []string) *IgnoreRules {
	for _, command := range commands {
		if !r.sealsFolder(command) {
			r.rules = append(r.rules, parseIgnoreRule(protectionRule(command)))
		}
	}

	return r
}

// sealsFolder reports whether a sealed rule covers whatever is in a command's
// folder. The name asked about is one no rule would single out.
func (r *IgnoreRules) sealsFolder(commandPath string) bool {
	return r.IsSealed(path.Join(commandsRoot, commandPath, "any file at all"))
}

// migrateProtection turns each protected: true in m into its .gtb/ignore rule
// and drops the field.
func (g *Generator) migrateProtection(projectPath string, m *Manifest) error {
	for _, command := range flaggedCommands(m.Commands) {
		rule, err := g.addProtection(projectPath, command)
		if err != nil {
			return err
		}

		g.props.Logger.Info(fmt.Sprintf("%s: protected: true in the manifest is now the rule %q in .gtb/ignore. "+
			"To let gtb rewrite the command again, run gtb generate command unprotect %s.", command, rule, command))
	}

	dropProtectedFlags(m.Commands)

	return nil
}

// addProtection makes sure a rule keeps the command's files, and returns the
// one that does.
func (g *Generator) addProtection(projectPath, command string) (string, error) {
	rule := protectionRule(command)

	rules, err := readIgnoreRules(g.props.FS, projectPath)
	if err != nil {
		return "", err
	}

	if rules.sealsFolder(command) {
		covering, _, _ := rules.Explain(commandFileOf(command))

		return covering, nil
	}

	// A later rule can hand the files back to gtb, so the line goes last.
	if !rules.IsIgnored(commandFileOf(command)) {
		if _, err := RemoveIgnorePattern(g.writable(), projectPath, rule); err != nil {
			return "", err
		}
	}

	if _, err := AppendIgnorePattern(g.writable(), projectPath, rule); err != nil {
		return "", err
	}

	g.rules = nil

	return rule, nil
}

// SetProtection adds or removes the .gtb/ignore rule that protects a command.
// It returns the rule that covers the command's cmd.go afterwards, which after
// an unprotect is another rule the author wrote, or empty.
func (g *Generator) SetProtection(ctx context.Context, commandPath string, protected bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	commandPath = strings.Trim(commandPath, "/")

	m, err := g.decodeManifestFile(ManifestPathFor(g.config.Path))
	if err != nil {
		return "", err
	}

	if walkCommandPath(m.Commands, strings.Split(commandPath, "/")) == nil {
		return "", errors.Newf("command %s not found in manifest", commandPath)
	}

	if protected {
		return g.addProtection(g.config.Path, commandPath)
	}

	covering, err := g.coveringWithoutProtection(commandPath)
	if err != nil {
		return "", err
	}

	return covering, g.removeProtection(commandPath)
}

// coveringWithoutProtection is the rule that would still cover the command's
// cmd.go if its own protection went.
func (g *Generator) coveringWithoutProtection(commandPath string) (string, error) {
	content, _, err := PreviewRemoveIgnorePattern(g.props.FS, g.config.Path, protectionRule(commandPath))
	if err != nil {
		return "", err
	}

	rules, err := parseIgnoreRules(strings.NewReader(content))
	if err != nil {
		return "", err
	}

	return rules.covering(commandFileOf(commandPath)), nil
}

func (r *IgnoreRules) covering(relPath string) string {
	if !r.IsIgnored(relPath) {
		return ""
	}

	rule, _, _ := r.Explain(relPath)

	return rule
}

func (g *Generator) removeProtection(commandPath string) error {
	manifestPath := ManifestPathFor(g.config.Path)

	m, err := g.decodeManifestFile(manifestPath)
	if err != nil {
		return err
	}

	if slices.Contains(flaggedCommands(m.Commands), commandPath) {
		walkCommandPath(m.Commands, strings.Split(commandPath, "/")).Protected = nil

		if err := g.marshalManifestFile(manifestPath, m); err != nil {
			return err
		}
	}

	_, err = RemoveIgnorePattern(g.writable(), g.config.Path, protectionRule(commandPath))
	g.rules = nil

	return err
}

// CheckCommandEditable refuses a command whose cmd.go a .gtb/ignore rule
// covers. A verb that changes the manifest calls it first, so a refusal leaves
// the project as it was.
func (g *Generator) CheckCommandEditable(commandPath string) error {
	if err := g.checkIgnoreRules(); err != nil {
		return err
	}

	if err := g.checkFramework(leavesFramework); err != nil {
		return err
	}

	return refuseCovered(commandPath, g.ignoreRules().covering(commandFileOf(commandPath)))
}

func refuseCovered(commandPath, rule string) error {
	if rule == "" {
		return nil
	}

	remedy := fmt.Sprintf("gtb ignore remove '%s'", rule)
	if rule == protectionRule(commandPath) {
		remedy = "gtb generate command unprotect " + commandPath
	}

	return errors.WithHintf(
		errors.Wrapf(ErrCommandProtected, "the .gtb/ignore rule %q covers %s", rule, commandFileOf(commandPath)),
		"Nothing was changed. To let gtb rewrite the file, run: %s", remedy)
}

// checkProtection refuses to generate over a covered command. --protected=false
// takes the command's own rule away first, when no other rule would still
// refuse it.
func (g *Generator) checkProtection() error {
	commandPath := path.Join(append(g.getParentPathParts(), g.config.Name)...)

	if g.config.Protected == nil || *g.config.Protected {
		return g.CheckCommandEditable(commandPath)
	}

	covering, err := g.coveringWithoutProtection(commandPath)
	if err != nil {
		return err
	}

	if err := refuseCovered(commandPath, covering); err != nil {
		return err
	}

	return g.removeProtection(commandPath)
}

// protectGenerated adds the rule --protected asks for, once the command's files
// are written.
func (g *Generator) protectGenerated() error {
	if g.config.Protected == nil || !*g.config.Protected {
		return nil
	}

	_, err := g.addProtection(g.config.Path, path.Join(append(g.getParentPathParts(), g.config.Name)...))

	return err
}

// readIgnoreRules reads the rules written in .gtb/ignore and nothing else. The
// rules are never nil: an error comes with the ones read before it.
func readIgnoreRules(fs afero.Fs, projectPath string) (*IgnoreRules, error) {
	content, _, err := readIgnoreBytes(fs, projectPath)
	if err != nil {
		return &IgnoreRules{}, err
	}

	rules, err := parseIgnoreRules(bytes.NewReader(content))

	return rules, unreadableRules(err)
}

func unreadableRules(err error) error {
	if err == nil {
		return nil
	}

	return errors.WithHint(errors.Wrap(err, "the project's .gtb/ignore could not be read"),
		"It says which files gtb must leave alone, so nothing was changed. Make the file readable and run the command again.")
}
