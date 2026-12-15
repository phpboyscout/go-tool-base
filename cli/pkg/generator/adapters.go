package generator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/afero"

	gochat "gitlab.com/phpboyscout/go/chat"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/chat"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/forge"
)

// ErrUnknownChatProvider names a chat provider no known module registers.
var ErrUnknownChatProvider = errors.NewSentinel("gtb.generator.unknown_chat_provider", "chat provider is not one a known module registers")

// ErrChatProvidersRequired is the ai feature selected with no provider to
// serve it (spec 0194 OQ5).
var ErrChatProvidersRequired = errors.NewSentinel("gtb.generator.chat_providers_required", "the ai feature needs at least one chat provider")

// ErrChatDefaultRequired is several providers linked and no default named:
// the generator does not guess which the author wants (spec 0196 D1).
var ErrChatDefaultRequired = errors.NewSentinel("gtb.generator.chat_default_required", "several chat providers are linked; name the default")

// ErrChatDefaultNotLinked is a default provider outside the linked set.
var ErrChatDefaultNotLinked = errors.NewSentinel("gtb.generator.chat_default_not_linked", "the default chat provider is not one the tool links")

// ErrChatEndpointRequired is a default provider whose module refuses to
// construct without addressing the author has not given (spec 0196 D2).
var ErrChatEndpointRequired = errors.NewSentinel("gtb.generator.chat_endpoint_required", "the default chat provider needs an endpoint")

// KnownChatProviders is every provider a known module registers, in the
// framework's table order. The generator emits an import; whether the running
// tool can be configured for the provider through GTB's wizard is that tool's
// concern, not a precondition for linking it (spec 0194 D5, revised).
func KnownChatProviders() []string {
	entries := chat.ProviderModules()

	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = string(e.Provider)
	}

	return out
}

// DefaultChatProviders is what a new project ships when the operator does not
// narrow the list: every known provider, because a generated tool is
// configured by its consumers the way gtb itself is (spec 0194 OQ4).
func DefaultChatProviders() []string {
	return KnownChatProviders()
}

// ValidateChatProviders rejects names no module registers, and an empty list
// when the ai feature is enabled.
func ValidateChatProviders(providers []string, features []ManifestFeature) error {
	known := KnownChatProviders()

	for _, p := range providers {
		if !slices.Contains(known, p) {
			return errors.Wrapf(ErrUnknownChatProvider, "%q (known: %s)", p, strings.Join(known, ", "))
		}
	}

	if len(providers) == 0 && featureEnabledIn(features, string(props.AiCmd)) {
		return errors.WithHint(ErrChatProvidersRequired,
			"Pass --chat-providers with at least one of "+strings.Join(known, ", ")+", or drop ai from --features.")
	}

	return nil
}

// ValidateChatDefault applies spec 0196's rules for the author's default: with
// ai enabled and several providers linked a default is required; it must be a
// linked provider; and the providers that refuse to construct without an
// endpoint must be given one (openai-compatible and azure-openai a base URL,
// azure-openai an API version, as their modules document). Project and
// location stay optional because gemini-vertex and bedrock fall back to the
// environment for them.
func ValidateChatDefault(d ManifestChatDefault, providers []string, features []ManifestFeature) error {
	if !featureEnabledIn(features, string(props.AiCmd)) {
		return nil
	}

	if err := ValidateChatDefaultProvider(d.Provider, providers, features); err != nil {
		return err
	}

	if d.Provider == "" {
		if len(providers) != 1 {
			return nil
		}

		// One provider is its own default, and its endpoint rules apply.
		d.Provider = providers[0]
	}

	return validateChatEndpoint(d)
}

// ValidateChatDefaultProvider is the provider half of ValidateChatDefault, for
// the wizard's select: required between several providers, and one of them.
// The endpoint half is a later page's.
func ValidateChatDefaultProvider(provider string, providers []string, features []ManifestFeature) error {
	if !featureEnabledIn(features, string(props.AiCmd)) {
		return nil
	}

	if provider == "" {
		if len(providers) > 1 {
			return errors.WithHint(ErrChatDefaultRequired,
				"Pass --chat-default-provider with one of "+strings.Join(providers, ", ")+".")
		}

		return nil
	}

	if !slices.Contains(providers, provider) {
		return errors.Wrapf(ErrChatDefaultNotLinked, "%q (linked: %s)", provider, strings.Join(providers, ", "))
	}

	return nil
}

