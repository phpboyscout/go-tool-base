package generator

import (
	"bufio"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"
)

const ignoreFileName = "ignore"

// ignoreConflictHint names .gtb/ignore as the remedy when a manually-modified
// file conflicts on regenerate, putting the answer where the question arises.
func ignoreConflictHint(relPath string) string {
	return "add '" + filepath.ToSlash(relPath) + "' to .gtb/ignore (or run: gtb ignore add " +
		filepath.ToSlash(relPath) + ") to keep your changes"
}

// RuleState is what the rules say may be done to a path. The generator does two
// different things to a generated file and they warrant different answers (spec
// 0188): rendering rewrites it from source, while wiring is the localised,
// structure-aware edit that registers a subcommand in its parent or injects a
// hook stub into main.go.
type RuleState int

const (
	// StateManaged: the generator owns the path. Render and wiring both proceed.
	StateManaged RuleState = iota
	// StateIgnored: a bare rule matched. Rendering is refused. Wiring still
	// proceeds where refusing it would leave the project unbuildable — see
	// IsSealed and spec 0188 D2.
	StateIgnored
	// StateSealed: a rule set the `sealed` attribute. No write of any kind.
	StateSealed
)

// String renders the state as it appears in `gtb ignore check` / `list`.
func (s RuleState) String() string {
	switch s {
	case StateSealed:
		return "sealed"
	case StateIgnored:
		return "ignored"
	case StateManaged:
		return "managed"
	}

	return "managed"
}

// Rule attribute vocabulary. A trailing token is only treated as an attribute
// when it is one of these — see parseIgnoreRule for why that matters.
const (
	attrSealed   = "sealed"
	attrUnsealed = "-sealed"
)

// anyDepth is the pattern segment that matches any number of folders.
const anyDepth = "**"

// ignoreRule is a single pattern from the .gtb/ignore file.
type ignoreRule struct {
	raw      string   // the original rule line as written (trimmed), including any ! or trailing /
	pattern  string   // raw without the ! and the attributes
	segments []string // the pattern, split on /, with a leading ** when it may start at any depth
	negate   bool
	folder   bool // a match covers everything beneath it as well
	// sealed is the tri-state `sealed` attribute: nil when the rule says
	// nothing about sealing, so an earlier rule's decision survives.
	sealed *bool
}

// IgnoreRules holds compiled ignore patterns from a .gtb/ignore file.
// Patterns are evaluated top-to-bottom; later patterns override earlier ones.
// Negation (!) re-includes a previously excluded file.
type IgnoreRules struct {
	rules []ignoreRule
}

// LoadIgnoreRules reads the project's .gtb/ignore, and counts a command the
// manifest still marks protected: true as covered by the rule that replaces the
// flag. A missing file ignores nothing. One that cannot be read is an
// error, and so is a manifest that cannot.
func LoadIgnoreRules(fs afero.Fs, projectPath string) (*IgnoreRules, error) {
	rules, err := readIgnoreRules(fs, projectPath)
	if err != nil {
		return rules, err
	}

	m, err := DecodeManifestFile(fs, ManifestPathFor(projectPath))
	if errors.Is(err, os.ErrNotExist) {
		return rules, nil
	}

	if err != nil {
		return rules, err
	}

	return rules.withFlagged(flaggedCommands(m.Commands)), nil
}

func parseIgnoreRules(r io.Reader) (*IgnoreRules, error) {
	rules := &IgnoreRules{}
	scanner := bufio.NewScanner(r)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		rules.rules = append(rules.rules, parseIgnoreRule(line))
	}

	return rules, errors.Wrap(scanner.Err(), "reading .gtb/ignore")
}

// State evaluates all rules top-to-bottom and returns what may be done to the
// path: managed, ignored, or sealed. Later rules override earlier ones, and a
// negation (!) returns a path all the way to managed.
//
// The `sealed` attribute is tracked separately from the ignore decision so that
// a rule which says nothing about sealing leaves an earlier rule's decision
// standing, and `-sealed` can drop a path from sealed back to ignored without
// re-managing it (spec 0188 D4).
func (r *IgnoreRules) State(relPath string) RuleState {
	if len(r.rules) == 0 {
		return StateManaged
	}

	// Normalise to forward slashes for consistent matching
	relPath = filepath.ToSlash(relPath)

	ignored, sealed := false, false

	for _, rule := range r.rules {
		if !matchesRule(relPath, rule) {
			continue
		}

		if rule.negate {
			ignored, sealed = false, false

			continue
		}

		ignored = true

		if rule.sealed != nil {
			sealed = *rule.sealed
		}
	}

	switch {
	case sealed:
		return StateSealed
	case ignored:
		return StateIgnored
	default:
		return StateManaged
	}
}

