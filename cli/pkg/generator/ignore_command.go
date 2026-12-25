package generator

import (
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/afero"
)

// readTrackedFile reads a manifest-tracked file by its project-relative path,
// returning nil content (and no error) when the file is absent on disk.
func readTrackedFile(fs afero.Fs, projectPath, relPath string) ([]byte, error) {
	full := filepath.Join(projectPath, relPath)

	exists, err := afero.Exists(fs, full)
	if err != nil || !exists {
		return nil, err
	}

	return afero.ReadFile(fs, full)
}

// IgnoreCheckResult reports the ignore decision for a single path, naming the
// rule that decided it. Backs `gtb ignore check`.
type IgnoreCheckResult struct {
	Path    string // the queried path
	Ignored bool   // final decision under last-match-wins + ! negation
	Matched bool   // whether any rule matched at all
	Rule    string // the winning rule line as written (empty when Matched is false)
	Negated bool   // whether the winning rule was a negation
	// State is the resolved tier: managed, ignored or sealed. Ignored stays for
	// the render question specifically; State is what distinguishes a path the
	// generator may still wire from one it must not touch at all (spec 0188 D7).
	State RuleState
}

// IgnoreListEntry is one tracked file and its ignore status, attributed to the
// winning rule. Backs `gtb ignore list`.
type IgnoreListEntry struct {
	Path    string
	Ignored bool
	Rule    string // winning rule line (empty when no rule matched)
	State   RuleState
}

// IgnoreListing is the resolved view `gtb ignore list` prints: every active
// rule, the tracked files each governs, and any rule matching no tracked file.
type IgnoreListing struct {
	Rules      []string          // active rule lines, in file order
	Entries    []IgnoreListEntry // tracked files governed by a rule, sorted by path
	StaleRules []string          // rules that match no tracked file
}

// CheckIgnorePaths resolves each path against the project's .gtb/ignore rules
// and returns the winning rule for each. It reads the ignore file fresh; it
// does not touch the manifest, so it works even before the first regenerate.
func (g *Generator) CheckIgnorePaths(paths []string) ([]IgnoreCheckResult, error) {
	rules, err := LoadIgnoreRules(g.props.FS, g.config.Path)
	if err != nil {
		return nil, err
	}

	results := make([]IgnoreCheckResult, 0, len(paths))

	for _, path := range paths {
		rule, negated, matched := rules.Explain(path)
		state := rules.State(path)

		results = append(results, IgnoreCheckResult{
			Path:    path,
			Ignored: state != StateManaged,
			Matched: matched,
			Rule:    rule,
			Negated: negated,
			State:   state,
		})
	}

	return results, nil
}

// ListIgnoreRules resolves the project's ignore rules against the files tracked
// in the manifest: each tracked file is attributed to its winning rule, and any
// rule matching no tracked file is surfaced as stale. It errors when no
// manifest exists (there is nothing to resolve against).
//
// "Tracked" means Manifest.TrackedFiles — both hash namespaces. Resolving
// against the project-level map alone made a live rule covering a command's
// cmd.go report as stale while `ignore check` reported the same path ignored
// (issue #13).
// unhashedGeneratedFiles are the files the generator writes on every
// regenerate without recording a hash for them: the root command and the
// three the shared sync rewrites (#84). A rule on any of them is live.
func unhashedGeneratedFiles(m *Manifest) []string {
	return []string{
		"pkg/cmd/root/cmd.go",
		"pkg/cmd/root/generate.go",
		"internal/version/version.go",
		filepath.Join("cmd", m.Properties.Name, "main.go"),
	}
}