func validateChatEndpoint(d ManifestChatDefault) error {
	provider := gochat.Provider(d.Provider)

	if provider == gochat.ProviderOpenAICompatible || provider == gochat.ProviderAzureOpenAI {
		if d.BaseURL == "" {
			return errors.Wrapf(ErrChatEndpointRequired, "%s needs --chat-base-url", d.Provider)
		}
	}

	if provider == gochat.ProviderAzureOpenAI && d.APIVersion == "" {
		return errors.Wrapf(ErrChatEndpointRequired, "%s needs --chat-api-version", d.Provider)
	}

	if d.BaseURL != "" {
		if err := gochat.ValidateBaseURL(d.BaseURL, false); err != nil {
			return errors.Wrapf(ErrChatEndpointRequired, "base URL: %v", err)
		}
	}

	return nil
}

// chatDefaultsYAML renders the author's default as the `ai:` section the
// framework reads. The keys are GTB's config schema (pkg/chat/constants.go);
// they are spelled here because the cli builds against the released
// framework and cannot name constants a release ahead of it (Refs #63).
func chatDefaultsYAML(d ManifestChatDefault) []byte {
	var b strings.Builder

	b.WriteString("ai:\n")

	for _, kv := range [][2]string{
		{"provider", d.Provider},
		{"model", d.Model},
		{"base_url", d.BaseURL},
		{"api_version", d.APIVersion},
		{"project", d.Project},
		{"location", d.Location},
	} {
		if kv[1] != "" {
			b.WriteString("  " + kv[0] + ": " + escapeYAML(kv[1]) + "\n")
		}
	}

	return []byte(b.String())
}

// chatModulesFor is the modules the manifest's chat block links. The provider
// list is the record of linked adapters on its own: a tool drives go/chat from
// its own code without the ai feature, which switches GTB's AI-based features
// (#94, revising spec 0194 D4). tool_bridge: false leaves the tool bridge out
// (#104).
func chatModulesFor(c ManifestChat) []string {
	modules := chatModules(c.Providers)

	if c.ToolBridge != nil && !*c.ToolBridge {
		modules = slices.DeleteFunc(modules, func(m string) bool { return m == chat.ToolServerModule })
	}

	return modules
}

// chatProvidersFor is the provider names chat.go declares as link features:
// the manifest's choice, in order, with unknown names and repeats dropped the
// way chatModules drops them.
func chatProvidersFor(providers []string) []string {
	var names []string

	for _, p := range providers {
		if _, ok := chat.ProviderModule(gochat.Provider(p)); !ok || slices.Contains(names, p) {
			continue
		}

		names = append(names, p)
	}

	return names
}

// chatModules maps the manifest's provider names to the modules whose blank
// imports register them, and the tool bridge when a selected local-CLI
// provider needs it (chat.NeedsToolServer). Unknown names are dropped here
// rather than failed: validation is the generate command's job, and a
// manifest edited by hand to name a provider this framework cannot configure
// still regenerates.
func chatModules(providers []string) []string {
	var modules []string

	for _, p := range providers {
		module, ok := chat.ProviderModule(gochat.Provider(p))
		if !ok || slices.Contains(modules, module) {
			continue
		}

		modules = append(modules, module)
	}

	if slices.ContainsFunc(providers, func(p string) bool { return chat.NeedsToolServer(gochat.Provider(p)) }) {
		modules = append(modules, chat.ToolServerModule)
	}

	slices.Sort(modules)

	return modules
}

// forgeModules maps the enabled forge features to their adapter modules, in
// catalogue order, deduplicated (gitea and codeberg share one).
// enabledForges is the forge feature IDs forge.go declares as link features,
// in catalogue order.
func enabledForges(features []ManifestFeature) []string {
	var forges []string

	for _, d := range templates.Catalogue() {
		if d.Kind == props.KindForge && featureEnabledIn(features, string(d.ID)) {
			forges = append(forges, string(d.ID))
		}
	}

	return forges
}

