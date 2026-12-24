package generator

import (
	"bytes"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/spf13/afero"
	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go/errors"
)

const (
	colophonFile         = ".colophon.yaml"
	gitlabGenericUpload  = "gitlab-generic"
	rotationMigrationURL = "https://gtb.phpboyscout.uk/reference/migration/v0.x-generated-gitlab-releases-carry-the-rotation-manifest/"
)

// applyGitLabRotationWiring brings both halves of a colophon-linked rotation
// manifest into line with the signing posture: the hook and upload glob in
// .goreleaser.yaml, and optional_assets in .colophon.yaml. It plans both
// before writing either, and writes neither when one cannot be placed, since
// either half alone breaks a release (spec 0230 D4, D5).
func (g *Generator) applyGitLabRotationWiring(fullPath, relPath string, content []byte, m *Manifest, mayEdit bool) ([]byte, error) {
	want := g.rotationAuthorityWired(g.config.Path) &&
		attachesRotationToRelease(m.ReleaseSource.Backend, m.ReleaseSource.Type, m.Properties.Signing)

	colPath := filepath.Join(g.config.Path, colophonFile)

	col, colExists, err := readIfExists(g.props.FS, colPath)
	if err != nil {
		return nil, errors.Newf("failed to read %s: %w", colophonFile, err)
	}

	newGR, grOK := gitlabGoreleaserRotation(content, want)
	newCol, colOK := colophonRotation(col, colExists, want)

	if grOK && colOK && bytes.Equal(newGR, content) && bytes.Equal(newCol, col) {
		return content, nil
	}

	if refusal := g.gitlabRotationRefusal(relPath, m, want, grOK, colOK, mayEdit); refusal != "" {
		g.adviseGitLabRotation(want, refusal)

		return content, nil
	}

	if err := g.writeRotationHalf(fullPath, relPath, content, newGR, m, true); err != nil {
		return nil, err
	}

	if err := g.writeRotationHalf(colPath, colophonFile, col, newCol, m, colExists); err != nil {
		return nil, err
	}

	g.props.Logger.Info("Updated the release files' rotation manifest lines.", "paths", []string{relPath, colophonFile}, "attached", want)

	return newGR, nil
}

// gitlabRotationRefusal is why gtb writes neither half, or empty when it may
// write both. Only adding is gated on the colophon (spec 0230 D6).
func (g *Generator) gitlabRotationRefusal(relPath string, m *Manifest, want, grOK, colOK, mayEdit bool) string {
	switch {
	case want && !g.colophonReadsOptionalAssets(resolveCIComponentSource(m.Properties.CI.ComponentSource)):
		return "the colophon " + gitlabCIFile + " runs does not read optional_assets: move the cicd pin to " +
			colophonOptionalAssetsCICDFloor + " or later, then run gtb enable signing again"
	case !grOK:
		return relPath + " has no place gtb can put them"
	case !colOK:
		return colophonFile + " has no place gtb can put them"
	case !mayEdit:
		return relPath + " carries a signs: block gtb did not write"
	case g.ignoreRules().IsIgnored(colophonFile):
		return colophonFile + " is listed in .gtb/ignore"
	default:
		return ""
	}
}

func readIfExists(fsys afero.Fs, path string) ([]byte, bool, error) {
	exists, err := afero.Exists(fsys, path)
	if err != nil || !exists {
		return nil, false, err
	}

	raw, err := afero.ReadFile(fsys, path)

	return raw, true, err
}

func (g *Generator) writeRotationHalf(fullPath, relPath string, before, after []byte, m *Manifest, existed bool) error {
	if bytes.Equal(before, after) {
		return nil
	}

	if _, err := g.files().render(fullPath, sharedLines, after); err != nil {
		return errors.Newf("failed to write %s: %w", relPath, err)
	}

	if !existed && m.Hashes != nil {
		m.Hashes[relPath] = calculateHash(after)

		return nil
	}

	g.recordGoreleaserEdit(relPath, before, after, m)

	return nil
}

