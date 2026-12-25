package generator

// Regenerate conflicts (#13): `regenerate project` could not
// complete on a project containing any hand-modified command file, and neither
// documented escape hatch worked. Implements spec 0187's testing section.
//
// The shape every write case shares: `alpha` has a hand-edited cmd.go whose
// content no longer matches its recorded manifest hash, and `beta` sits behind
// it in the manifest. `beta` regenerating is the assertion that matters — it is
// what "the run completes" means.

import (
	"context"
	"fmt"
	"path"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
)

const (
	issue13HandEdited = "package alpha\n\n// hand-edited, do not clobber\n"
	// A hash that matches nothing on disk, so alpha always reads as diverged.
	issue13StaleHash = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
)

const issue13Manifest = "properties:\n  name: mytool\nversion:\n  gtb: v1.0.0\ncommands:\n" +
	"  - name: alpha\n    hashes:\n      cmd.go: " + issue13StaleHash + "\n" +
	"  - name: beta\n"

// newIssue13Project scaffolds the drifted two-command project and returns the
// generator, its filesystem and its capturing logger.
func newIssue13Project(t *testing.T, overwrite, ignoreBody string) (*Generator, afero.Fs, logBuffer) {
	t.Helper()

	g, fs, buf := newPerimeterTestProject(t, issue13Manifest)
	g.config.Overwrite = OverwriteMode(overwrite)

	require.NoError(t, fs.MkdirAll("/work/pkg/cmd/alpha", 0o755))
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/alpha/cmd.go", []byte(issue13HandEdited), 0o644))

	if ignoreBody != "" {
		require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(ignoreBody), 0o644))
	}

	return g, fs, buf
}

// readIssue13Manifest returns the manifest as written back to disk.
func readIssue13Manifest(t *testing.T, fs afero.Fs) Manifest {
	t.Helper()

	raw, err := afero.ReadFile(fs, "/work/.gtb/manifest.yaml")
	require.NoError(t, err)

	var m Manifest
	require.NoError(t, yaml.Unmarshal(raw, &m))

	return m
}

// alphaRecordedHash returns the cmd.go hash the manifest carries for alpha.
func alphaRecordedHash(t *testing.T, fs afero.Fs) string {
	t.Helper()

	for _, cmd := range readIssue13Manifest(t, fs).Commands {
		if cmd.Name == "alpha" {
			if h := cmd.Hashes["cmd.go"]; h != "" {
				return h
			}

			return cmd.Hash
		}
	}

	t.Fatal("alpha missing from the regenerated manifest")

	return ""
}

// D2 — declining one file must not abort the run, and D3 — the declined file's
// stored hash must survive so it still conflicts next time.
func TestRegenerateConflicts_DeclinedFileSkipsAndRunContinues(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, fs, _ := newIssue13Project(t, "ask", "")

	require.NoError(t, g.RegenerateProject(context.Background()),
		"a declined file must not fail the whole regeneration")

	kept, err := afero.ReadFile(fs, "/work/pkg/cmd/alpha/cmd.go")
	require.NoError(t, err)
	assert.Equal(t, issue13HandEdited, string(kept), "the declined file must be left exactly as it was")

	exists, _ := afero.Exists(fs, "/work/pkg/cmd/beta/cmd.go")
	assert.True(t, exists, "commands after the conflict must still regenerate")

	assert.Equal(t, issue13StaleHash, alphaRecordedHash(t, fs),
		"a kept file keeps its stored hash, so it conflicts again rather than the edit becoming the new baseline")
}

// D5 — --overwrite allow must reach the command path, not be reset to "ask" by
// the per-command config swap.
func TestRegenerateConflicts_OverwriteAllowReachesCommandFiles(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, fs, _ := newIssue13Project(t, "allow", "")

	require.NoError(t, g.RegenerateProject(context.Background()))

	written, err := afero.ReadFile(fs, "/work/pkg/cmd/alpha/cmd.go")
	require.NoError(t, err)
	assert.NotEqual(t, issue13HandEdited, string(written), "--overwrite allow must overwrite the diverged file")
	assert.Contains(t, string(written), "NewCmdAlpha", "the overwritten file must be the regenerated one")

	exists, _ := afero.Exists(fs, "/work/pkg/cmd/beta/cmd.go")
	assert.True(t, exists)
}

