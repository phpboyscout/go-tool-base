---
title: generate Command
description: Framework-developer command to scaffold new projects, commands, flags, and docs with the gtb CLI.
date: 2026-06-26
tags: [reference, commands, generate, scaffolding, gtb]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# `generate` Command

`gtb generate` scaffolds new projects and commands. It is part of the
**framework-developer** CLI (the `gtb` binary), used while building a tool, not a
runtime command shipped in your tool. See the
[Scaffolding](../../how-to/framework-cli/scaffold-project.md) and
[Generating Commands](../../how-to/framework-cli/generate-commands.md) how-tos for
task walkthroughs.

## Usage

```bash
gtb generate <subcommand> [flags]
```

## Subcommands

| Subcommand | Purpose |
|---|---|
| `project` | Generate a new project skeleton. |
| `command` | Generate a new command or subcommand. |
| `add-flag` | Add a flag to an existing command. |
| `command protect <command-path>` | Add the `.gtb/ignore` rule that keeps a command's files as you write them. |
| `command unprotect <command-path>` | Remove that rule. |
| `docs` | Generate Markdown documentation for a command or package. |
| `man` | Generate roff man pages for the command tree. |

### `generate project`

Generate a new project skeleton. Run without `--name` (or without `--repo` for
a hosted project) in an interactive terminal to launch the wizard, whose pages
are described in the [wizard guide](project-wizard.md);
otherwise supply the flags directly. The wizard and the flags produce the same
manifest.

**Core:**