// adviseGitLabRotation names every line both release files need by hand,
// because one without the other breaks the next release.
func (g *Generator) adviseGitLabRotation(want bool, reason string) {
	lines := []any{
		"reason", reason,
		goreleaserFile + " before.hooks", releaseRotationVerifyHook,
		goreleaserFile + " uploads[" + gitlabGenericUpload + "].extra_files.glob", releaseRotationGlob,
		colophonFile + " optional_assets", releaseRotationGlob,
		"see", rotationMigrationURL,
	}

	if want {
		g.props.Logger.Warn("Release files not modified: add the rotation manifest's lines to both by hand, or a revoked key never reaches your users.", lines...)

		return
	}

	g.props.Logger.Warn("Release files not modified: remove the rotation manifest's lines from both by hand. Until the hook is gone the release fails on the releasemanifest tool gtb just removed.", lines...)
}

// adviseIgnoredGitLabRotation is the advisory for an ignored .goreleaser.yaml.
func (g *Generator) adviseIgnoredGitLabRotation(want bool) {
	g.adviseGitLabRotation(want, goreleaserFile+" is listed in .gtb/ignore")
}

// colophonReadsOptionalAssets reads the colophon include in .gitlab-ci.yml,
// ignored or not, and reports whether the colophon it runs reads the key
// (spec 0230 D6). A file gtb cannot read says no.
func (g *Generator) colophonReadsOptionalAssets(source string) bool {
	raw, err := afero.ReadFile(g.props.FS, filepath.Join(g.config.Path, gitlabCIFile))
	if err != nil {
		return false
	}

	return ciColophonReadsOptionalAssets(raw, source)
}

// ciColophonReadsOptionalAssets is true when the colophon component's image
// input is a release-tools image at or above the floor, or, with no image
// input, when the component comes from source at a cicd version at or above
// the floor. A mirror the manifest records is trusted to carry cicd's tags.
func ciColophonReadsOptionalAssets(ci []byte, source string) bool {
	var doc struct {
		Include yaml.Node `yaml:"include"`
	}

	if yaml.Unmarshal(ci, &doc) != nil {
		return false
	}

	entries := []*yaml.Node{&doc.Include}
	if doc.Include.Kind == yaml.SequenceNode {
		entries = doc.Include.Content
	}

	for _, entry := range entries {
		var inc struct {
			Component string         `yaml:"component"`
			Inputs    map[string]any `yaml:"inputs"`
		}

		if entry.Kind != yaml.MappingNode || entry.Decode(&inc) != nil {
			continue
		}

		from, version, found := strings.Cut(inc.Component, "/colophon@")
		if !found {
			continue
		}

		if image, set := inc.Inputs["image"]; set {
			s, _ := image.(string)

			return imageReadsOptionalAssets(s)
		}

		return from == source && cicdPinReadsOptionalAssets(version)
	}

	return false
}

// gitlabGoreleaserRotation returns the file with the verify hook in
// before.hooks and the glob in the gitlab-generic upload's extra_files when
// want, and without either otherwise, or false when it cannot place them.
func gitlabGoreleaserRotation(content []byte, want bool) ([]byte, bool) {
	if !spliceable(content) {
		return nil, false
	}

	if want {
		return spliceGitLabGoreleaser(content)
	}

	s := unspliceSpans(string(content), [][]removal{
		rotationHookRemovals,
		{{gitlabRotationGlobBlock, 4}, {gitlabRotationGlobLines, anyIndent}},
	})

	return checkedGitLabGoreleaserEdit(content, s, false)
}

func spliceGitLabGoreleaser(content []byte) ([]byte, bool) {
	hasHook, hasGlob := gitlabGoreleaserPlaced(content)
	if hasHook && hasGlob {
		return content, true
	}

	lines := strings.SplitAfter(string(content), "\n")

	if !hasGlob {
		var ok bool
		if lines, ok = insertUploadGlob(content, lines); !ok {
			return nil, false
		}
	}

	if !hasHook {
		var ok bool
		if lines, ok = insertIntoBlock(lines, "before:", "  hooks:", rotationHookBlock, "before:\n  hooks:\n"); !ok {
			return nil, false
		}
	}

	return checkedGitLabGoreleaserEdit(content, strings.Join(lines, ""), true)
}