// D5 — --overwrite deny is honoured as a deliberate keep rather than reaching
// the prompt, and still does not abort.
func TestRegenerateConflicts_OverwriteDenyKeepsAndContinues(t *testing.T) {
	t.Parallel()

	g, fs, _ := newIssue13Project(t, "deny", "")

	require.NoError(t, g.RegenerateProject(context.Background()))

	kept, err := afero.ReadFile(fs, "/work/pkg/cmd/alpha/cmd.go")
	require.NoError(t, err)
	assert.Equal(t, issue13HandEdited, string(kept))

	exists, _ := afero.Exists(fs, "/work/pkg/cmd/beta/cmd.go")
	assert.True(t, exists)
}

// D4 — an ignore rule covering a command file suppresses the conflict entirely.
//
// The hash assertion here originally required the recorded hash to track disk.
// Spec 0188 D9 overrules that: adopting the on-disk content as the baseline is
// what let `ignore add` → `ignore remove` destroy an edit silently. The stored
// hash is now preserved, and TestSealed_IgnoringAPathDoesNotAdoptItsContentAsTheBaseline
// guards it.
func TestRegenerateConflicts_IgnoreRuleGatesCommandFiles(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, fs, buf := newIssue13Project(t, "ask", "pkg/cmd/alpha/cmd.go\n")

	require.NoError(t, g.RegenerateProject(context.Background()))

	kept, err := afero.ReadFile(fs, "/work/pkg/cmd/alpha/cmd.go")
	require.NoError(t, err)
	assert.Equal(t, issue13HandEdited, string(kept))

	assert.False(t, buf.ContainsLevel(logger.WarnLevel, "conflict detected"),
		"an ignored file must not raise a conflict at all, got: %v", buf.Messages())

	assert.Equal(t, issue13StaleHash, alphaRecordedHash(t, fs),
		"an ignored file keeps its stored hash (0188 D9), so un-ignoring still detects the edit")

	exists, _ := afero.Exists(fs, "/work/pkg/cmd/beta/cmd.go")
	assert.True(t, exists)
}

// D4 — .gtb/ignore outranks --force and --overwrite allow, matching the
// precedence signing_goreleaser.go already states.
func TestRegenerateConflicts_IgnoreOutranksForceAndOverwriteAllow(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	for _, tc := range []struct {
		name      string
		force     bool
		overwrite string
	}{
		{name: "force", force: true, overwrite: "ask"},
		{name: "overwrite allow", overwrite: "allow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, fs, _ := newIssue13Project(t, tc.overwrite, "pkg/cmd/alpha/cmd.go\n")
			g.config.Force = tc.force

			require.NoError(t, g.RegenerateProject(context.Background()))

			kept, err := afero.ReadFile(fs, "/work/pkg/cmd/alpha/cmd.go")
			require.NoError(t, err)
			assert.Equal(t, issue13HandEdited, string(kept),
				"an ignore rule must protect the file even under %s", tc.name)
		})
	}
}

// D6 — the hint emitted for a conflicting command file must name a path that a
// rule written from it actually matches. It used to print the absolute path,
// which matchesRule can never match, so following the tool's own advice failed.
func TestRegenerateConflicts_ConflictHintNamesAMatchablePath(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, fs, buf := newIssue13Project(t, "ask", "")

	require.NoError(t, g.RegenerateProject(context.Background()))

	hinted := hintedIgnorePattern(t, buf)
	require.NotEmpty(t, hinted, "expected a conflict hint naming an ignore pattern, got: %v", buf.Messages())

	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(hinted+"\n"), 0o644))

	rules := loadRules(t, fs, "/work")
	assert.True(t, rules.IsIgnored("pkg/cmd/alpha/cmd.go"),
		"a rule written from the hint (%q) must cover the file the hint was emitted for", hinted)
}