// IsIgnored reports whether the generator must not *render* the path — rewrite
// it wholesale from source. A sealed path is also ignored: sealing is a superset.
//
// It deliberately does not answer the wiring question. A caller that performs a
// localised, structure-aware edit asks IsSealed instead (spec 0188 D2).
func (r *IgnoreRules) IsIgnored(relPath string) bool {
	return r.State(relPath) != StateManaged
}

// IsSealed reports whether the generator must not touch the path at all, wiring
// included. This is the predicate the localised writers consult — subcommand
// registration, child re-registration, hook-stub injection — because refusing
// those leaves a manifest declaring a child its parent never registers, or a
// cmd.go referencing a hook stub that does not exist: a project that does not
// build. A plain ignore rule is not enough to ask for that; `sealed` is.
func (r *IgnoreRules) IsSealed(relPath string) bool {
	return r.State(relPath) == StateSealed
}

// Explain evaluates all rules top-to-bottom and returns the winning rule for
// the given relative path: the last rule that matched (last-match-wins), the
// original rule line as written (with any ! or trailing /), whether that rule
// was a negation, and whether any rule matched at all. When matched is false
// the path is governed by no rule (and is therefore not ignored). This backs
// `gtb ignore check`, which must name the deciding rule — a question the flat
// file cannot answer, because negation means the winner can be a later ! line.
func (r *IgnoreRules) Explain(relPath string) (rule string, negated, matched bool) {
	relPath = filepath.ToSlash(relPath)

	for _, candidate := range r.rules {
		if matchesRule(relPath, candidate) {
			rule = candidate.raw
			negated = candidate.negate
			matched = true
		}
	}

	return rule, negated, matched
}

// sealedBy is the pattern of the rule that seals a path, in the form gtb ignore
// unseal takes, or empty.
func (r *IgnoreRules) sealedBy(relPath string) string {
	if !r.IsSealed(relPath) {
		return ""
	}

	pattern := ""

	for _, rule := range r.rules {
		if rule.sealed != nil && *rule.sealed && matchesRule(filepath.ToSlash(relPath), rule) {
			pattern = rule.pattern
		}
	}

	return pattern
}

// Rules returns the original rule lines in file order (with any ! or trailing
// / preserved). It backs `gtb ignore list`, which must surface every active
// rule and flag those that currently match no tracked file.
func (r *IgnoreRules) Rules() []string {
	lines := make([]string, 0, len(r.rules))
	for _, rule := range r.rules {
		lines = append(lines, rule.raw)
	}

	return lines
}

// ignoreFileHeader is written when `ignore add` (or the scaffold) first creates
// a project's .gtb/ignore. It is comment-only, so it ignores nothing on its own
// (see IsIgnored), while making the mechanism discoverable in place.
const ignoreFileHeader = `# .gtb/ignore — mark generated files hands-off for 'gtb regenerate'.
#
# One pattern per line. Patterns are evaluated top-to-bottom; a later rule wins,
# and a leading '!' re-includes a file an earlier rule excluded.
#
#   justfile                      a filename, matched in any directory
#   *.yml                         a glob, matched in any directory
#   docs/                         a folder and everything in it, at any depth
#   /docs                         the same, only at the top of the project
#   .github/**                    everything under a directory
#   .github/workflows/ci.yml      an exact path
#   !.github/workflows/release.yml  keep this one managed by the generator
#
# A rule stops the generator REGENERATING a file — rewriting it from source. It
# does not stop the small edits that wire a subcommand into its parent, because
# refusing those leaves the command missing from your CLI. To forbid every
# write, add the 'sealed' attribute:
#
#   pkg/cmd/deploy/cmd.go sealed  never written, wiring included
#   docs/** sealed                the same, for a whole tree
#   docs/index.md -sealed         ignored, but the generator may still wire it
#
# Expect to wire a sealed file yourself; the run says what it could not do.
# Sealed rules need gtb v0.37.0 or newer — an older gtb does not understand the
# attribute and will regenerate the path.
#
# Manage it with 'gtb ignore add|remove|seal|unseal|list|check', or edit it by
# hand. See https://gtb.phpboyscout.uk/how-to/configure-generator-ignore/
`