// insertUploadGlob adds the glob to the gitlab-generic upload: after its
// extra_files list when it has one, else as a new extra_files key at the end
// of the item. It reads the item's lines from the parsed file, so the item's
// position in the list and its keys' order do not matter.
func insertUploadGlob(content []byte, lines []string) ([]string, bool) {
	root, refusal := parseYAMLMapping(content)
	if refusal != "" {
		return nil, false
	}

	item, itemEnd, ok := gitlabGenericItem(root, len(lines))
	if !ok {
		return nil, false
	}

	insert, at := gitlabRotationGlobBlock, lastContentLine(lines, item.Line-1, itemEnd)

	if key, value, found := mappingEntry(item, "extra_files"); found {
		if value.Kind != yaml.SequenceNode || value.Style&yaml.FlowStyle != 0 {
			return nil, false
		}

		insert, at = gitlabRotationGlobLines, lastContentLine(lines, key.Line-1, nextKeyLine(item, key, itemEnd))
	}

	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:at]...)
	out = append(out, insert)

	return append(out, lines[at:]...), true
}

// gitlabGenericItem finds the uploads entry named gitlab-generic and the
// zero-based line index just past it.
func gitlabGenericItem(root *yaml.Node, eof int) (*yaml.Node, int, bool) {
	key, uploads, found := mappingEntry(root, "uploads")
	if !found || uploads.Kind != yaml.SequenceNode || uploads.Style&yaml.FlowStyle != 0 {
		return nil, 0, false
	}

	for i, item := range uploads.Content {
		if item.Kind != yaml.MappingNode || item.Style&yaml.FlowStyle != 0 {
			continue
		}

		if _, name, ok := mappingEntry(item, "name"); !ok || name.Value != gitlabGenericUpload {
			continue
		}

		end := nextKeyLine(root, key, eof)
		if i+1 < len(uploads.Content) {
			end = uploads.Content[i+1].Line - 1
		}

		return item, end, true
	}

	return nil, 0, false
}

// mappingEntry returns a mapping's key and value nodes for name.
func mappingEntry(m *yaml.Node, name string) (*yaml.Node, *yaml.Node, bool) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == name {
			return m.Content[i], m.Content[i+1], true
		}
	}

	return nil, nil, false
}

// nextKeyLine is the zero-based index of the line holding the key after key
// in m, or end when key is the last.
func nextKeyLine(m, key *yaml.Node, end int) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i] == key && i+2 < len(m.Content) {
			return m.Content[i+2].Line - 1
		}
	}

	return end
}

// lastContentLine is the index just past the last line in lines[from:to]
// that is neither blank nor a comment, which belongs to whatever follows.
func lastContentLine(lines []string, from, to int) int {
	end := from + 1

	for i := from + 1; i < to && i < len(lines); i++ {
		if trimmed := strings.TrimSpace(lines[i]); trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			end = i + 1
		}
	}

	return end
}

// gitlabGoreleaserPlaced reports whether goreleaser reads the hook in
// before.hooks and the glob in the gitlab-generic upload's extra_files.
func gitlabGoreleaserPlaced(content []byte) (hook, glob bool) {
	doc, ok := decodeOne(content)
	if !ok {
		return false, false
	}

	before, _ := doc["before"].(map[string]any)
	hooks, _ := before["hooks"].([]any)

	return slices.Contains(hooks, any(releaseRotationVerifyHook)), slices.ContainsFunc(gitlabGenericExtraFiles(doc), isRotationGlobEntry)
}