// entryLogger is the attribute-level read surface of the buffer logger. The
// hint, the remedy and the structural note are all structured attributes, so
// asserting on Messages() alone would silently pass whatever they contained.
type entryLogger interface {
	Entries() []logger.Entry
}

// attrValue returns the first value logged under key on an entry whose message
// contains msgSubstr.
func attrValue(t *testing.T, buf logBuffer, msgSubstr, key string) string {
	t.Helper()

	entries, ok := buf.(entryLogger)
	require.True(t, ok, "test logger must expose Entries()")

	for _, e := range entries.Entries() {
		if !strings.Contains(e.Message, msgSubstr) {
			continue
		}

		for i := 0; i+1 < len(e.Keyvals); i += 2 {
			if k, isString := e.Keyvals[i].(string); isString && k == key {
				return fmt.Sprint(e.Keyvals[i+1])
			}
		}
	}

	return ""
}

// hintedIgnorePattern pulls the pattern out of the "gtb ignore add <pattern>"
// clause of the conflict hint.
func hintedIgnorePattern(t *testing.T, buf logBuffer) string {
	t.Helper()

	_, after, found := strings.Cut(attrValue(t, buf, "conflict detected", "hint"), "gtb ignore add ")
	if !found {
		return ""
	}

	pattern, _, _ := strings.Cut(after, ")")

	return strings.TrimSpace(pattern)
}

// D8 — the run ends with a summary naming what it kept, with a working remedy.
func TestRegenerateConflicts_SummaryNamesKeptFilesAndRemedy(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, _, buf := newIssue13Project(t, "ask", "")

	require.NoError(t, g.RegenerateProject(context.Background()))

	assert.True(t, buf.ContainsLevel(logger.WarnLevel, "kept your version"),
		"expected the summary to name the kept file, got: %v", buf.Messages())
	assert.True(t, buf.ContainsLevel(logger.InfoLevel, "1 file kept"),
		"expected a summary count, got: %v", buf.Messages())
	assert.Equal(t, "gtb ignore add pkg/cmd/alpha/cmd.go", attrValue(t, buf, "kept your version", "remedy"),
		"expected the summary to carry the working remedy")
	assert.Equal(t, "pkg/cmd/alpha/cmd.go", attrValue(t, buf, "kept your version", "path"))
}

// D8 — ignored files are counted, not listed as skips.
func TestRegenerateConflicts_SummaryCountsIgnoredSeparatelyFromKept(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, _, buf := newIssue13Project(t, "ask", "pkg/cmd/alpha/cmd.go\n")

	require.NoError(t, g.RegenerateProject(context.Background()))

	assert.True(t, buf.ContainsLevel(logger.InfoLevel, "ignored"),
		"expected an ignored count in the summary, got: %v", buf.Messages())
	assert.False(t, buf.ContainsLevel(logger.WarnLevel, "kept your version"),
		"an ignored file was declared, not encountered — it must not be reported as kept")
}

// D12 — on the ordinary path a kept parent is not left broken: the child's own
// registration step patches the kept file, so the check reports nothing. This
// pins the behaviour the check must not contradict.
func TestRegenerateConflicts_KeptParentIsRepairedByChildRegistration(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	manifest := "properties:\n  name: mytool\nversion:\n  gtb: v1.0.0\ncommands:\n" +
		"  - name: alpha\n    hashes:\n      cmd.go: " + issue13StaleHash + "\n" +
		"    commands:\n      - name: nested\n"

	g, fs, buf := newPerimeterTestProject(t, manifest)

	require.NoError(t, fs.MkdirAll("/work/pkg/cmd/alpha", 0o755))
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/alpha/cmd.go",
		[]byte("package alpha\n\nfunc NewCmdAlpha(p *props.Props) *setup.Command {\n\tcmd := setup.Wrap(\"alpha\", nil)\n\n\treturn cmd\n}\n"), 0o644))

	require.NoError(t, g.RegenerateProject(context.Background()))

	kept, err := afero.ReadFile(fs, "/work/pkg/cmd/alpha/cmd.go")
	require.NoError(t, err)
	assert.Contains(t, string(kept), "NewCmdNested",
		"the child's registration step must wire itself into the kept parent")

	assert.Empty(t, attrValue(t, buf, "out of step with the manifest", "detail"),
		"a kept parent that ends up correctly wired must not be reported as adrift")
}