| Flag | Default | Description |
|------|---------|-------------|
| `--name, -n` | — | Project name (e.g. `als`). |
| `--repo, -r` | — | Repository in `org/repo` format. |
| `--forge-backend` | `github` | The forge the project is hosted on: `github`, `gitlab`, `gitea`, `codeberg` or `bitbucket`. Decides the release source, the host default, the CI skeleton (only GitHub and GitLab ship one; the others get no CI files and the run says so) and the release config. Gitea and Codeberg release through goreleaser's Gitea API (`gitea_urls`, token type `gitea`). goreleaser cannot release to Bitbucket, so a Bitbucket project's `.goreleaser.yaml` disables the forge release, and generate and every command that writes the manifest warn: release such a tool on the static channel (`--release-channel static`). Recorded as `release_source.backend` and enables the forge's feature. Replaces `--git-backend`, which is gone. |
| `--no-forge` | `false` | The project is not hosted on a forge: no backend, no repository; requires `--module`. |
| `--module` | *(`<host>/<org>/<repo>`)* | Go module path. Required with `--no-forge`; otherwise an override for a vanity import path. Recorded as `module_path`. |
| `--forge-credentials` | — | Further forges to enable for credential capture (their `init <forge>` wizard and adapter), never the release source. |
| `--release-channel` | *(`forge` when hosted)* | Where self-update releases from when `update` is enabled. `forge` reads the backend's releases and needs a hosted project. `static` reads a pointer and per-tag manifests under `--release-base-url` with no forge involved ([spec 0203](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0203-the-static-release-channel)); it is the one channel a `--no-forge` project can take. `direct` was withdrawn and is refused by name. Recorded as `release_source.type`. |
| `--homebrew-tap` | | Publish a Homebrew cask to this tap on each release: `<owner>/<name>` on the project's own forge, GitLab or GitHub only, and refused for a private project off the static channel ([spec 0212](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0212-a-generated-tool-can-publish-to-a-homebrew-tap); [how-to](../../how-to/framework-cli/publish-to-homebrew.md)). Recorded as `properties.homebrew.tap`. |
| `--release-base-url` | | The static channel's location: an `https` URL with no userinfo, query or placeholder host, under which the release publishes `latest.json` and `<tag>/release.json` ([layout](../static-release-channel.md)). Required with `--release-channel static`, refused with any other. Recorded as `release_source.static.base_url`; `gtb set release_source.static.base_url` changes it (set the URL before switching the type). |
| `--host` | *(backend's canonical host)* | Git host, for a self-managed instance. Required for `gitea`, which has no canonical host. |
| `--private` | `false` | Mark the repository private (requires a token for updates). |
| `--description, -d` | `A tool built with gtb` | Project description. |
| `--features, -f` | `update,init,mcp,docs,doctor,changelog,keychain` | Features to enable: see [below](#features). The flag **replaces** the default set rather than adding to it. A forge name is refused here; the forge is chosen with `--forge-backend`. |
| `--feature-option` | — | Set a feature's option, `<feature>.<option>=<value>`; repeatable. The feature must be one the run enables and the value one of the option's choices (see the [set reference](set.md#feature-options)). Recorded on the feature's entry under `features`; `gtb set features.<feature>.<option>` changes it later. `mcp.mode=direct` publishes one native MCP tool per command (see [AI Agents & MCP](../../explanation/components/mcp-agents.md#compact-and-direct-publication)). `plugins.key-source` and `plugins.verification` set the plugin host's. |
| `--plugin-key` | — | With the `plugins` feature, a plugin key to embed: an armored OpenPGP public key file, copied into `internal/trustkeys/plugins/` before the first commit; repeatable. A private key, or more than one key in a file, is refused. With no `--plugin-key`, an interactive run with `sigillum` on the `PATH` offers to make the key: mint it from an AWS KMS key or a PEM private key, generate a local RSA key and mint from it (the private half is written unencrypted, and outside the project), or skip. A run that ends with no key warns and prints the `sigillum` commands; the tool refuses its plugin commands until a key is embedded ([spec 0223](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0223-a-tool-can-ship-heavyweight-commands-as-a-plugin) D70, D71). Not recorded in the manifest: the key files are. |
| `--chat-providers` | *(none)* | `go/chat` provider modules wired into the binary, for the tool's own code or for the `ai` feature, recorded as `chat.providers`: see [adapters](#adapters). Independent of `ai`; with `ai` and no list, every known provider; an explicit empty list with `ai` is refused. |
| `--chat-default-provider` | *(the only provider, when one is linked)* | The tool's default chat provider. Required when `--chat-providers` links more than one: the generator does not choose for you. Must be one of the linked providers. Recorded as `chat.default.provider` and shipped as the tool's embedded default: see [chat defaults](#chat-defaults). |
| `--chat-default-model` | *(the provider module's choice)* | Default model for the default provider. |
| `--chat-base-url` | — | API endpoint for the default provider. Required by `openai-compatible` and `azure-openai`; HTTPS, no userinfo, no placeholder host. |
| `--chat-api-version` | — | Dated API version. Required by `azure-openai`, which has no default. |
| `--chat-project` | — | Cloud project, for `gemini-vertex` (optional; falls back to `GOOGLE_CLOUD_PROJECT` at runtime). |
| `--chat-location` | — | Region, for `gemini-vertex` and `bedrock` (optional; falls back to the platform's environment at runtime). |
| `--chat-tool-bridge` | `true` | Whether `cmd/<name>/chat.go` links `go/chat-mcptools`, the tool bridge `claude-local` and `codex-local` need to accept tools. Only matters when one of them is linked. `false` ships no MCP SDK and leaves those providers refusing tools; recorded as `chat.tool_bridge: false`, and unrecorded otherwise. |
| `--go-version` | *(running toolchain)* | Go version for `go.mod`. Recorded as `version.go`; `regenerate` renders that, never the toolchain it happens to run on. |
| `--telemetry-endpoint` | — | Where the `telemetry` feature sends usage events, an `http` or `https` URL. Plain `http` is accepted for a collector on a private network and every generate and regenerate warns about it. Recorded as `telemetry.endpoint`. |
| `--telemetry-otel-endpoint` | — | OpenTelemetry collector endpoint. Recorded as `telemetry.otel_endpoint`. |
| `--auto-initialise` | `false` | Run the first-run bootstrap automatically when the config is missing. Recorded as `bootstrap.auto_initialise`. |
| `--skip-config-check` | — | Commands that run without a config file (repeatable). Recorded as `bootstrap.skip_config_check`. |
| `--auxiliary-commands` | — | Commands that take the root pre-run's auxiliary fast path (repeatable). Recorded as `bootstrap.auxiliary_commands`. |
| `--config-layers` | *(framework default)* | Config-stack layers the tool wires, lowest precedence first; the order is the precedence. `defaults` must be lowest, `flags` highest, and `project` below `env`. Recorded as `config.layers`. |
| `--config-formats` | *(none)* | Config formats the tool reads beyond YAML, which is built in: `toml`, `json`, `hcl`, `ini`, `xml`, `dotenv`, `properties`. Each is a blank import in `cmd/<name>/config.go`. Recorded as `config.formats`. |
| `--config-format` | `yaml` | The format of the tool's own config file, the one `init` writes: `yaml`, `toml`, `json` or `hcl`, and it must be in `--config-formats` unless it is YAML. Recorded as `config.format`. |
| `--config-dir` | `home` | Where the tool's user directory lives: `home` is `~/.<tool>`, `xdg` is `$XDG_CONFIG_HOME/<tool>` (`~/.config/<tool>` when that is unset). An `xdg` tool's name must be usable as a single directory name. Recorded as `config.dir`, and only when `xdg`. |
| `--config-key-case` | `folded` | How config keys compare in every Store the tool builds: `folded`, where `Log.Level` and `log.level` are one key, or `exact`, where each key keeps its case. Recorded as `config.key_case`, and only when `exact`. Changing it on an existing project warns, since it changes how users' existing files read. |
| `--config-source` | — | A config source slot as `name=kind`, repeatable, in precedence order. Kinds: `file`, `keychain`, `vault`, `consul`, `aws-s3`, `aws-ssm`, `aws-secrets`, `azure-blob`, `azure-keyvault`, `azure-appconfig`, `gcp-gcs`, `gcp-secret`, `gcp-parameter`, and the override-only `etcd`, `sftp`, `billy`, `iofs`, `afero`. Without `--config-layers` the slots sit above the defaults and below the user's own files; with it, the list must place every slot by name. A `keychain` slot enables the keychain feature, and any slot fills an empty `--env-prefix` from the project name. Recorded as `config.sources`; `gtb set` does not take it. |
| `--config-source-optional` | — | Slots the tool may run without; a slot is required otherwise. |
| `--config-source-writable` | — | Slots the tool may write to; a slot is read-only otherwise, except a `keychain` one. |
| `--help-type` | `none` | Help channel type: `slack`, `teams`, or `none` (with `--slack-*`/`--teams-*`). |
| `--path, -p` | `.` | Destination path. |
| `--overwrite` | `ask` | File-conflict handling: `allow`, `deny`, or `ask`. A file already in the destination that gtb did not create is a conflict like an edited one, so generating into an existing repository keeps it under `deny` or with no terminal, and names it in the summary as `not created by gtb`. A file with exactly the content gtb would write is not a conflict. |
| `--no-verify` | `false` | Skip `go mod tidy` and `golangci-lint` after generation; exit 0 unverified. Without it a failed or unavailable step exits 3 with its reason (see [regenerate's exit codes](regenerate.md#exit-codes-emitted-is-not-verified)). Either way `go.mod` carries the direct requirements the scaffold's imports imply. |
| `--env-prefix` | — | Env-var prefix for config overrides (e.g. `MY_APP`). |
| `--update-policy` | *(framework default: disabled)* | Self-update posture: `disabled`, `prompt`, or `enabled`. |
| `--update-check-interval` | *(framework default: 24h)* | Interval between self-update checks, as a Go duration (e.g. `24h`, `168h`). |
| `--mcp-enable` | — | Put the command at this slash path on the MCP surface, such as `update` or `config/set`; repeatable. Read-only built-ins are on without it. A built-in of a feature the run does not select is refused. Recorded as `properties.mcp.enable`. |
| `--mcp-withhold` | — | Keep the command at this slash path, and everything beneath it, off the MCP surface; repeatable. Recorded as `properties.mcp.withhold`. The wizard's MCP page starts from both flags, and its ticks win for every command it lists. |
| `--ci-component-source` | *(gitlab.com/phpboyscout/cicd)* | Override the `phpboyscout/cicd` component include base in the scaffolded GitLab pipeline. |
| `--template` | — | Custom template overlay source `<src>@<ref>` (local path or forge repo); repeatable, layered in order. |

**Help channel** (used when `--help-type` is `slack`/`teams`): `--slack-channel`, `--slack-team`, `--teams-channel`, `--teams-team`. The channel is required for its type; a type outside `slack`, `teams`, `none` is refused.

<a id="features"></a>
**Features** accepted by `--features`:

| Group | Values | Notes |
|-------|--------|-------|
| Built-in commands (default on) | `update`, `init`, `docs`, `doctor`, `changelog` | Wired via `props.SetFeatures`. |
| Built-in commands (opt-in) | `ai`, `config`, `telemetry`, `man` | |
| Forges | *(not selectable here)* | A forge feature is implied by `--forge-backend` (one) and `--forge-credentials` (more). Each enabled forge feature adds that forge's `init <forge>` credential wizard, config section, embedded asset bundle and linked adapter. After generation `gtb enable <forge>` / `gtb disable <forge>` still toggle them. Constants live in `pkg/setup/forge`, not `props`. |
| Links (build-time) | `keychain`, `mcp`, `plugins` | Not `SetFeatures` toggles: each selects a `cmd/<name>/<id>.go` blank import, which the manifest's entry owns. `gtb enable <id>`/`gtb disable <id>` write or remove the file; a hand-deleted file comes back on the next regenerate. `mcp` defaults on (a manifest that says nothing links it; leaving it out of `--features` records `mcp: false`), the keychain and `plugins` off. A binary without `mcp.go` ships without `go/mcp` and the MCP SDK. |
| Plugin host (preview) | `plugins` | The [plugin host](../../explanation/components/plugins.md), a preview. It also writes `internal/trustkeys/plugins.go`, the `internal/trustkeys/plugins/` key directory and two root constants. Its options are `plugins.key-source` (`embedded`, `external` or `both`) and `plugins.verification` (`on` or `off`), fixed when the tool is built. |

`--features` replaces the default set rather than extending it, so a selection
must name every feature the tool should ship with: `--features gitlab` alone
yields a tool with the six default built-ins **off**. An unrecognised name is
rejected before anything is written.

Every feature can be toggled after generation with
[`gtb enable`/`gtb disable`](enable-disable.md), which leaves the tree in line
in one command: the root command, the adapter files and any derived field a
newly enabled feature needs (the `ai` feature's provider list) are written by
the same run, and no `regenerate` is needed afterwards.

<a id="adapters"></a>
**Adapters.** A chat provider or a forge is a module the tool blank-imports
from its own `main` package, and the generator writes those imports from the
manifest into two `DO NOT EDIT` files beside `keychain.go`. Each exists only
while the tool uses it: `chat.go` while a provider is linked or `ai` is on,
`forge.go` while a forge feature is enabled. A tool with neither has neither file.

Two things are easy to run together and are deliberately separate. **`chat.providers`**
is the wiring: which provider modules the binary links, a shortcut for a tool that
uses `go/chat` from its own code as much as for one that uses GTB's AI features, and
the place new providers appear as they become available. **The `ai` feature** is the
switch for GTB's AI-based features: the `ai` config section and `ai.provider`, the
`init ai` wizard, `docs ask`, the chat defaults bundle and the doctor check. A tool
can link providers without `ai` (keryx does), and `ai` needs at least one linked
provider to do anything.

| File | Derived from | Modules |
|------|--------------|---------|
| `cmd/<name>/chat.go` | `chat.providers` in the manifest, whether or not `ai` is enabled | `claude`, `claude-local` → `go/chat-anthropic`; `openai`, `openai-compatible`, `codex-local` → `go/chat-openai`; `gemini`, `gemini-vertex`, `agy-local` → `go/chat-gemini`; `bedrock` → `go/chat-bedrock`; `azure-openai` → `go/chat-openai-azure`; and `go/chat-mcptools` when `claude-local` or `codex-local` is linked, unless `chat.tool_bridge: false` |
| `cmd/<name>/forge.go` | the enabled forge features, implied by `--forge-backend` and `--forge-credentials` | `github` → `go/forge-github`; `gitlab` → `go/forge-gitlab`; `gitea`, `codeberg` → `go/forge-gitea`; `bitbucket` → `go/forge-bitbucket` |

Nothing is linked unless asked: `--chat-providers` names the list, and the `ai`
feature with no list takes every known provider, since a tool that offers GTB's
AI features is configured by its consumers the way `gtb` itself is. Generation only emits the
import; what the running tool's `init` wizard and `doctor` can set up for a
provider is a separate, narrower question (today: the three API-key providers
and the local CLIs, which need nothing; Vertex, Bedrock and Azure are
configured through `go/chat`'s own settings). A name no module registers is
refused, at generation and at regenerate.

**A durable override is a manifest field, never a deleted file.** Every `DO
NOT EDIT` file under `cmd/<name>/` (`chat.go`, `forge.go`, `keychain.go`, the
`chat/assets` bundle) is re-emitted from the
manifest by every command that writes the manifest, so its presence is a fact
about the manifest and its absence is temporary. To ship no chat provider with
`ai` on, set `chat.providers: []`; to drop the linked modules, `gtb unset
chat.providers` (`gtb disable ai` turns the AI features off and leaves the
wiring, saying so); to drop the tool bridge from a `claude-local` or
`codex-local` tool that passes no tools, `gtb set chat.tool_bridge false`; to
drop the keychain, `gtb disable keychain`; to turn
signing off, `gtb disable signing`. A project generated before the `chat:`
block existed has no block at all, and gets the full list written into its
manifest the first time it is regenerated (or `enable ai` is run) with `ai`
enabled.

**The generated `go.mod` names no `gtb` tool line.** The manifest's
`version.gtb` is the pin, `regenerate` refuses an older gtb, and the README
tells the reader to install gtb from a release and run `gtb update --version <version>`.
Nor does it name golangci-lint or mockery: the justfile and CI run the installed
binaries, and the golangci-lint tool line pinned v1 and dragged an old viper
whose `cloud.google.com/go/compute` made `go mod tidy` ambiguous the moment
`chat-gemini` was linked. Only the framework's own `cmd/changelog` and
`cmd/docs` remain.

**Every author setting has one home.** Each flag above that says "recorded as" names the manifest field it writes, and `regenerate` reads that field back unchanged; `cli/pkg/generator/author_settings.go` is the table, and a test holds it and `SkeletonConfig` to each other (spec [0197](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0197-author-settings-as-one-surface) D1, D2). Nothing about a generated project depends on the machine `regenerate` runs on.

<a id="chat-defaults"></a>
**Chat defaults.** AI in a generated tool is one decision with several parts:
which providers to link, which is the default, which model, and the endpoint a
few providers need. The manifest records the answer under `chat:` and the
generator ships it as the tool's lowest config layer, beside the file that
links the modules:

```yaml
chat:
  providers: [claude, claude-local]
  default:
    provider: claude
    model: claude-opus-5     # optional
    base_url: ""             # openai-compatible, azure-openai
    api_version: ""          # azure-openai
    project: ""              # gemini-vertex
    location: ""             # gemini-vertex, bedrock
```

| File | Role |
|------|------|
| `cmd/<name>/chat/assets/config.yaml` | The author's defaults, registered by `chat.go` as an `ai` defaults bundle. The lowest layer of the running tool's config: an end user's own file overrides every key. |
| `cmd/<name>/chat/assets/init/config.yaml` | The same values as an `init` template, so a tool with the `init` feature seeds them into the end user's file as a visible, editable starting point. |

Both are `DO NOT EDIT` files rewritten from the manifest by `regenerate
project`, and both are absent when the manifest names no default. One linked
provider is its own default. With several, name one: an older manifest that
links several and names none regenerates without an author default and warns
naming `chat.default.provider`; the tool then falls back to its runtime
resolution. Credentials never appear in the manifest or these files; they are
the end user's, captured by `init ai` or supplied through the environment.

**Git lifecycle** (the new project is git-initialised with an initial commit by default):

| Flag | Default | Description |
|------|---------|-------------|
| `--no-git` | `false` | Skip the post-generation git init and initial commit. |
| `--push` | `false` | After the initial commit, add the derived remote as `origin` and push (push failures are non-fatal). Conflicts with `--no-git`. |
| `--git-branch` | `main` | Default branch the initial commit lands on. |

**Release signing** (off by default; supplying `--signing-email` implies `--signing`):

| Flag | Default | Description |
|------|---------|-------------|
| `--signing` | `false` | Enable consumer-side release-signature verification (scaffolds `internal/trustkeys`, wires `props.Signing`). |
| `--signing-require-checksum` | `false` | Fail a self-update closed without a verified checksum. Safe from day one. Recorded as `signing.require_checksum`; renders `props.Tool.Signing.RequireChecksum`. |
| `--signing-require-signature` | `false` | Fail a self-update closed without a valid signature. Not before your first signed release has shipped: an unsigned release then fails every consumer's update. Recorded as `signing.require_signature`. |
| `--signing-email` | — | Release WKD email (`external_key_email`); enables the external trust-anchor leg. |
| `--signing-key-source` | `both` | Trust-anchor source: `embedded`, `external`, or `both`. |
| `--signing-require-external-crosscheck` | `false` | Fail signing closed when the external (WKD) resolver is unreachable. |
| `--signing-key-id` | — | Signing key id/ARN/alias (or PEM path for `local`) the release pipeline signs with; wires the GoReleaser signs block. Refused without `--signing` or `--signing-email`, since only the signing path renders it. |
| `--signing-backend` | *(aws-kms when `--signing-key-id` set)* | Signing backend for the release pipeline: `aws-kms` or `local`, the two `sigillum` links. |
| `--signing-kms-region` | *(eu-west-2)* | AWS region for the `aws-kms` backend. |
| `--signing-public-key` | *(internal/trustkeys/keys/signing-key-v1.asc)* | Path to the embedded public key the signature identifies. |

#### Environment

| Variable | Effect |
|---|---|
| `GTB_FRAMEWORK_REPLACE=<dir>` | **Development only.** Every `go.mod` the generator writes (on `generate project` and on `regenerate`) gains `replace gitlab.com/phpboyscout/go-tool-base => <dir>`, so a scaffold tidies and builds against that framework working tree rather than the latest release. The e2e suite sets it to the repo root; set it yourself to test a template change against a branch. It is read at render time and recorded nowhere: regenerate with it unset and the directive is gone. Never publish a project with it set. |

### `generate command`

Generate a new command or subcommand (optionally AI-converted from a script).

| Flag | Default | Description |
|------|---------|-------------|
| `--name, -n` | — | Command name (kebab-case). |
| `--short, -s` / `--long, -l` | — | Short / long help text. |
| `--parent` | `root` | Parent command to nest under; use `parent/child` for deep nesting. |
| `--args` | — | Positional-arg validator: `NoArgs`, `ArbitraryArgs`, `OnlyValidArgs`, `ExactArgs(n)`, `MinimumNArgs(n)`, `MaximumNArgs(n)` or `RangeArgs(min, max)`. |
| `--arg-name` | — | Name for a positional argument in the usage line (repeatable, in order). Replaces the recorded names. See [Name the arguments](../../how-to/framework-cli/generate-commands.md#name-the-arguments). |
| `--clear-arg-names` | `false` | Drop the recorded argument names. Mutually exclusive with `--arg-name`. |
| `--alias, -a` | — | Command alias(es) (repeatable). |
| `--flag, -f` | — | Flag spec(s) to add (repeatable): `name:type:description:persistent:shorthand:required:default:defaultIsCode`. |
| `--assets` | `false` | Include assets-directory support. |
| `--script` | — | Path to a script (bash/python/js) to convert to Go. Mutually exclusive with `--prompt`. |
| `--prompt` | — | Natural-language description (or a file path) to generate from. Mutually exclusive with `--script`. |
| `--max-steps` | `0` (→20) | Max repair-agent reasoning steps. |
| `--non-interactive` | *(true when `CI` is set)* | Never pause for input: disables the repair agent's `query_user` tool. |
| `--persistent-pre-run` / `--pre-run` | `false` | Generate the corresponding hook. A persistent pre-run also runs for every command below, once each, outermost first and after the framework's own. |
| `--flags-hook` | `false` | Generate a `Flags<Name>` hook, called while the command is built, that can add flags to it ([Add flags from your own code](../../how-to/framework-cli/generate-commands.md#4c-add-flags-from-your-own-code)). |
| `--with-initializer` | `false` | Generate an Initializer for this command. |
| `--with-config-validation` | `false` | Generate a config-validation stub for this command. |
| `--force` | `false` | Overwrite the command's existing files. A parent that gains its first child is still checked for your edits. |
| `--protected` | `false` | Generate the command, then add the rule `generate command protect` adds. `--protected=false` removes that rule first, then generates. |
| `--mcp-enabled` | `false` | Put this command on the MCP tool surface: records `mcp_enabled: true` and adds `setup.IncludeInMCP(cmd)`. Without it the command is off the surface and its `cmd.go` carries no marker. It stays runnable on the CLI either way. |
| `--path, -p` | `.` | Filesystem project root (not a command path). |

A command with `--parent` is registered in the parent's `cmd.go` even when you
have edited that file. The parent's recorded hash moves only when the file
matched it, so the next `regenerate project` still reports an edit. A parent
the manifest records no hash for (after `regenerate manifest`, say) stays
unrecorded, so `regenerate project` treats it as not created by gtb and
handles it as its [conflict rules](regenerate.md#conflicts) say.

All `generate` subcommands also accept these persistent flags:

| Flag | Default | Description |
|------|---------|-------------|
| `--ai` | `false` | Let this run call a model (spends API credit). Overrides the manifest's `generator.ai` for the run. |
| `--no-ai` | `false` | Call no model in this run, whatever the manifest or config says. Cannot be combined with `--ai`, `--prompt` or `--script`. |
| `--provider` | — | Chat provider to use when the run calls a model: any the `gtb` binary links (`gtb generate --help` lists them; the list is `chat.ProviderModules()`). On its own it asks for nothing, and a warning says so. |
| `--model` | — | Model to use when the run calls a model. |
| `--dry-run` | `false` | Preview changes without writing files. |

A model is called when the run passes `--ai`, `--prompt` or `--script`, otherwise when the manifest sets `generator.ai`, otherwise when your config sets `generator.ai` (not read under `--ci`). `ai.provider` never asks. See [when gtb calls a model](../../explanation/components/cli/generator.md#when-gtb-calls-a-model).

`--agentless` was removed in the same change. A script that passed it to keep a run off the model should pass `--no-ai` instead.

### `generate add-flag`

Add a new flag to an existing command (see [Add Flags](../../how-to/framework-cli/add-flags.md)).

| Flag | Default | Description |
|------|---------|-------------|
| `-c, --command` | — | Command to add the flag to. Use a slash path (`parent/child`) for a nested one. |
| `-n, --name` | — | Flag name. |
| `-t, --type` | `string` | `string`, `bool`, `int`, `float64`, `stringSlice` or `intSlice`. |
| `-d, --description` | — | Flag description. |
| `-s, --shorthand` | — | Single-letter shorthand, such as `v` for `-v`. |
| `--persistent` | `false` | Make the flag available to subcommands too. |
| `--overwrite` | `ask` | What to do with a `cmd.go` that was edited by hand: `allow`, `deny` or `ask`. |
| `-p, --path` | `.` | Project root. |

When an edited `cmd.go` is kept, the flag is recorded in the manifest but not added to the file, and the run fails. A command whose `cmd.go` a `.gtb/ignore` rule covers is refused, and nothing changes.
With `--dry-run` a kept `cmd.go` fails the preview too.

The preview lists every file the run would create, change or delete, with the
parent's `cmd.go`, the manifest and the docs pages among them. It calls no model,
so a command written from `--prompt` or `--script` shows its plain stub, and a
page a model would rewrite is left out. With `--update-docs` and no model set up,
the run writes a plain page, and the preview lists it.

### `generate docs`

Generate Markdown docs for a command or package.

| Flag | Default | Description |
|------|---------|-------------|
| `--command` | — | Name/path of the command to document. |
| `--package` | — | Package to document (relative to project root). |
| `--parent` | — | Parent command name (if not in the manifest). |
| `--public-api` | `false` | Module is publicly published: defer package API reference to pkg.go.dev (otherwise a local `go doc` hint). Equivalent to `module_published: true` in the manifest. |
| `--no-ai-attribution` | `false` | Keep AI/model attribution out of the generated frontmatter `authors:`: human author(s) only. Default: the AI model is appended as an additive co-author. |
| `--path` | `.` | Project root. |

One of `--command`/`--package`/`--source` is required. (`--source` is deprecated; use `--command`.)

With `--dry-run`, it lists the files it would change and writes nothing. It calls no
model, so a page a model would write is left out.

Docs are emitted in the project's layout (`docs_layout` in `.gtb/manifest.yaml`): the Diátaxis quadrant tree (`docs/reference/cli/`, `docs/explanation/components/`) for new projects, or the legacy flat tree (`docs/commands/`, `docs/packages/`). See [Generating Documentation](../../how-to/framework-cli/generate-docs.md) → "Documentation layout".

### `generate man`

Generate roff man pages for the command tree.

| Flag | Default | Description |
|------|---------|-------------|
| `--dir` | `./man` | Output directory (pages under `<dir>/man<section>`). |
| `--section` | `1` | Man section number. |
| `--source` | *(`<tool> <version>`)* | `TH` source footer. |
| `--manual` | *(`<Tool> Manual`)* | `TH` manual title. |
| `--date` | *(none, reproducible)* | Stamp this date (`YYYY-MM-DD` or RFC3339) into the `.TH` header. Omit for reproducible output with no date trailer. |

### `generate command protect` / `generate command unprotect`

`gtb generate command protect <command-path>` adds the rule
`pkg/cmd/<command-path>/*` to `.gtb/ignore`. gtb then never rewrites the files in
that folder. New subcommands are still wired into its `cmd.go`, and the
subcommands' own folders aren't covered. To stop the wiring too, use
[`gtb ignore seal`](../../how-to/configure-generator-ignore.md#when-you-really-do-mean-never-touch-this).
Where a sealed rule already covers the folder, nothing is added.

`unprotect` removes that one line and no other rule. If another rule still covers
the command, the run names it.

With `--dry-run` either prints what would change and writes nothing.

While any rule covers a command's `cmd.go`, `generate command` over it,
`generate add-flag`, `annotate`, `enable mcp` and `disable mcp` are refused before
they change anything.

> Run any subcommand with `--help` for the complete, authoritative flag set.
