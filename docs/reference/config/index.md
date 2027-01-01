---
title: Configuration Keys
description: Reference for the configuration keys the GTB framework reads, with types, defaults, env-var mapping, and what happens when a value is wrong.
date: 2026-08-02
tags: [reference, config, configuration, keys, environment, precedence]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Configuration Keys

This page lists the configuration keys the **framework itself** reads, what each
one defaults to, and what happens when it is set to something the framework
cannot use. Tools built on GTB add their own keys on top.

For the internals of the store behind all of this (snapshots, transactional
writes, typed sections) see
[config.go.phpboyscout.uk](https://config.go.phpboyscout.uk).

## Which layer wins: the precedence order

GTB declares six layers, highest precedence first. Each one overrides
everything below it:

| | Layer | Notes |
|---|---|---|
| 1 | **Changed CLI flags** | Only flags the user actually typed. A flag sitting at its default contributes nothing. |
| 2 | **Environment variables** under the tool's `EnvPrefix` | Unprefixed variables cannot reach configuration at all. |
| 3 | **Project-local `.<tool>.yaml`** | Found in the working directory or above it, up to the git repository's root; outside a repository, only in the working directory. Ignored in a temporary directory, and when another user owns it until it is trusted. `.<tool>` in any linked format counts too, and two in one directory are refused. Security-sensitive keys are ignored until the file is trusted. |
| 4 | **Config files** | `--config` paths if given, otherwise `/etc/<tool>/config.yaml` then `~/.<tool>/config.yaml`. |
| 5 | **The tool's `ConfigPaths` embedded assets** | Optional extra embedded documents a tool author registers. |
| 6 | **Embedded defaults**: `assets/config.yaml`, merged across every registered bundle | Always applies, so a key omitted everywhere else still resolves. |

Within the file layer, later files override earlier ones. The default order puts
the system-wide `/etc` file **below** the per-user file, so a user's own config
beats the machine's, which is the Unix convention. It also makes the per-user file the
highest-precedence writable layer, which is why `config set`, `config unset` and
`config edit` land there rather than in a root-owned `/etc` path.

The declaration order lives in `buildConfigStore` in
[`pkg/cmd/root/root.go`](https://gitlab.com/phpboyscout/go-tool-base/-/blob/main/pkg/cmd/root/root.go).

### Where the default config files live

`~/.<tool>/config.yaml` and `/etc/<tool>/config.yaml`. Note the leading dot on
the per-user directory. It is `~/.config/<tool>/` only for a tool that declares
`props.ConfigDirXDG` ([config directory](../../how-to/configure-the-config-stack.md#put-the-tools-directory-under-xdg_config_home)),
where `$XDG_CONFIG_HOME` is honoured too. This page writes `~/.<tool>` for both, and so do the other pages of this site.
The per-user directory is derived from the tool's name (`props.Tool.Name`,
lower-cased) and is created with owner-only permissions because it routinely
holds credentials.

Confirm it for any given tool by running `<tool> --help` and reading the
`--config` default, or `<tool> config path`.

### Only files that exist become layers

A config file that is not on disk contributes nothing and is not declared. That
matters because a declared layer is a candidate write target, and a missing
`/etc` path capturing a write is how a `config set` ends up failing with a
permissions error.

The one exception is the write target itself (the highest-precedence declared
path), which is always available so a first write has somewhere to land and can
create the file.

If **no** config file exists at all, most commands stop with `no config file
found` and the hint `Run '<tool> init' to create a configuration.` A tool author
can relax that per-command (`setup.SkipConfigCheck`) or heal it automatically
(`Tool.Bootstrap.AutoInitialise`).

### What `--config` does to the other layers

`--config` **replaces** the default file list rather than adding to it. Naming a
file means "use this one":

```bash
mytool run                                           # /etc/… then ~/.mytool/config.yaml
mytool run --config ./ci.yaml                        # only ci.yaml
mytool run --config ./base.yaml --config ./ci.yaml   # both, ci.yaml wins
```

Repeating the flag builds an ordered list in which the last occurrence wins.

`--config` **also suppresses the project-local layer entirely**. A `.<tool>.yaml`
in the working directory is a convention like `.editorconfig` and applies
whenever the tool runs without an explicit config; once you name a file, nothing
you did not name should override it. So in a repository containing
`.mytool.yaml`, `mytool run --config ./ci.yaml` takes both layers from `ci.yaml`
alone.

## How a config key maps to an environment variable

Every key maps to `<PREFIX>_<KEY>`, upper-cased with `.` replaced by `_`. With
prefix `MYTOOL`, `log.level` reads `MYTOOL_LOG_LEVEL`.

The prefix is set by the tool author (`props.Tool.EnvPrefix`) and is a security
control, not tidiness: without it, an unrelated process on a shared runner
setting `LOG_LEVEL` would reconfigure every tool on the box. **A tool with no
`EnvPrefix` has no environment layer at all**. The whole layer is empty rather
than swallowing the entire environment.

### Why `MYTOOL_CACHE_DIR` may do nothing

The mapping back from an environment variable to a dotted key is genuinely
ambiguous: `MYTOOL_CACHE_DIR` could mean `cache_dir` or `cache.dir`, and the
variable name does not say which. The store resolves it against the keys the
**lower layers already define**. A key defined nowhere else falls back to
treating every underscore as a separator.

So a key whose name contains an underscore is only reachable from the
environment once something below has defined it:

```bash
# ~/.mytool/config.yaml contains only  log.level
MYTOOL_CACHE_DIR=/tmp/c mytool config list
# KEY         VALUE
# cache.dir   /tmp/c    <- not cache_dir; ignored
# log.level   info

# assets/config.yaml declares  cache_dir: ""
MYTOOL_CACHE_DIR=/tmp/c mytool config get cache_dir
# /tmp/c
```

The fix is to declare the key, with an empty or default value, in the tool's
embedded `assets/config.yaml`. The framework does this for its own `update.*`
keys, where an empty value means unset, so `MYTOOL_UPDATE_REQUIRE_SIGNATURE`
and its siblings reach their keys whatever the config file holds.

### A variable you did not mean as configuration

Every `<PREFIX>_*` variable becomes a key, whether or not the tool reads it. A CI
job that keeps its own state in `MYTOOL_FLAGS` or `MYTOOL_VERSION` has, as far as
the store is concerned, set `flags` and `version`. That is harmless until
something reads or validates the key, and then the refusal looks like a problem
with the config file.

`config validate` names the variable behind any key the environment supplied:

```text
error:   log.level: value "verbose" is not allowed (hint: allowed values: debug, info, warn, error) (from environment variable MYTOOL_LOG_LEVEL)
```

The fix in that case is renaming or unsetting the variable, not editing the file.
`config validate` does not warn about a key only the environment defines,
because an unrelated variable must not be able to fail validation. `doctor`'s
**Environment variables** check lists those instead, without failing anything.

If two keys a tool defines would both spell the same variable name, the store
refuses to guess: config loading fails with `environment variable is ambiguous:
it could mean <a> or <b>`. Rename one of the keys.

### Keys ending in `.env` hold a variable *name*, not a value

`github.auth.env: GITHUB_TOKEN` means "read the token from `$GITHUB_TOKEN`". It
does not set the token. See [Credentials](#credentials).

## Why security keys from a project `.<tool>.yaml` are ignored

The project-local layer is convenient, but the file arrives with a repository you
may not have written, because `git clone` can ship one. So its **security-sensitive keys
are stripped** unless you explicitly trust the file, while ordinary workflow keys
(logging, output, feature toggles) always apply. Without this, cloning a
repository would be enough to turn off signature verification on your
self-updates or flip your telemetry consent.

The protected set is the exact list in
[`pkg/cmd/root/project_trust.go`](https://gitlab.com/phpboyscout/go-tool-base/-/blob/main/pkg/cmd/root/project_trust.go):

- `update.require_signature`, `update.require_checksum`,
  `update.require_external_crosscheck`, `update.policy`, `update.check_interval`,
  `update.key_source`, `update.external_key_email`, `update.rotation.enabled`,
  `update.checksum_asset_name`, `update.signature_asset_name`
- `ci`, which would turn the update check off
- `telemetry.enabled`, `telemetry.consent`, `telemetry.local_only`, and the
  `endpoint`, `headers` and `insecure` keys under `telemetry`,
  `telemetry.tracing`, `telemetry.metrics` and `telemetry.logs`
- where a forge is: `vcs.provider`, every `url` key in a forge's section
  (`gitlab.url.api`, `github.url.upload`, `gitea.<source>.url.api`, …) and the
  whole `direct` section
- where prompts go: `ai.provider`, `ai.base_url`, `ai.project`, `ai.location`,
  `ai.fallback` and `ai.claude.local`. `ai.model` and `ai.request_timeout` stay
  ordinary workflow keys.
- every credential subtree: any path with an `auth` segment (`github.auth.env`,
  `gitlab.auth.value`, …), plus `anthropic.api`, `openai.api`, `gemini.api`,
  `azure.api`, `bitbucket.username`, `bitbucket.app_password` and
  `bitbucket.keychain`
- the plugin host: every key under `plugin_host` and `plugins`

A section holding any of these must be a map. A bare value there (`update:` with
nothing under it, or `gitlab: off`) would replace your own settings for the whole
section, so it is ignored too.

A repository whose project file names a self-hosted forge or an AI provider needs
`<tool> config trust` once per person, and again when the file changes. Without
it, set those keys in your own config, the environment or flags.

`config trust` is part of the `config` command, which is off unless the tool's
author [enables it](../cli/config.md#feature-flag). In a tool without it, no
project file can be trusted, and the warnings below say to use your own config, the
environment or a flag instead.

Stripping is never silent. Each decode logs one WARN naming the file and the keys:

```
WARN ignoring security-sensitive keys from an untrusted project-local config file
  file=/repo/.mytool.yaml keys="telemetry.enabled, update.policy"
  hint="run 'mytool config trust' to trust this file if you authored it"
```

Trust is direnv-style. `<tool> config trust` records the file's absolute path and
the SHA-256 of its exact content in `~/.<tool>/trusted-projects.yaml` (owner-only,
and ignored when it is inside a git checkout). Editing a trusted file, or a fresh clone swapping it
out, changes the hash and revokes trust until you run the command again.

An untrusted project file is also **read-only**: `config set` in an untrusted
repository routes the write to your own config rather than the repository file.

When the tool's config directory is inside a git checkout, which happens when the
home directory is a CI job's working tree, the user file there is filtered in the
same way and logs:

```text
WARN ignoring security-sensitive keys from a user config file inside a git checkout
  hint="the file may have come from the repository; set these keys through environment variables or flags"
```

The file stays writable. The trust store in that directory is ignored, and
`config trust` refuses to write it.

CI runs untrusted by default, which is the safe direction. A pipeline that
legitimately depends on project-local security keys should supply those values
through the environment or flags. A provisioning step that runs `config trust`
works only where the tool's config directory is outside the checkout.

See [`config trust`](../cli/config.md#config-trust) and the
[Configuration component](../../explanation/components/config/index.md#project-local-trust-security-keys-are-ignored-until-you-trust-the-file).

## Core keys

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `log.level` | string | `info` | Log verbosity. |
| `log.format` | string | `text` | Log rendering. |
| `ci` | bool | `false` | Treat the invocation as a CI run. Also settable with `--ci`. |

### `output` and `debug` are flags, not usable config keys

`--output` and `--debug` are bound into the store like every other flag, so they
appear in `config list` when you pass them, but nothing reads them back out of
configuration. Commands read `--output` from the flag set directly, and the log
level is applied from `flags.Debug`.

So `output: json` in a config file, or `MYTOOL_OUTPUT=json` in the environment,
has **no effect**; only `--output json` on the command line does. The same is
true of `debug`. Use `log.level: debug` to raise the log level from
configuration.

**`log.level`** accepts `debug`, `info`, `warn`, `error` and `fatal` at runtime
(`logger.ParseLevel`). An unrecognised value is **silently ignored**: the logger
keeps the level it already had, so a typo produces no warning and no visible
change. Run `<tool> config validate` to catch it.

Note the mismatch: `config validate`'s base schema allows only `debug`, `info`,
`warn`, `error`, so a working `log.level: fatal` is reported as invalid.

**`log.format`** is applied by the root pre-run, which honours `json` and
`logfmt`. Any other value (including the literal `text`) leaves the formatter
alone, which produces text output because that is the constructed default.

**`--debug` outranks `log.level`.** It is applied first and a config hot-reload
cannot downgrade it.

## Self-update keys

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `update.policy` | string | *(tool baseline, then `disabled`)* | `disabled` (log only), `prompt` (ask; declining continues), `enabled` (block until updated). |
| `update.check_interval` | duration | *(tool baseline, then `24h`)* | How often to check. `0` or `0s` checks every run. |
| `update.require_checksum` | bool | `false` | Require a verified checksum before applying an update. |
| `update.require_signature` | bool | `false` | Require a valid release signature. Unset, the tool's `props.Tool.Signing.RequireSignature` applies. |
| `update.require_external_crosscheck` | bool | `false` | Abort if the external (WKD) key resolver cannot be reached. Unset, the tool's `props.Tool.Signing.RequireExternalCrosscheck` applies. |
| `update.key_source` | string | `both` | Where the release public key comes from: `embedded`, `external`, or `both`. Unset or blank, the tool's `props.Tool.Signing.KeySource` applies. |
| `update.external_key_email` | string | `""` | Email used to derive the WKD URL for the release key. Unset or blank, the tool's `props.Tool.Signing.ExternalKeyEmail` applies. |
| `update.checksum_asset_name` | string | `""` | Override the checksum asset filename in the release. |
| `update.signature_asset_name` | string | `""` | Override the detached-signature asset filename. |
| `update.rotation.enabled` | bool | `true` | Apply the signed key-rotation manifest a release carries, so a revoked release key stops being trusted. Only matters to a tool with rotation authority keys. Set `false` to pin the trust set to the compiled-in keys; the updater and `doctor` then warn, because a key the maintainers revoke stays trusted. |

`update.policy` resolution is case-insensitive and forgiving: an empty **or
unrecognised** value falls back to the tool author's baseline
(`props.Tool.UpdatePolicy`), and an empty or unrecognised baseline falls back to
`disabled`. Nothing errors, so `update.policy: enbaled` silently means `disabled`.

`update.check_interval` takes any Go duration. An unparseable value, or a negative
one, falls back to the tool baseline and then to `24h`. A tool baseline of zero
means "use the framework default", **not** "check every run"; only the config key
set to `0` means every run.

`update.key_source` is the one update key that fails loudly, because a
misconfigured trust anchor must not silently downgrade to no verification:

- `embedded` with no embedded keys → `key_source=embedded requires embedded keys`
- `external` with no `update.external_key_email` → `key_source=external requires update.external_key_email`
- `both` with neither → `key_source=both requires embedded keys, an external key email, or both`
- anything else → `unknown key_source "x" (want embedded, external, or both)`

Update checks are skipped entirely when the update feature is disabled, on a
development build, in CI (`--ci`, the `ci` key, or `CI=true`), or when stdin is
not a terminal. With `init` enabled, a config file is required only for a run at
a terminal; an unattended run starts on the defaults, the environment and the
flags.

See [Configure self-updating](../../how-to/configure-self-updating.md) and
[Secure releases](../../how-to/secure-releases.md).

## AI and chat keys

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `ai.provider` | string | *(none; the tool's author sets one)* | Active provider. |
| `ai.model` | string | *(the provider module's default)* | Model for `ai.provider`. Blank means the module's choice, which favours capability over cost. |
| `ai.base_url` | string | *(none)* | API endpoint. Required by `openai-compatible` and `azure-openai`; must be HTTPS with no userinfo (see `chat.ValidateBaseURL`). Use the final address: a redirect to another scheme, host or port is refused. |
| `ai.api_version` | string | *(none)* | Dated API version. Required by `azure-openai`, which has no default. Quote it (`"2024-10-21"`): unquoted, YAML reads a date as a timestamp, which the framework tolerates but other tools may not. |
| `ai.project` | string | *(none)* | Cloud project, for `gemini-vertex` (falls back to `GOOGLE_CLOUD_PROJECT`). |
| `ai.location` | string | *(none)* | Region, for `gemini-vertex` (falls back to `GOOGLE_CLOUD_LOCATION`) and `bedrock` (falls back to the AWS chain). |
| `ai.request_timeout` | duration | `5m` | Bound on a single AI request. Deliberately generous (a large single-shot generation runs well past the shared 30s HTTP default) but bounded, so a model stuck in a loop fails rather than hanging. |
| `ai.fallback.enabled` | bool | `false` | Try other providers when the primary fails. |
| `ai.fallback.providers` | list of string | `[]` | Ordered provider list for failover. |

`ai.provider` accepts any provider the binary links (the ten in
`chat.ProviderModules()`: `claude`, `claude-local`, `openai`,
`openai-compatible`, `codex-local`, `gemini`, `gemini-vertex`, `agy-local`,
`bedrock`, `azure-openai`). `anthropic` is *not* one of them. That is the name
of the *credential section* (`anthropic.api.*`), not the provider identifier.
Setting `ai.provider: anthropic` fails at client construction with an
unregistered-provider error.

`ai.model`, `ai.base_url`, `ai.api_version`, `ai.project` and `ai.location`
apply to `ai.provider` only. A fallback member resolves its own model and
endpoint; a model name is provider-specific and an endpoint doubly so.

When `ai.provider` is unset in every config layer, the framework reads the
`AI_PROVIDER` environment variable (directly, without the tool's config
prefix). When that is unset too and the binary links exactly one provider,
that provider is used. Otherwise constructing a chat client fails with
`no AI provider is configured` and a hint naming `ai.provider`, `init ai`
and the providers the binary links.
The framework names no vendor as a default: a generated tool ships its
author's default as its lowest config layer (see the
[generate reference](../cli/generate.md#chat-defaults)), and an end user
overrides it in their own file.

When `ai.fallback.enabled` is true and `ai.fallback.providers` is non-empty, the
first entry becomes the primary. If that disagrees with an explicitly configured
`ai.provider`, the framework logs `ai.fallback.providers[0] overrides
ai.provider` and the fallback list wins.

Provider credentials use the `<provider>.api.*` blocks below: `anthropic` for
`claude`, `openai` for `openai` and `openai-compatible`, `gemini` for `gemini`, `azure`
for `azure-openai`. The local CLIs, `bedrock` and `gemini-vertex` (which uses
Google application default credentials) carry no GTB credential.

### Keys the framework does not read

`ai.claude.local` is read by the **`gtb` generator only**, when choosing a model
for AI-assisted code and doc generation. It is not part of the runtime chat
client, so setting it in a tool built on GTB has no effect on that tool's own
AI calls. (`ai.model` used to be in this list; it is a runtime key now.)

There is no `ai.max_tokens` key. Token limits are a per-call option in Go.

## Version-control and forge keys

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `vcs.provider` | string | *(the tool's release-source type)* | Overrides which forge's credential subtree and git conventions apply. |
| `github.url.api` | string | `https://api.github.com` | GitHub API base URL. Set for GitHub Enterprise. |
| `github.url.upload` | string | `https://uploads.github.com` | GitHub upload URL. |
| `github.auth.env` | string | `GITHUB_TOKEN` | Name of the env var holding the token. |
| `github.auth.keychain` | string | — | `<service>/<account>` keychain reference. |
| `github.auth.value` | string | — | Literal token (legacy). |
| `github.ssh.key.env` | string | `GITHUB_KEY` | Name of the env var holding the SSH key. |
| `github.ssh.key.path` | string | — | Path to the SSH private key. |
| `github.ssh.key.type` | string | — | SSH key type recorded by the `init github` wizard. |

`gitlab`, `gitea`, `codeberg` and `bitbucket` expose the analogous
`<provider>.url.*` and `<provider>.auth.*` keys. Bitbucket is the exception: it
uses a username/app-password pair rather than a single token, so its keys are
`bitbucket.username`, `bitbucket.username.env`, `bitbucket.app_password`,
`bitbucket.app_password.env` and `bitbucket.keychain`.

Only the values the framework's own defaults ship are guaranteed present; the
rest appear once the matching `init <provider>` wizard has run. `vcs.provider` is
only consulted when it is explicitly set. A value of `direct` (a plain download
source with no git remote) resolves to GitHub's conventions.

See the [VCS component](../../explanation/components/vcs/index.md).

## Telemetry keys

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `telemetry.enabled` | bool | `false` | Master opt-in. |
| `telemetry.local_only` | bool | `false` | Collect locally but never transmit. |

Telemetry is off until `telemetry.enabled` is explicitly set. Whether the key is
*set at all* is what the consent prompt keys off, so `telemetry.enabled: false`
and an absent key behave the same at runtime but differ in whether you are asked.
Both keys are stripped from an untrusted project-local file.

Remember the underscore rule above: `MYTOOL_TELEMETRY_LOCAL_ONLY` maps to
`telemetry.local.only` and is ignored unless `telemetry.local_only` is already
declared in a lower layer.

See the [Telemetry reference](../cli/telemetry.md) and the
[component docs](../../explanation/components/telemetry/index.md).

## Plugin host keys

Read by a tool that hosts plugins. A project-local file can set none of them.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `plugin_host.grace_period` | duration | `10s` | How long a cancelled plugin has to stop before it is killed. |
| `plugin_host.describe_timeout` | duration | `10s` | How long a plugin has to describe its commands before the run fails. |
| `plugin_host.proxy` | string | unset | The proxy given to every plugin, in place of the host's `HTTPS_PROXY` and `HTTP_PROXY`. |
| `plugin_host.ca_file` | string | unset | The CA bundle given to every plugin, in place of the host's `SSL_CERT_FILE`. |
| `plugins.<name>.<secret>.env` | string | unset | The name of the variable holding a secret the plugin asks for. |
| `plugins.<name>.<secret>.keychain` | string | unset | The `service/account` keychain entry holding it. |
| `plugins.<name>.<secret>.value` | string | unset | The secret itself, in plaintext. |

No default declares these keys, so by the underscore rule above
`MYTOOL_PLUGIN_HOST_GRACE_PERIOD` maps to `plugin.host.grace.period` and does
nothing. Set them in a config file. See the
[plugins component docs](../../explanation/components/plugins.md#running-a-plugin).

## Server keys

Read by tools that use `pkg/http`, `pkg/grpc` or `go/controls`. A plain CLI has
none of them.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `server.port` | int | — | Shared port fallback, used when the transport's own `port` is unset. |
| `server.http.host` | string | `""` (all interfaces) | Bind address for the HTTP listener. |
| `server.http.port` | int | — | HTTP listener port. |
| `server.http.max_header_bytes` | int | — | Max request-header size; `0` uses the Go default. |
| `server.grpc.host` | string | `""` (all interfaces) | Bind address for the gRPC listener. |
| `server.grpc.port` | int | — | gRPC listener port. |
| `server.grpc.reflection` | bool | `false` | Enable gRPC server reflection. |
| `server.admin.port` | int | — | Admin/management listener port. |
| `server.admin.reflection` | bool | `false` | Enable reflection on the admin listener. |
| `server.tls.enabled` | bool | `false` | Shared TLS default for every transport. |
| `server.tls.cert` / `server.tls.key` | string | — | Shared certificate and key paths. |
| `server.tls.client_cas` | list of string | `[]` | PEM CA files client certificates must chain to (mTLS). |
| `server.tls.client_auth` | string | `""` | Client-certificate mode: `request`, `verify-if-given`, `require-verify`. |
| `server.<transport>.tls.enabled` | bool | *(inherits `server.tls.enabled`)* | Per-transport override. |
| `server.<transport>.tls.cert` / `.key` | string | *(inherits the shared pair)* | Per-transport override. |

TLS resolves from `server.tls.*` and is then overridden field by field from the
transport's own block (`server.http.tls`, `server.grpc.tls`,
`server.gateway.tls`), but only for keys that block actually sets, so enabling
TLS globally and overriding just the certificate for one transport works.

**The mTLS keys are shared-only.** `server.tls.client_cas` and
`server.tls.client_auth` apply to every transport; a `client_cas` or
`client_auth` under a transport block (`server.http.tls.client_cas`) is not
carried through and has no effect. An unrecognised `client_auth` value is a hard
error. That one fails closed rather than falling back.

A malformed section (a non-numeric `port`, say) does not fail the load. The
typed decode fails and the adapter falls back to per-key reads, which yield zero
values for the bad keys. A port of `0` means "let the OS choose", so a typo can
produce a server listening on a random port rather than an error.

!!! warning "Bind address defaults to all interfaces"
    `server.http.host` and `server.grpc.host` default to `""`, which binds **all
    interfaces** (`0.0.0.0` / `[::]`). Set them to `127.0.0.1` for any listener
    that should not be reachable off-host (management, metrics or pprof)
    endpoints in particular. The standalone metrics/pprof server shipped by
    `go/transport-metrics` defaults to loopback; see the
    [bind-address migration note](../migration/v0.x-server-bind-address.md).

## Credentials

Secrets, meaning AI API keys and forge tokens, resolve through a fixed chain so the
literal value need never be written to disk. For a provider section, GTB checks
in order:

1. `<section>.api.env` (or `<section>.auth.env`) → read the **named** environment variable
2. `<section>.api.keychain` (or `<section>.auth.keychain`) → read the OS keychain via a `<service>/<account>` reference
3. `<section>.api.key` (or `<section>.auth.value`) → the literal value in config (legacy)
4. a well-known unprefixed fallback env var: `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, `AZURE_OPENAI_API_KEY`, `<FORGE>_TOKEN`

Every step trims whitespace and an empty result falls through, so a
half-configured entry cannot mask a fully-configured one lower down.

A keychain reference that does not parse, or a keychain that is unavailable,
returns nothing and falls through to the next step. It is not an error, and that is
deliberate (a laptop without a keyring should still work from an env var) but it
does mean a mistyped keychain reference degrades quietly.

**Literal storage and CI.** The `init` wizards do not *offer* literal storage
when `CI=true`; they offer env-var and, where a keychain is usable, keychain
mode. A literal already written to a config file still resolves under CI, because the
restriction is on what the wizard will write, not on what the resolver will read.
`doctor` warns about every literal it finds, and the root pre-run warns
separately when one of these keys is set but empty:

`anthropic.api.key`, `openai.api.key`, `gemini.api.key`, `github.auth.value`,
`gitlab.auth.value`, `gitea.auth.value`, `bitbucket.app_password`.

See the [Credentials component](../../explanation/components/credentials.md) and
[Configure credentials](../../how-to/configure-credentials.md).

## Environment variables read directly

These are read with a bare lookup, independent of the tool's config prefix, so
they apply to every GTB tool on the machine.

| Variable | Effect |
|----------|--------|
| `CI` | When exactly `true`, treats the run as CI: skips update checks, suppresses the telemetry consent prompt, and removes literal storage from the credential wizards. |
| `AI_PROVIDER` | Provider used when `ai.provider` is unset. |
| `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` / `GEMINI_API_KEY` | Last-resort AI credential fallback. |
| `<FORGE>_TOKEN` (e.g. `GITHUB_TOKEN`) | Last-resort forge credential fallback. |
| `EDITOR` / `VISUAL` | Editor launched by `config edit`. |

`CI` is compared against the literal string `true`. `CI=1`, which some runners
set, does **not** trigger CI behaviour. Pass `--ci` instead.

## What configuration does not do

- **There is no per-command configuration namespace.** Keys are global to the
  tool. Two commands wanting different values for the same key need two keys.
- **A wrong value rarely stops the tool.** Almost every resolver falls back to a
  default rather than erroring, so a typo usually presents as "the setting had no
  effect". `config validate` is the way to find them, and it only checks
  `log.level` plus the keys a tool declares.
- **`config validate` cannot detect a typo'd key in a framework section.** An
  unknown key under `log`, `update`, `server`, `telemetry`, `ai`, a provider
  section, or any section the tool declares in its own embedded assets is
  accepted without a warning, because the base schema cannot enumerate every
  valid key.
- **Snake-case keys are unreachable from the environment** unless a lower layer
  already defines them. See [the mapping rule above](#why-mytool_cache_dir-may-do-nothing).
- **`--config` is not additive.** It replaces the default file list *and*
  suppresses the project-local layer.
- **Defaults belong in `assets/config.yaml` only.** `default:` struct tags are
  treated as hint text and never applied.
- **The environment layer is never writable.** `config set` will not persist to
  it, and a value supplied by an env var will appear in `config list` but cannot
  be unset from the CLI.

## Related

- [Root command reference](../cli/root.md#global-flags): the persistent flags every GTB tool carries
- [`config` command reference](../cli/config.md)
- [Configuration component](../../explanation/components/config/index.md): what GTB layers on the standalone store
- [Bind flags to config](../../how-to/bind-flags-to-config.md)
- [React to config changes](../../how-to/config-hot-reload.md)