func gitlabGenericExtraFiles(doc map[string]any) []any {
	uploads, _ := doc["uploads"].([]any)

	for _, u := range uploads {
		item, _ := u.(map[string]any)
		if item["name"] == gitlabGenericUpload {
			files, _ := item["extra_files"].([]any)

			return files
		}
	}

	return nil
}

func isRotationGlobEntry(f any) bool {
	entry, _ := f.(map[string]any)

	return entry != nil && entry["glob"] == releaseRotationGlob
}

// checkedGitLabGoreleaserEdit accepts an edit only when both files decode as
// goreleaser reads them and decode equal once the rotation entries are taken
// out, and the result holds them exactly when want.
func checkedGitLabGoreleaserEdit(original []byte, s string, want bool) ([]byte, bool) {
	was, ok := decodeOne(original)
	if !ok {
		return nil, false
	}

	now, ok := decodeOne([]byte(s))
	if !ok {
		return nil, false
	}

	hook, glob := gitlabGoreleaserPlaced([]byte(s))
	if hook != want || glob != want || strings.Contains(s, releaseRotationVerifyHook) != want || strings.Contains(s, releaseRotationGlob) != want {
		return nil, false
	}

	if !stripGitLabRotationEntries(was) || !stripGitLabRotationEntries(now) || !reflect.DeepEqual(was, now) {
		return nil, false
	}

	return []byte(s), true
}

func stripGitLabRotationEntries(doc map[string]any) bool {
	if !stripFrom(doc, "before", "hooks", func(v any) (bool, bool) {
		hook, isString := v.(string)

		return hook == releaseRotationVerifyHook, isString
	}) {
		return false
	}

	uploads, _ := doc["uploads"].([]any)

	for _, u := range uploads {
		item, _ := u.(map[string]any)
		if item["name"] != gitlabGenericUpload {
			continue
		}

		files, isList := item["extra_files"].([]any)
		if item["extra_files"] != nil && !isList {
			return true
		}

		kept, _ := without(files, func(v any) (bool, bool) { return isRotationGlobEntry(v), true })
		if len(kept) == 0 {
			delete(item, "extra_files")
		} else {
			item["extra_files"] = kept
		}
	}

	return true
}

// colophonRotation returns .colophon.yaml with the glob in optional_assets
// when want, and without it otherwise, or false when gtb cannot place it: a
// flow-style list, an anchor or alias, or a shape the line edit cannot keep.
// An absent file is created holding only the key, and stays absent without.
func colophonRotation(content []byte, exists, want bool) ([]byte, bool) {
	if !exists {
		return createdColophon(want), true
	}

	assets, ok := readOptionalAssets(content)
	if !ok {
		return nil, false
	}

	at := slices.IndexFunc(assets.entries, func(n *yaml.Node) bool {
		return n.Kind == yaml.ScalarNode && n.Value == releaseRotationGlob
	})

	switch {
	case want == (at >= 0):
		return content, true
	case want && assets.key == nil:
		return checkedColophonEdit(content, string(appendTopLevelText(content, colophonRotationBlock)), true)
	case want:
		return addColophonEntry(content, assets.entries)
	case len(assets.entries) == 1:
		return removeColophonKey(content, assets.root, assets.key)
	default:
		lines := strings.SplitAfter(string(content), "\n")
		lines = slices.Delete(lines, assets.entries[at].Line-1, assets.entries[at].Line)

		return checkedColophonEdit(content, strings.Join(lines, ""), false)
	}
}

// createdColophon is the file gtb creates where there is none.
func createdColophon(want bool) []byte {
	if want {
		return []byte(colophonRotationBlock)
	}

	return nil
}

// optionalAssets is the parsed optional_assets key; key is nil without one.
type optionalAssets struct {
	root, key *yaml.Node
	entries   []*yaml.Node
}