// ignorePath returns the .gtb/ignore path for a project root.
func ignorePath(projectPath string) string {
	return filepath.Join(projectPath, ".gtb", ignoreFileName)
}

// ScaffoldIgnoreFile writes a fresh, comment-only .gtb/ignore (the header and
// nothing else) into a project, creating the .gtb directory as needed. It is a
// no-op when the file already exists, so it never clobbers a user's rules. A
// comment-only file ignores nothing, so scaffolding it is behaviourally inert —
// its whole value is discoverability.
func ScaffoldIgnoreFile(fs afero.Fs, projectPath string) error {
	path := ignorePath(projectPath)

	if exists, _ := afero.Exists(fs, path); exists {
		return nil
	}

	return writeIgnoreBytes(fs, projectPath, []byte(ignoreFileHeader))
}

// AppendIgnorePattern appends a single pattern to a project's .gtb/ignore,
// creating the file (with an explanatory header) when it is absent. It is
// idempotent: re-adding a pattern already present as a rule line leaves the
// file byte-identical and reports changed=false. Existing comments, blank
// lines, and ordering are preserved — the pattern is appended after them.
func AppendIgnorePattern(fs afero.Fs, projectPath, pattern string) (changed bool, err error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false, nil
	}

	existing, existed, err := readIgnoreBytes(fs, projectPath)
	if err != nil {
		return false, err
	}

	next, changed := appendIgnoreLine(existing, existed, pattern)
	if !changed {
		return false, nil
	}

	if err := writeIgnoreBytes(fs, projectPath, next); err != nil {
		return false, err
	}

	return true, nil
}

// SealIgnorePattern appends a sealed rule for pattern — "<pattern> sealed" —
// which forbids every generator write to the path, wiring included (spec 0188
// D3). Sealing implies ignoring, so one line is enough. Idempotent and
// comment-preserving, like AppendIgnorePattern.
func SealIgnorePattern(fs afero.Fs, projectPath, pattern string) (changed bool, err error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false, nil
	}

	return AppendIgnorePattern(fs, projectPath, pattern+" "+attrSealed)
}

// UnsealIgnorePattern rewrites a sealed rule back to a bare one, so the path
// stays *ignored* rather than becoming fully managed again. Dropping the line
// outright would silently hand the file back to the generator, which is
// unlikely to be what someone unsealing wants (D8).
//
// It reports changed=false when no sealed rule for pattern exists.
func UnsealIgnorePattern(fs afero.Fs, projectPath, pattern string) (changed bool, err error) {
	pattern = strings.TrimSpace(pattern)

	existing, existed, err := readIgnoreBytes(fs, projectPath)
	if err != nil || !existed {
		return false, err
	}

	lines := strings.Split(string(existing), "\n")

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		rule := parseIgnoreRule(trimmed)
		if rule.pattern != pattern || rule.sealed == nil || !*rule.sealed {
			continue
		}

		lines[i] = pattern
		changed = true
	}

	if !changed {
		return false, nil
	}

	return true, writeIgnoreBytes(fs, projectPath, []byte(strings.Join(lines, "\n")))
}

// RemoveIgnorePattern drops the exact literal rule line matching pattern from a
// project's .gtb/ignore, preserving every other line (comments, blanks, and
// ordering). Matching is on the literal rule line, not on a path the pattern
// happens to glob, so `remove justfile` never touches an overlapping `*.yml`.
// It reports changed=false when no such line exists.
func RemoveIgnorePattern(fs afero.Fs, projectPath, pattern string) (changed bool, err error) {
	pattern = strings.TrimSpace(pattern)

	existing, existed, err := readIgnoreBytes(fs, projectPath)
	if err != nil || !existed {
		return false, err
	}

	next, changed := removeIgnoreLine(existing, pattern)
	if !changed {
		return false, nil
	}

	if err := writeIgnoreBytes(fs, projectPath, next); err != nil {
		return false, err
	}

	return true, nil
}