// D12 — when the kept parent genuinely does not register a manifest child, the
// summary names the subcommand rather than leaving it to the compiler.
func TestRegenerateConflicts_UnregisteredChildIsNamedInSummary(t *testing.T) {
	t.Parallel()

	g, fs, buf := newPerimeterTestProject(t, issue13Manifest)

	require.NoError(t, fs.MkdirAll("/work/pkg/cmd/alpha", 0o755))
	require.NoError(t, afero.WriteFile(fs, "/work/pkg/cmd/alpha/cmd.go",
		[]byte("package alpha\n\nfunc NewCmdAlpha() {}\n"), 0o644))

	rel := "pkg/cmd/alpha/cmd.go"
	g.conflicts.recordKeep(rel, keepReasonDeclined)
	g.recordChildCheck("/work/pkg/cmd/alpha", ManifestCommand{
		Name:     "alpha",
		Commands: []ManifestCommand{{Name: "nested"}},
	})

	g.reportConflicts()

	assert.Contains(t, attrValue(t, buf, "out of step with the manifest", "detail"), "'nested'",
		"expected the summary to name the unregistered subcommand")
}

// D10 — both hash namespaces are one tracked-file view, so `ignore list` stops
// calling a live rule stale and `doctor` can see a diverged command file.
func TestRegenerateConflicts_TrackedFilesSpansBothHashNamespaces(t *testing.T) {
	t.Parallel()

	g, _, _ := newIssue13Project(t, "ask", "pkg/cmd/alpha/cmd.go\n")

	listing, err := g.ListIgnoreRules()
	require.NoError(t, err)

	assert.Empty(t, listing.StaleRules,
		"a rule that ignore check honours must not be reported stale by ignore list")
	require.Len(t, listing.Entries, 1)
	assert.Equal(t, "pkg/cmd/alpha/cmd.go", listing.Entries[0].Path)

	checked, err := g.CheckIgnorePaths([]string{"pkg/cmd/alpha/cmd.go"})
	require.NoError(t, err)
	assert.True(t, checked[0].Ignored, "ignore check and ignore list must agree")
}

func TestRegenerateConflicts_DivergedUnignoredSeesCommandFiles(t *testing.T) {
	t.Parallel()

	g, _, _ := newIssue13Project(t, "ask", "")

	diverged, err := g.DivergedUnignoredFiles()
	require.NoError(t, err)

	assert.Contains(t, diverged, "pkg/cmd/alpha/cmd.go",
		"doctor must see the command files that will block a regenerate")
}

func TestRegenerateConflicts_DivergedUnignoredExcludesIgnoredCommandFiles(t *testing.T) {
	t.Parallel()

	g, _, _ := newIssue13Project(t, "ask", "pkg/cmd/alpha/cmd.go\n")

	diverged, err := g.DivergedUnignoredFiles()
	require.NoError(t, err)

	assert.NotContains(t, diverged, "pkg/cmd/alpha/cmd.go",
		"a declared divergence is not a doctor finding")
}

// D7 — the --ci flag / `ci` config key implies non-interactive, as it does
// everywhere else in the toolchain. Reading only the CI environment variable
// meant --ci in a terminal still prompted.
func TestRegenerateConflicts_CIConfigKeyImpliesNonInteractive(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "")
	t.Setenv("CI", "")

	g, _, _ := newIssue13Project(t, "ask", "")
	require.False(t, g.ciConfigured(), "the fixture store must not already report CI")

	g.props.Config = testutil.StoreFromYAML(t, "ci: true\n")

	assert.True(t, g.ciConfigured(), "the resolved ci config key must be visible to the generator")
	assert.True(t, g.isNonInteractive(), "--ci must suppress the conflict prompt")
}