func forgeModules(features []ManifestFeature) []string {
	var modules []string

	for _, d := range templates.Catalogue() {
		if d.Kind != props.KindForge || !featureEnabledIn(features, string(d.ID)) {
			continue
		}

		// A forge feature's ID is its forge type (github, gitlab, gitea,
		// codeberg, bitbucket), so the type table answers for the feature.
		module, ok := forge.ModuleFor(string(d.ID))
		if !ok || slices.Contains(modules, module) {
			continue
		}

		modules = append(modules, module)
	}

	slices.Sort(modules)

	return modules
}

// syncAdapterFiles rewrites cmd/<name>/chat.go and forge.go from the manifest
// on regenerate. The manifest is the source of truth and the files follow it,
// so a provider removed from the manifest leaves the binary on the next
// regenerate, and nothing the tool does not use leaves a file: chat.go
// exists while a provider is linked or the ai feature is on, forge.go while a
// forge feature is enabled, the way keychain.go follows keychain (spec 0197
// D8, extended 2026-09-19). A manifest with no chat block had the default
// recorded by syncDerivedManifestFields before rendering (spec 0194 D7).
func (g *Generator) syncAdapterFiles(m *Manifest) error {
	name := m.Properties.Name
	withDefaults := chatDefaultsFor(m.Properties)

	chatFile := filepath.Join("cmd", name, "chat.go")
	if chatFileWanted(m.Properties) {
		if err := g.writeGeneratedGoFile(chatFile, templates.SkeletonChatProviders(
			chatProvidersFor(m.Properties.Chat.Providers),
			chatModulesFor(m.Properties.Chat),
			!withDefaults.IsZero(),
		)); err != nil {
			return err
		}
	} else if err := g.removeGeneratedFile(chatFile); err != nil {
		return err
	}

	if err := g.syncChatDefaultsBundle(g.config.Path, name, withDefaults); err != nil {
		return err
	}

	forgeFile := filepath.Join("cmd", name, "forge.go")
	if forges := enabledForges(m.Properties.Features); len(forges) > 0 {
		if err := g.writeGeneratedGoFile(forgeFile, templates.SkeletonForgeAdapters(forges, forgeModules(m.Properties.Features))); err != nil {
			return err
		}
	} else if err := g.removeGeneratedFile(forgeFile); err != nil {
		return err
	}

	if err := g.syncConfigFormatsFile(name, m.Properties.Config.Formats, m.Properties.Config.Sources); err != nil {
		return err
	}

	if err := g.syncLinkFiles(name, m.Properties.Features); err != nil {
		return err
	}

	return g.syncFeatureFiles(scaffold.Vars{Name: name, ModulePath: manifestModulePath(*m)}, templates.Descriptions, m.Properties.Features)
}

// removeGeneratedFile deletes a generated file the manifest no longer calls
// for; absence is not an error, and a .gtb/ignore rule keeps it.
func (g *Generator) removeGeneratedFile(relPath string) error {
	if !g.managedGeneratedFile(relPath) {
		return nil
	}

	fullPath := filepath.Join(g.config.Path, relPath)

	if err := g.props.FS.Remove(fullPath); err != nil && !os.IsNotExist(err) {
		return errors.Newf("failed to remove %s: %w", relPath, err)
	}

	return nil
}

// chatFileWanted: chat.go exists while the manifest links a provider, and
// under the ai feature whatever the list says, so that chat.providers: []
// with ai on is still a file and keeps its meaning (spec 0197 D9).
func chatFileWanted(p ManifestProperties) bool {
	return len(chatProvidersFor(p.Chat.Providers)) > 0 || featureEnabledIn(p.Features, string(props.AiCmd))
}

// chatDefaultsFor is the author's default gated on the ai feature, the way
// chatModulesFor gates the imports: no ai, no bundle.
func chatDefaultsFor(p ManifestProperties) ManifestChatDefault {
	if !featureEnabledIn(p.Features, string(props.AiCmd)) {
		return ManifestChatDefault{}
	}

	return p.Chat.Default
}