// PreviewAppendIgnorePatterns returns what .gtb/ignore would contain after
// appending patterns in sequence, composing them in memory without writing
// anything. It backs `--dry-run` on `gtb ignore add` with multiple patterns.
func PreviewAppendIgnorePatterns(fs afero.Fs, projectPath string, patterns []string) (content string, err error) {
	current, existed, err := readIgnoreBytes(fs, projectPath)
	if err != nil {
		return "", err
	}

	for _, pattern := range patterns {
		next, changed := appendIgnoreLine(current, existed, strings.TrimSpace(pattern))
		if changed {
			current = next
			existed = true
		}
	}

	return string(current), nil
}

// PreviewRemoveIgnorePattern returns what .gtb/ignore would contain after
// removing pattern, without writing anything. It backs `--dry-run` on
// `gtb ignore remove`.
func PreviewRemoveIgnorePattern(fs afero.Fs, projectPath, pattern string) (content string, changed bool, err error) {
	existing, existed, err := readIgnoreBytes(fs, projectPath)
	if err != nil || !existed {
		return string(existing), false, err
	}

	next, changed := removeIgnoreLine(existing, strings.TrimSpace(pattern))

	return string(next), changed, nil
}

// readIgnoreBytes reads a project's .gtb/ignore, reporting whether it existed.
// A missing file is not an error: it returns nil bytes and existed=false. A
// link to a file that isn't there is one, since the author has rules somewhere.
func readIgnoreBytes(fs afero.Fs, projectPath string) (content []byte, existed bool, err error) {
	path := ignorePath(projectPath)

	exists, err := afero.Exists(fs, path)
	if err != nil {
		return nil, false, unreadableRules(err)
	}

	if !exists && isLink(fs, path) {
		return nil, false, unreadableRules(errors.New("it links to a file that does not exist"))
	}

	if !exists {
		return nil, false, nil
	}

	b, err := afero.ReadFile(fs, path)

	return b, true, unreadableRules(err)
}

// writeIgnoreBytes writes content to a project's .gtb/ignore, creating .gtb.
func writeIgnoreBytes(fs afero.Fs, projectPath string, content []byte) error {
	path := ignorePath(projectPath)
	if err := refuseLinked(fs, projectPath, path); err != nil {
		return err
	}

	if err := fs.MkdirAll(filepath.Dir(path), DefaultDirMode); err != nil {
		return err
	}

	return afero.WriteFile(fs, path, content, DefaultFileMode)
}

// appendIgnoreLine computes the .gtb/ignore body after appending pattern. When
// the file did not exist it seeds the explanatory header first. It returns the
// existing bytes unchanged (changed=false) when pattern is already present as a
// rule line, so callers can report an idempotent no-op.
func appendIgnoreLine(existing []byte, existed bool, pattern string) (next []byte, changed bool) {
	if pattern == "" {
		return existing, false
	}

	if ignoreLinePresent(existing, pattern) {
		return existing, false
	}

	var b strings.Builder

	switch {
	case !existed || len(existing) == 0:
		b.WriteString(ignoreFileHeader)
	default:
		b.Write(existing)

		if existing[len(existing)-1] != '\n' {
			b.WriteByte('\n')
		}
	}

	b.WriteString(pattern)
	b.WriteByte('\n')

	return []byte(b.String()), true
}

// removeIgnoreLine computes the .gtb/ignore body after dropping every line whose
// trimmed content equals pattern. Comments and blanks are preserved verbatim.
func removeIgnoreLine(existing []byte, pattern string) (next []byte, changed bool) {
	if pattern == "" {
		return existing, false
	}

	lines := strings.Split(string(existing), "\n")
	kept := make([]string, 0, len(lines))

	for _, line := range lines {
		if strings.TrimSpace(line) == pattern {
			changed = true

			continue
		}

		kept = append(kept, line)
	}

	if !changed {
		return existing, false
	}

	return []byte(strings.Join(kept, "\n")), true
}