// D11 — a dry run must not log a manifest write it does not perform.
func TestRegenerateConflicts_DryRunDoesNotClaimAManifestWrite(t *testing.T) {
	t.Setenv("GTB_NON_INTERACTIVE", "true")

	g, _, buf := newIssue13Project(t, "ask", "")
	g.config.DryRun = true

	require.NoError(t, g.RegenerateProject(context.Background()))

	assert.False(t, buf.ContainsLevel(logger.DebugLevel, "manifest updated successfully"),
		"a dry run must not report the manifest as updated, got: %v", buf.Messages())
}

// D3 on the skeleton path — post-run hash refresh must not adopt a kept file's
// content as the new baseline. `collectSkeletonHashes` hands
// `refreshProjectFileHashes` the manifest's whole skeleton map, not just this
// run's writes, so without an explicit exclusion a kept file's divergence is
// forgotten and the next run overwrites it without asking.
func TestRegenerateConflicts_KeptSkeletonFileKeepsItsStoredHashAfterPostProcessing(t *testing.T) {
	t.Parallel()

	g, fs, _ := newPerimeterTestProject(t, issue13Manifest)

	const rel = "justfile"

	stored := "cafebabecafebabecafebabecafebabecafebabecafebabecafebabecafebabe"
	require.NoError(t, afero.WriteFile(fs, "/work/"+rel, []byte("hand-edited\n"), 0o644))

	m := readIssue13Manifest(t, fs)
	m.Hashes = map[string]string{rel: stored}
	raw, err := yaml.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/manifest.yaml", raw, 0o644))

	g.conflicts.recordKeep(rel, keepReasonDeclined)

	require.NoError(t, g.refreshProjectFileHashes("/work", map[string]string{rel: stored}))

	assert.Equal(t, stored, readIssue13Manifest(t, fs).Hashes[rel],
		"a kept file must keep its stored hash, so it still conflicts next run")
}

// An ignore rule must gate the per-command documentation pages, not just the
// commands index. A project ignoring docs/** had a full docs tree written into
// it regardless; the abort simply hid it on a drifted project.
func TestRegenerateConflicts_IgnoredDocsAreNotWritten(t *testing.T) {
	t.Parallel()

	g, fs, _ := newIssue13Project(t, "ask", "docs/**\n")

	require.NoError(t, g.writeDocFile("/work/docs/commands/alpha/index.md", []byte("generated\n")))

	exists, _ := afero.Exists(fs, "/work/docs/commands/alpha/index.md")
	assert.False(t, exists, "an ignored documentation path must not be written")
}

func TestRegenerateConflicts_UnignoredDocsAreStillWritten(t *testing.T) {
	t.Parallel()

	g, fs, _ := newIssue13Project(t, "ask", "docs/reference/**\n")

	require.NoError(t, g.writeDocFile("/work/docs/commands/alpha/index.md", []byte("generated\n")))

	exists, _ := afero.Exists(fs, "/work/docs/commands/alpha/index.md")
	assert.True(t, exists, "a rule that does not cover the path must not suppress the write")
}

// The legacy boilerplate fallback writes straight to the filesystem rather than
// through writeDocFile, and it is the path that actually runs whenever
// GenerateDocs errors — on keryx, for every one of 67 commands. It needs the
// ignore check of its own.
func TestRegenerateConflicts_LegacyDocsFallbackHonoursIgnore(t *testing.T) {
	t.Parallel()

	g, fs, _ := newIssue13Project(t, "ask", "docs/**\n")
	g.config.Name = "alpha"

	require.NoError(t, g.generateDocs())

	exists, _ := afero.Exists(fs, "/work/docs/commands/alpha/index.md")
	assert.False(t, exists, "the legacy docs fallback must honour .gtb/ignore too")
}

func TestRegenerateConflicts_LegacyDocsFallbackWritesWhenNotIgnored(t *testing.T) {
	t.Parallel()

	g, fs, _ := newIssue13Project(t, "ask", "")
	g.config.Name = "alpha"

	require.NoError(t, g.generateDocs())

	exists, _ := afero.Exists(fs, "/work/docs/commands/alpha/index.md")
	assert.True(t, exists, "an unignored docs path must still be written")
}