// chatBundleDir is where a tool's author defaults for chat live, relative to
// the project: cmd/<name>/chat, re-rooted by chat.go so that assets/config.yaml
// sits at the path the framework's defaults layer opens (spec 0196 D4).
func chatBundleDir(name string) string {
	return filepath.Join("cmd", name, "chat")
}

// syncChatDefaultsBundle writes the defaults bundle (embedded defaults and the
// init template, same content) under the project root, or removes it when the
// manifest has no default. The root is a parameter because generate writes to
// its destination path and regenerate to g.config.Path.
func (g *Generator) syncChatDefaultsBundle(root, name string, d ManifestChatDefault) error {
	dir := filepath.Join(root, chatBundleDir(name))

	if d.IsZero() {
		if err := g.props.FS.RemoveAll(dir); err != nil && !os.IsNotExist(err) {
			return errors.Newf("failed to remove %s: %w", dir, err)
		}

		return nil
	}

	content := chatDefaultsYAML(d)

	for _, rel := range []string{"assets/config.yaml", "assets/init/config.yaml"} {
		full := filepath.Join(dir, rel)

		if err := g.props.FS.MkdirAll(filepath.Dir(full), DefaultDirMode); err != nil {
			return errors.Newf("failed to create directory %s: %w", filepath.Dir(full), err)
		}

		if err := afero.WriteFile(g.props.FS, full, content, DefaultFileMode); err != nil {
			return errors.Newf("failed to write %s: %w", full, err)
		}
	}

	return nil
}

// recoverChatToolBridge reads the tool bridge opt-out back from chat.go: a
// local CLI linked without go/chat-mcptools is tool_bridge: false (#104).
// Nil, the default rule, otherwise.
func (g *Generator) recoverChatToolBridge(providers []string) *bool {
	if !slices.ContainsFunc(providers, func(p string) bool { return chat.NeedsToolServer(gochat.Provider(p)) }) {
		return nil
	}

	matches, err := afero.Glob(g.props.FS, filepath.Join(g.config.Path, "cmd", "*", "chat.go"))
	if err != nil || len(matches) == 0 {
		return nil
	}

	src, err := afero.ReadFile(g.props.FS, matches[0])
	if err != nil || strings.Contains(string(src), `"`+chat.ToolServerModule+`"`) {
		return nil
	}

	return new(false)
}

// recoverChatProviders reads cmd/<name>/chat.go on a from-scratch rebuild.
// A file the generator wrote since #81 declares the author's exact choice
// through props.DeclareLinks and that is returned verbatim. An older file
// records modules only, so the recovered list is the widest reading of what
// the binary links. Nil when the file is absent.
func (g *Generator) recoverChatProviders() []string {
	matches, err := afero.Glob(g.props.FS, filepath.Join(g.config.Path, "cmd", "*", "chat.go"))
	if err != nil || len(matches) == 0 {
		return nil
	}

	src, err := afero.ReadFile(g.props.FS, matches[0])
	if err != nil {
		return nil
	}

	if declared := declaredLinks(src, "ChatLinkPrefix"); len(declared) > 0 {
		return declared
	}

	var providers []string

	for _, entry := range chat.ProviderModules() {
		if strings.Contains(string(src), `"`+entry.Module+`"`) {
			providers = append(providers, string(entry.Provider))
		}
	}

	return providers
}

// declaredLinks returns the string arguments of the props.DeclareLinks call
// whose first argument is the named prefix constant, or nil when the source
// has none or does not parse.
func declaredLinks(src []byte, prefix string) []string {
	file, err := parser.ParseFile(token.NewFileSet(), "", src, 0)
	if err != nil {
		return nil
	}

	var names []string

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 || !isSelector(call.Fun, "DeclareLinks") || !isSelector(call.Args[0], prefix) {
			return true
		}

		for _, arg := range call.Args[1:] {
			if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if name, err := strconv.Unquote(lit.Value); err == nil {
					names = append(names, name)
				}
			}
		}

		return false
	})

	return names
}

func isSelector(expr ast.Expr, name string) bool {
	sel, ok := expr.(*ast.SelectorExpr)

	return ok && sel.Sel.Name == name
}