// ignoreLinePresent reports whether pattern already appears as a rule line
// (a non-comment, non-blank line whose trimmed content equals pattern).
func ignoreLinePresent(existing []byte, pattern string) bool {
	for _, line := range strings.Split(string(existing), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if trimmed == pattern {
			return true
		}
	}

	return false
}

// parseIgnoreRule compiles one rule line: an optional `!`, a pattern, and an
// optional trailing attribute list (spec 0188 D3, after .gitattributes).
//
// Trailing tokens become attributes only when *every* one of them is a known
// attribute. Before attributes existed the whole trimmed line was the pattern,
// so a path containing a space was a valid rule; splitting on whitespace
// unconditionally would silently reinterpret `my file.yaml` as the pattern `my`
// with an attribute `file.yaml` and break a file that parses correctly today.
// gitattributes solves this by quoting; requiring a known vocabulary is chosen
// instead because it cannot break an existing file (D5).
//
// The same rule means an unknown attribute is never silently dropped: the line
// stays a pattern, which `gtb ignore check` will show matches nothing.
func parseIgnoreRule(line string) ignoreRule {
	rule := ignoreRule{raw: line}

	line = splitRuleAttributes(line, &rule)

	if strings.HasPrefix(line, "!") {
		rule.negate = true
		line = line[1:]
	}

	rule.pattern = line
	rule.segments, rule.folder = splitPattern(line)

	return rule
}

// splitRuleAttributes strips a trailing run of known attributes off line,
// recording them on rule, and returns the remaining pattern text. A line whose
// trailing tokens are not all known attributes is returned unchanged, so it
// stays a single pattern.
func splitRuleAttributes(line string, rule *ignoreRule) string {
	// A rule needs at least a pattern and one attribute to be splittable.
	const minAttributedFields = 2

	fields := strings.Fields(line)
	if len(fields) < minAttributedFields {
		return line
	}

	// Walk back over the trailing known attributes.
	cut := len(fields)
	for cut > 1 && isKnownAttribute(fields[cut-1]) {
		cut--
	}

	if cut == len(fields) {
		return line // nothing attribute-shaped at the end
	}

	for _, attr := range fields[cut:] {
		sealed := attr == attrSealed
		rule.sealed = &sealed
	}

	// Rejoin the pattern fields. A pattern containing whitespace is preserved
	// because it can only reach here if the trailing tokens were attributes.
	return strings.Join(fields[:cut], " ")
}

func isKnownAttribute(token string) bool {
	return token == attrSealed || token == attrUnsealed
}

// splitPattern reads a pattern the way .gitignore does. One without a slash
// matches at any depth, and a leading slash ties it to the project root. A
// pattern that ends in a slash, or in a plain name, covers a folder's contents.
// One that ends in a wildcard covers only what it matches: `pkg/cmd/deploy/*`
// protects a command and not its subcommands.
func splitPattern(pattern string) (segments []string, folder bool) {
	trimmed := strings.TrimSuffix(strings.TrimPrefix(pattern, "./"), "/")
	segments = strings.Split(strings.TrimPrefix(trimmed, "/"), "/")
	folder = strings.HasSuffix(pattern, "/") || !strings.ContainsAny(segments[len(segments)-1], `*?[\`)

	if !strings.Contains(trimmed, "/") {
		segments = append([]string{anyDepth}, segments...)
	}

	return segments, folder
}

// matchesRule reports whether a rule covers a path relative to the project.
func matchesRule(relPath string, rule ignoreRule) bool {
	names := strings.Split(relPath, "/")
	if matchSegments(names, rule.segments) {
		return true
	}

	if !rule.folder {
		return false
	}

	for depth := len(names) - 1; depth > 0; depth-- {
		if matchSegments(names[:depth], rule.segments) {
			return true
		}
	}

	return false
}

func matchSegments(names, pattern []string) bool {
	if len(pattern) == 0 {
		return len(names) == 0
	}

	if pattern[0] == anyDepth {
		return matchSegments(names, pattern[1:]) || len(names) > 0 && matchSegments(names[1:], pattern)
	}

	if len(names) == 0 {
		return false
	}

	matched, err := path.Match(pattern[0], names[0])

	return err == nil && matched && matchSegments(names[1:], pattern[1:])
}