// Skeleton files are skipped before their template renders, so they never reach
// the shared resolver. They must still be counted in the run summary.
func TestRegenerateConflicts_PreRenderSkeletonSkipsAreCounted(t *testing.T) {
	t.Parallel()

	g, fs, _ := newIssue13Project(t, "ask", "justfile\n")
	require.NoError(t, afero.WriteFile(fs, "/work/justfile", []byte("hand-written\n"), 0o644))

	g.hashIgnoredFile("justfile")

	assert.Contains(t, g.conflicts.ignored, "justfile",
		"a skeleton file skipped before render must still be counted as ignored")
}

// The commands index is rewritten by every `generate command`. Its manifest
// hash must be rewritten with it, or the next `regenerate project` reports a
// conflict on purely generated content and advises `gtb ignore add` on a file
// the generator owns — manufacturing exactly the drift 0187 exists to recover
// from. Caught by CI, where no AI provider is configured so the boilerplate
// docs path (which updates the index) actually runs.
func TestRegenerateConflicts_CommandsIndexHashIsPersisted(t *testing.T) {
	t.Parallel()

	g, fs, _ := newIssue13Project(t, "ask", "")

	// The fixture manifest declares no docs_layout, so it resolves to flat.
	const idx = "docs/commands/index.md"

	require.NoError(t, fs.MkdirAll("/work/docs/commands", 0o755))
	require.NoError(t, afero.WriteFile(fs, "/work/"+idx,
		[]byte("# CLI\n\n<!-- gtb:commands:start -->\n<!-- gtb:commands:end -->\n"), 0o644))

	require.NoError(t, g.generateCommandsIndex())

	written, err := afero.ReadFile(fs, "/work/"+idx)
	require.NoError(t, err)

	assert.Equal(t, CalculateHash(written), readIssue13Manifest(t, fs).Hashes[idx],
		"the rewritten index must not be left diverged from its recorded hash")
}

// An ignored file is never written, so refreshing its hash from disk adopts
// the developer's edit: removing the rule later found it unmodified and
// overwrote it without asking (#161).
func TestRegenerateConflicts_IgnoredSkeletonFileKeepsItsStoredHashAfterPostProcessing(t *testing.T) {
	t.Parallel()

	const rel = ".goreleaser.yaml"

	g, fs, _ := newIssue13Project(t, "ask", rel+"\n")

	stored := "cafebabecafebabecafebabecafebabecafebabecafebabecafebabecafebabe"
	require.NoError(t, afero.WriteFile(fs, "/work/"+rel, []byte("hand-edited\n"), 0o644))

	m := readIssue13Manifest(t, fs)
	m.Hashes = map[string]string{rel: stored}
	raw, err := yaml.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/manifest.yaml", raw, 0o644))

	require.NoError(t, g.refreshProjectFileHashes("/work", map[string]string{rel: stored}))

	assert.Equal(t, stored, readIssue13Manifest(t, fs).Hashes[rel],
		"an ignored file must keep its stored hash, so un-ignoring it still conflicts")
}

const markedIndexWithProse = "# CLI\n\n<!-- gtb:commands:start -->\n| a | b |\n<!-- gtb:commands:end -->\n\n## Hand-written\n\nProse.\n"

// A commands index holding its markers is managed between them only. Whether
// its stored hash is stale (it conflicted every run) or was adopted by the
// index rehash (it was overwritten), regenerate leaves the page alone (#161).
func TestRegenerateConflicts_AMarkedCommandsIndexIsLeftToTheIndexUpdate(t *testing.T) {
	t.Parallel()

	for name, stored := range map[string]string{
		"stale hash":   "cafebabecafebabecafebabecafebabecafebabecafebabecafebabecafebabe",
		"adopted hash": CalculateHash([]byte(markedIndexWithProse)),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs, buf := newIssue13Project(t, "deny", "")

			const rel = "docs/reference/cli/index.md"

			require.NoError(t, fs.MkdirAll("/work/docs/reference/cli", 0o755))
			require.NoError(t, afero.WriteFile(fs, "/work/"+rel, []byte(markedIndexWithProse), 0o644))

			hash, err := g.writeRenderedSkeletonFile("/work/"+rel, rel, []byte("# stub\n"), map[string]string{rel: stored})
			require.NoError(t, err)

			got, err := afero.ReadFile(fs, "/work/"+rel)
			require.NoError(t, err)
			assert.Equal(t, markedIndexWithProse, string(got), "the prose around the markers is kept")
			assert.Equal(t, CalculateHash(got), hash)
			assert.False(t, buf.ContainsLevel(logger.WarnLevel, "conflict detected"), "a marked index is not a conflict")
		})
	}
}