// readOptionalAssets parses the key, refusing what the line edit cannot keep:
// CRLF, no final newline, a second document, an alias anywhere, and an
// anchored, flow-style or non-list value.
func readOptionalAssets(content []byte) (optionalAssets, bool) {
	if len(content) > 0 && !spliceable(content) {
		return optionalAssets{}, false
	}

	root, ok := colophonRoot(content)
	if !ok {
		return optionalAssets{}, false
	}

	key, value, found := mappingEntry(root, "optional_assets")
	if !found {
		return optionalAssets{root: root}, true
	}

	if key.Anchor != "" || value.Anchor != "" || value.Kind != yaml.SequenceNode || value.Style&yaml.FlowStyle != 0 {
		return optionalAssets{}, false
	}

	return optionalAssets{root: root, key: key, entries: value.Content}, true
}

// colophonRoot parses .colophon.yaml, which may hold only comments, and
// refuses an alias anywhere in it.
func colophonRoot(content []byte) (*yaml.Node, bool) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, false
	}

	if len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.MappingNode}, true
	}

	root, refusal := parseYAMLMapping(content)
	if refusal != "" || hasAlias(root) {
		return nil, false
	}

	return root, true
}

func hasAlias(n *yaml.Node) bool {
	if n.Kind == yaml.AliasNode {
		return true
	}

	return slices.ContainsFunc(n.Content, hasAlias)
}

// addColophonEntry adds gtb's entry after the author's last, at its indent.
func addColophonEntry(content []byte, entries []*yaml.Node) ([]byte, bool) {
	lines := strings.SplitAfter(string(content), "\n")
	at := entries[len(entries)-1].Line
	last := lines[at-1]
	dash := strings.Index(last, "- ")

	if dash < 0 || strings.TrimSpace(last[:dash]) != "" {
		return nil, false
	}

	lines = slices.Insert(lines, at, last[:dash]+"- "+releaseRotationGlob+"\n")

	return checkedColophonEdit(content, strings.Join(lines, ""), true)
}

// removeColophonKey takes out the key with gtb's only entry, and gtb's comment
// and the blank line before it when they are there as gtb wrote them.
func removeColophonKey(content []byte, root, key *yaml.Node) ([]byte, bool) {
	s := string(content)

	if at := indexAtLineStart(s, colophonRotationBlock); at >= 0 && nextIndentAtMost(s[at+len(colophonRotationBlock):], 0) {
		return checkedColophonEdit(content, removeSpan(s, at, len(colophonRotationBlock), true), false)
	}

	lines := strings.SplitAfter(s, "\n")
	end := lastContentLine(lines, key.Line-1, nextKeyLine(root, key, len(lines)))
	lines = slices.Delete(lines, key.Line-1, end)

	return checkedColophonEdit(content, strings.Join(lines, ""), false)
}

// checkedColophonEdit accepts an edit only when both files decode equal once
// the glob is out of optional_assets, and the result holds it exactly when
// want.
func checkedColophonEdit(original []byte, s string, want bool) ([]byte, bool) {
	was, ok := decodeOne(original)
	if !ok {
		return nil, false
	}

	now, ok := decodeOne([]byte(s))
	if !ok {
		return nil, false
	}

	assets, _ := now["optional_assets"].([]any)
	if slices.Contains(assets, any(releaseRotationGlob)) != want || strings.Contains(s, releaseRotationGlob) != want {
		return nil, false
	}

	stripColophonEntry(was)
	stripColophonEntry(now)

	if len(was) == 0 && len(now) == 0 || reflect.DeepEqual(was, now) {
		return []byte(s), true
	}

	return nil, false
}

func stripColophonEntry(doc map[string]any) {
	assets, isList := doc["optional_assets"].([]any)
	if !isList {
		return
	}

	kept, _ := without(assets, func(v any) (bool, bool) { return v == any(releaseRotationGlob), true })
	if len(kept) == 0 {
		delete(doc, "optional_assets")

		return
	}

	doc["optional_assets"] = kept
}

// appendTopLevelText appends block after a blank line, or makes it the file
// when there is nothing before it.
func appendTopLevelText(content []byte, block string) []byte {
	if len(content) == 0 {
		return []byte(block)
	}

	return []byte(string(content) + "\n" + block)
}