func (g *Generator) ListIgnoreRules() (*IgnoreListing, error) {
	manifest, err := g.loadManifest()
	if err != nil {
		return nil, err
	}

	rules, err := LoadIgnoreRules(g.props.FS, g.config.Path)
	if err != nil {
		return nil, err
	}

	listing := &IgnoreListing{Rules: rules.Rules()}

	matchedRule := make(map[string]bool, len(listing.Rules))

	files := manifest.TrackedFiles()

	unhashed := unhashedGeneratedFiles(manifest)

	tracked := make([]string, 0, len(files)+len(unhashed))
	for path := range files {
		tracked = append(tracked, path)
	}

	// Generated without a hash, so absent from TrackedFiles, yet a rule
	// covering one is live: the root command is the file a project seals
	// most (#32).
	for _, path := range unhashed {
		if _, hashed := files[path]; !hashed {
			tracked = append(tracked, path)
		}
	}

	sort.Strings(tracked)

	for _, path := range tracked {
		rule, _, matched := rules.Explain(path)
		if !matched {
			continue
		}

		matchedRule[rule] = true

		state := rules.State(path)

		listing.Entries = append(listing.Entries, IgnoreListEntry{
			Path:    path,
			Ignored: state != StateManaged,
			Rule:    rule,
			State:   state,
		})
	}

	for _, rule := range listing.Rules {
		if !matchedRule[rule] {
			listing.StaleRules = append(listing.StaleRules, rule)
		}
	}

	return listing, nil
}

// UnmatchedPatterns returns the patterns that cover no file gtb writes here. It
// returns none when the manifest can't be read.
func (g *Generator) UnmatchedPatterns(patterns []string) []string {
	manifest, err := g.loadManifest()
	if err != nil {
		return nil
	}

	tracked := append(unhashedGeneratedFiles(manifest), slices.Collect(maps.Keys(manifest.TrackedFiles()))...)

	return slices.DeleteFunc(slices.Clone(patterns), func(pattern string) bool {
		rule := parseIgnoreRule(strings.TrimSpace(pattern))

		return slices.ContainsFunc(tracked, func(file string) bool { return matchesRule(filepath.ToSlash(file), rule) })
	})
}

// SealedTrackedFiles returns the manifest-tracked files a `sealed` rule covers.
//
// They are reported separately from drift: a sealed path is not a file that has
// wandered, it is one the generator has been told never to write. What makes it
// worth surfacing is that sealing also blocks the wiring, so a sealed parent
// silently loses any subcommand added since — the command compiles away to
// nothing rather than failing loudly (spec 0188 D7).
func (g *Generator) SealedTrackedFiles() ([]string, error) {
	manifest, err := g.loadManifest()
	if err != nil {
		return nil, err
	}

	rules, err := LoadIgnoreRules(g.props.FS, g.config.Path)
	if err != nil {
		return nil, err
	}

	var sealed []string

	for relPath := range manifest.TrackedFiles() {
		if rules.IsSealed(relPath) {
			sealed = append(sealed, relPath)
		}
	}

	sort.Strings(sealed)

	return sealed, nil
}

// DivergedUnignoredFiles returns the tracked files whose on-disk content no
// longer matches the hash recorded in the manifest AND which no ignore rule
// covers — precisely the set that will raise a conflict prompt on the next
// regenerate. Files that are ignored, or missing on disk, are excluded. It
// errors when no manifest exists. Backs the `doctor` diverged-files check.
func (g *Generator) DivergedUnignoredFiles() ([]string, error) {
	manifest, err := g.loadManifest()
	if err != nil {
		return nil, err
	}

	rules, err := LoadIgnoreRules(g.props.FS, g.config.Path)
	if err != nil {
		return nil, err
	}

	var diverged []string

	for relPath, storedHash := range manifest.TrackedFiles() {
		if storedHash == "" || rules.IsIgnored(relPath) {
			continue
		}

		content, err := readTrackedFile(g.props.FS, g.config.Path, relPath)
		if err != nil || content == nil {
			continue // missing on disk — nothing to overwrite, so no prompt
		}

		if calculateHash(content) != storedHash {
			diverged = append(diverged, relPath)
		}
	}

	sort.Strings(diverged)

	return diverged, nil
}