// A page gtb has always treated as marked stays left to the index update even
// where the splice finds no region, or regenerate would overwrite it unasked.
func TestRegenerateConflicts_ALooselyMarkedIndexWithAnAdoptedHashIsKept(t *testing.T) {
	t.Parallel()

	var (
		s = commandsIndex.start
		e = commandsIndex.end
	)

	for name, tc := range map[string]struct{ rel, page string }{
		"a marker sharing a line": {skeletonCommandsIndex, "# CLI\n\nTable: " + s + "\n| a |\n" + e + "\n"},
		"an unclosed fence first": {skeletonCommandsIndex, "# CLI\n\n```\n" + s + "\n| a |\n" + e + "\n"},
		"inline code on a line":   {skeletonCommandsIndex, "# CLI\n\n```x``` " + s + "\n| a |\n" + e + "\n"},
		"an overlay's flat index": {"docs/commands/index.md", "# CLI\n\n" + s + "\n| a |\n" + e + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs, _ := newIssue13Project(t, "deny", "")

			rel, page := tc.rel, tc.page

			require.NoError(t, fs.MkdirAll(path.Dir("/work/"+rel), 0o755))
			require.NoError(t, afero.WriteFile(fs, "/work/"+rel, []byte(page), 0o644))

			_, err := g.writeRenderedSkeletonFile("/work/"+rel, rel, []byte("# stub\n"), map[string]string{rel: CalculateHash([]byte(page))})
			require.NoError(t, err)

			got, err := afero.ReadFile(fs, "/work/"+rel)
			require.NoError(t, err)
			assert.Equal(t, page, string(got))
		})
	}
}

// An index page someone rewrote is theirs, whatever the overwrite policy, and
// its recorded hash stays so that the next run knows it too.
func TestRegenerateConflicts_ARewrittenIndexIsKept(t *testing.T) {
	t.Parallel()

	const page = "# CLI\n\nHand-written, no markers.\n"

	for _, rel := range []string{skeletonCommandsIndex, "docs/explanation/components/index.md"} {
		t.Run(rel, func(t *testing.T) {
			t.Parallel()

			g, fs, _ := newIssue13Project(t, "allow", "")
			require.NoError(t, afero.WriteFile(fs, "/work/"+rel, []byte(page), 0o644))

			hash, err := g.writeRenderedSkeletonFile("/work/"+rel, rel, []byte("# stub\n"), map[string]string{rel: "cafebabe"})
			require.NoError(t, err)
			assert.Equal(t, "cafebabe", hash)
			assert.Equal(t, page, readOrAbsent(t, fs, "/work/"+rel))
		})
	}
}

// A template overlay may ship an index without markers, which follows the
// overlay for as long as nobody edits it.
func TestRegenerateConflicts_AnUneditedOverlayIndexFollowsItsTemplate(t *testing.T) {
	t.Parallel()

	const page = "# CLI\n\nFrom the overlay.\n"

	g, fs, _ := newIssue13Project(t, "deny", "")
	require.NoError(t, afero.WriteFile(fs, "/work/"+skeletonCommandsIndex, []byte(page), 0o644))

	_, err := g.writeRenderedSkeletonFile("/work/"+skeletonCommandsIndex, skeletonCommandsIndex, []byte("# newer\n"),
		map[string]string{skeletonCommandsIndex: CalculateHash([]byte(page))})
	require.NoError(t, err)
	assert.Equal(t, "# newer\n", readOrAbsent(t, fs, "/work/"+skeletonCommandsIndex))
}
