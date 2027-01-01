---
title: Doctor Command
description: Diagnostic command that validates configuration, checks environment health, and reports runtime details.
date: 2026-03-26
tags: [components, commands, doctor, diagnostics]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Doctor Command

The `doctor` command runs diagnostic checks to validate configuration, connectivity, and the runtime environment. It is enabled by default via the `DoctorCmd` feature flag.

`doctor` is the *health verdict* (pass/warn/fail/skip). Its [`report` subcommand](#doctor-report-support-bundle) adds the *state dump* (resolved config (redacted), paths, versions, and feature flags) around that verdict.

## Usage

```bash
mytool doctor
mytool doctor --output json
mytool doctor --fail-on warn
```

| Flag | Default | Description |
|------|---------|-------------|
| `--fail-on` | `warn` in CI, `fail` otherwise | The result that makes `doctor` exit non-zero: `none`, `fail` or `warn`. `warn` also covers `fail`, and leaves out checks that are [only advice](../../how-to/add-doctor-check.md). The report prints in full either way. |

## Description

Runs a series of built-in and feature-registered health checks, then reports the results. Each check returns one of four statuses:

| Status | Meaning |
|--------|---------|
| `pass` | Check passed successfully |
| `warn` | Non-critical issue detected |
| `fail` | Critical issue that needs attention |
| `skip` | Check could not run (e.g., missing config) |

## Built-in Checks

| Check | What it validates |
|-------|-------------------|
| **Go version** | Runtime Go version is 1.22+ |
| **Configuration** | A config file was found and loaded, naming which. Before `init` has written one the tool runs on its embedded defaults and the check reports `skip` rather than refusing to run, because a missing file is one of the things `doctor` is for. A config file left in the tool's previous format, with none in its current one, is a `fail` naming both files and the `config convert` that fixes it |
| **Environment variables** | Every `<PREFIX>_*` variable becomes a config key, so this lists the ones that set a key the tool does not declare, as `VARIABLE sets key`: a CI job's own `MYTOOL_VERSION` or `MYTOOL_FLAGS`, which is configuration as far as the store is concerned. Advisory, never gating, so a run under `CI=true`, where a warning fails `doctor`, still exits zero. Names variables and keys, never values. Recognition is at section grain, the same rule `config validate` uses: a key under a framework section such as `log` is not reported. A variable the tool reads by name rather than through the config store is not reported either once declared with `setup.DeclareEnvVariable`; `GTB_ACCESSIBLE` and the install-manager pair (`<PREFIX>_INSTALL_MANAGER`, `<PREFIX>_INSTALL_UPGRADE`) never are. Skipped when the tool has no env prefix ([spec 0205](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0205-environment-variables-a-tool-did-not-ask-for)) |
| **File-only config keys** | The keys the tool declares that no `<PREFIX>_*` environment variable may set (`ConfigSpec.FileOnly`, `properties.config.file_only`), and any `<PREFIX>_*` variable the root ignored on this run because it aimed at one. A `warn` names each ignored variable, never its value. Advisory, so it never fails a run. A variable the framework reads by name (`TELEMETRY_ENABLED`, `TELEMETRY_LOCAL`, `AI_PROVIDER`) is ignored and reported the same way when the key it stands for is file-only. Skipped when the tool declares none ([spec 0214](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0214-a-tool-can-keep-config-keys-out-of-the-environment)) |
| **Project-denied config keys** | The keys the tool declares that no project-local config file may set, trusted or not (`ConfigSpec.NotFromProject`, `properties.config.not_from_project`), and any key the project file set that was ignored on this run. A `warn` names each ignored key, never its value. Advisory, so it never fails a run. Skipped when the tool declares none ([spec 0231](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0231-a-tool-can-keep-keys-out-of-project-files)) |
| **Config stack** | The configuration stack in the order it resolves, lowest first: each built-in layer and where it comes from, and for each declared config source whether it was built, whether it is required and writable, whether it holds secrets, and which link of its credential chain answered. An optional source left out, unconfigured or unreachable, is a `warn` naming `<tool> init config <name>` (or, without the Initialization feature, the defaults file). A required source that fails stops the tool before `doctor` runs. See [Configure a tool's config stack](../../how-to/configure-the-config-stack.md) |
| **Config URLs** | Every config value that is a URL, with the layer that set it, as `key is scheme://host from layer`: a config file by its path, an environment variable as `env:NAME`, a flag as `flag:--name`. Only the scheme and host are shown, never userinfo, a path, a query or a fragment. A value with an `@` after its host shows `(host withheld)` in the host's place: a credential holding an unescaped `/`, `?` or `#` parses as the host, and the check cannot tell the two apart. A host character outside printable ASCII, and an unprintable character in a key or a file path, is shown as `\uXXXX` (`\UXXXXXXXX` for a character beyond four hex digits), and a backslash is doubled, so a line cannot be forged, a host cannot pass for another, and text that reads as an escape is not one. A Windows config path therefore prints here with its backslashes doubled (`C:\\Users\\me\\.mytool.yaml`), unlike in the other checks. The check warns only when a listed URL is over `http`: that one is marked `(plaintext)` and counted in the summary, since a credential sent to it can be read in transit. Any other URL is listed and the check passes. A value identical to one the tool ships as its own default for that key is not listed, whichever layer repeats it, so the stock endpoints `init` writes into the config file stay quiet. A URL inside a list is listed under the list's key. Advisory, never gating: a tool or a client library may send a credential to an endpoint it read from config, and this check exists so an endpoint from a file you did not write is seen first. It does not guard the request; that stays with the code that sends it |
| **Git** | `git` binary is available and the current directory is a repository |
| **Chat providers** | With the `ai` feature enabled: `ai.provider` and every `ai.fallback.providers` member is a provider this binary registers. A failure names the module to blank-import, the way Forge adapters does; no `ai.provider` at all warns and lists what the binary links. Each provider's key is then read the way the chat client reads it: a provider with no key, or with a configured key that does not resolve, is named. That fails the check when every provider in use has a problem, and warns when only some do (`ai.provider` included), since the fallback client builds while any member does. `openai-compatible` with no key is noted rather than judged, because it sends requests without one. Without `ai` the linked providers are the tool's own wiring: the check names them and judges nothing (a skip when none is linked). Replaced the old **API keys** count, which the credential resolution check had made redundant |
| **Credential storage** | No secrets (AI keys, VCS tokens, Bitbucket app password) are stored as literal plaintext in config: warns and lists the offending key *names* (never values), pointing to env-var migration |
| **Release source** | The tool can build its updater. On a forge, the release source type has a registered provider (a failure names the module to blank-import). On the static channel ([spec 0203](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0203-the-static-release-channel)) the check reads the pointer at the base URL: a pass names the current tag and how many downloads it lists; nothing published yet is a warning naming the pointer URL; a pointer whose manifest does not resolve fails with both URLs. Skipped when self-update is disabled or no release source is set |
| **Update signatures** | A tool with a release key (an embedded key, or an external key email from `update.external_key_email` or `Signing.ExternalKeyEmail`) requires a signature on every update. A signature that does not verify is refused either way. Passes when `update.require_signature` resolves true, from config or else the tool's `Signing.RequireSignature`. Warns when it is off, since `update` then installs an unsigned release, and names `gtb enable signing --require-signature`. Skipped when the tool has no release key or self-update is disabled |
| **Key rotation** | A tool that names rotation authority keys (`props.Tool.Signing.RotationAuthorityKeys`) follows the signed key-rotation manifest a release carries. Passes while `update.rotation.enabled` is on, the default. Warns when it is `false`, because a release key the maintainers revoke then stays trusted, and when authority keys are set with no release key, since there is then nothing to rotate. A release key is an embedded key or an external key email, from `update.external_key_email` or the tool's `Signing.ExternalKeyEmail`, as `update` resolves it. Warns when the applied rotation record cannot be kept, because the config directory is inside a git checkout or cannot be resolved, so a revoked key is trusted again after the update that revokes it. Fails when an authority key does not parse while rotation is on and a release key is set (otherwise `update` never parses it, and only the warnings above apply), or when the applied rotation record (`rotation.json` in the config directory) cannot be read, holds keys that cannot apply, or applied to the embedded keys would leave none that may sign, because `update` then refuses to run. A tool with no embedded keys has only the read checked, since its keys come over the network. Under `update.key_source: external`, `update` applies the record to the keys it fetches over WKD while doctor stays offline and checks the embedded keys, so a pass, or a failure to apply the record, says which set it checked. Skipped when the tool has no authority keys or self-update is disabled ([spec 0101](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0101-signing-key-rotation)) |
| **Forge adapters** | Every enabled forge feature has its adapter module linked into the binary. Fixed at build time, so a failure names the blank import to add rather than a config key to set. Skipped when no forge feature is enabled |
| **Credential resolution** | Whether each declared credential actually **resolves**, and from which rung: `auth.env`/`api.env`, the keychain, the literal, or the well-known fallback variable. Only credentials of enabled features are reported, and a chat credential only when one of the providers it serves is linked in this binary (a `claude-local`-only tool hears nothing about an Anthropic key). Reports the key name only, never the value |
| **Permissions** | Config directory has correct owner permissions (rwx). A directory that has not been created yet is a `skip`, not a warning |

## Output Example

```
mytool v1.2.3

  [OK] Go version: go1.26.0
  [OK] Configuration: loaded from /home/user/.config/mytool/config.yaml
  [OK] Git: repository accessible
  [OK] Chat providers: claude, claude-local linked
  [OK] Permissions: config dir: /home/user/.config/mytool (drwxr-xr-x)
  [OK] GitHub credential: resolves from auth.env
  [!!] GitLab credential: credential configured but does not resolve
       malformed keychain reference "no-slash-here": want "service/account". …
  [SKIP] Gitea credential: no credential configured
       Run `init gitea` to configure one, or set GITEA_TOKEN.
```

On a fresh install, before `init` has run, the first two checks read:

```
  [SKIP] Configuration: no config file yet
       Running on embedded defaults; `mytool init` creates one.
  [SKIP] Permissions: config directory not created yet: /home/user/.config/mytool
```

JSON output (`--output json`) returns a `DoctorReport` struct with the tool name, version, and an array of check results.

!!! note "Why the fallback rung rarely appears"
    Each forge's embedded config bundle ships `<forge>.auth.env: <FORGE>_TOKEN` as a
    default. Rung 1 therefore already reads the same variable the well-known fallback
    rung would read, so a credential supplied purely as `GITHUB_TOKEN` reports as
    `resolves from auth.env` rather than from the fallback. Same variable, same value,
    same outcome, but worth knowing before reading a report and concluding the
    fallback is broken. To reach the fallback rung, a tool must ship a bundle that
    sets no `auth.env` default.

## Extensibility

Features can register additional checks via the middleware system. When a feature is enabled, its registered check providers are automatically discovered and included in the report:

```go
func init() {
    setup.RegisterChecks(props.MyFeature, func(p *props.Props) []doctor.CheckFunc {
        return []doctor.CheckFunc{myCustomCheck}
    })
}
```

## `doctor report`: support bundle

`doctor report` emits a single, **secret-redacted, paste-ready support bundle** a user can drop straight into a GitLab/GitHub issue. It wraps the health verdict above with a state dump, so a maintainer gets *what version*, *what config*, *what paths*, *what flags*, and *what doctor says* in one block.

```bash
mytool doctor report                       # human-readable
mytool doctor report --output json > bug.json
```

It is available wherever `doctor` is (gated by `DoctorCmd`, default-on). There is no separate feature flag.

### What it collects

| Section | Contents |
|---------|----------|
| **Tool** | Name, summary, version, commit, build date |
| **Runtime** | Go version, host OS string (`pkg/osinfo`), arch |
| **Paths** | Resolved config directory and config file in use: the highest-precedence *loaded* file layer in the store, the same answer Viper's `ConfigFileUsed()` gave (no cache dir, GTB has none) |
| **Features** | Every built-in feature flag, enabled/disabled |
| **Config** | The *effective* merged configuration, **redacted** |
| **Doctor** | The full report above, reused verbatim |

### Safe by default: redaction

The entire bundle passes through [`go/redact`](../../explanation/components/redact.md) before it is written, in **both** text and JSON. There is **no flag to disable redaction**: for a raw value, read the specific config key directly. Two layers protect the config:

1. **Credential-shaped keys are dropped to `<redacted>`** regardless of value: the names `config list` [masks](../../explanation/components/config/index.md#sensitive-value-masking), any key ending in `.auth.value`, and the names of HTTP headers that carry credentials. Even a malformed value cannot leak.
2. **Every other value is scrubbed through `redact.String`** (best-effort): URL userinfo, well-known token prefixes (`sk-`, `ghp_`, `glpat-`, `AKIA…`), and long opaque tokens. A value that still names a secret, such as `Bearer …` or `{token: …}`, is dropped too. Map **keys are preserved** so the structure stays legible.

The process environment is **never** enumerated (high leak surface, low triage value); env-derived values still appear via the resolved config snapshot (`Snapshot().Values()`) under the store's precedence. See [`go/redact`](../../explanation/components/redact.md) for the full pattern set.

## Implementation

The doctor command is implemented in `pkg/cmd/doctor/doctor.go` with built-in checks in `pkg/cmd/doctor/checks.go`; the `report` subcommand (collector + redaction) lives in `pkg/cmd/doctor/report.go` and `report_redact.go`. The check registry lives in `pkg/setup/`; the shared OS-version string comes from `pkg/osinfo`.

See the spec: [`0092-bug-report-diagnostics-command`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0092-bug-report-diagnostics-command).
