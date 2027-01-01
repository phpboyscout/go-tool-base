---
title: Config Command
description: Programmatic read/write access to individual configuration values for CI pipelines and scripted setup.
date: 2026-03-29
tags: [components, commands, config, ci]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Config Command

The `config` command provides programmatic read/write access to individual configuration values.
Its primary audience is CI pipelines and tool authors automating setup, not humans doing
interactive reconfiguration (use `init <subsystem>` for that instead).

For the catalogue of keys the framework reads (types, defaults, env mapping), see the
[Configuration Keys reference](../config/index.md).

## Usage

```bash
mytool config get <key> [--output text|json|yaml] [--unmask]
mytool config set <key> <value>
mytool config unset <key>
mytool config list [--output text|json|yaml]
mytool config path [--writable] [--output text|json|yaml]
mytool config edit [--editor <cmd>]
mytool config validate
mytool config trust [path] [--list] [--forget]
```

!!! note "File-layer-only operations"
    `set`, `unset`, and `edit` mutate **only the writable config file**, the
    layer `path` reports as `writable`. Values resolved from environment
    variables or CLI flags are not file-backed and cannot be unset or edited;
    `unset` refuses with *not found* for a key that is present only via those
    layers. The result of every write is re-validated against the same schema
    as `config validate`, so these commands can never leave a config the
    validator would reject.

## Feature Flag

The `config` command is **disabled by default**. Enable it via `props.SetFeatures`:

```go
props.SetFeatures(props.Enable(props.ConfigCmd))
```

!!! info "When to enable"
    Enable `ConfigCmd` for developer-facing CLI tools where local YAML config management
    is relevant. For containerized services, leave it disabled, configuration arrives via
    environment variables or mounted secrets, not YAML files.

## Subcommands

### `config get <key>`

Read a single configuration value and emit it to stdout for shell script consumption.

Sensitive values (tokens, passwords, secrets) are masked by default, including those inside
a section or a list, and a credential inside a URL. Use `--unmask` to
reveal the raw value. An MCP client never gets `--unmask`: `config get` is published
to agents without it, so they see only the masked value.

An ordinary value that looks like a credential, such as a SHA-256 checksum, can be redacted
too. In a script, read it with `--unmask`.

```bash
# Plain text output
mytool config get log.level

# JSON output (useful in CI for structured parsing)
mytool config get github.auth.token --output json

# Reveal masked value
mytool config get github.auth.token --unmask
```

**Flags:**

| Flag | Description | Default |
| :--- | :--- | :--- |
| `--output` | Output format: `text`, `json`, `yaml` | `text` |
| `--unmask` | Disable sensitive value masking | `false` |

### `config set <key> <value>`

Write a single configuration value. The value is type-coerced (bool → int64 → string) and
persisted to the config file on disk. The written file is left owner-only (`0600`).

```bash
mytool config set log.level debug
mytool config set feature.enabled true
```

**Credential safety.** When the write would place a recognised credential in a
project-local `.<tool>.yaml`, the repo-root config layer, which the store
writes to ahead of your private config when one is present, `set` warns that
the file may be committed to version control. In an interactive terminal it
asks you to confirm, one line at a time under `--accessible`; declining, or
input that ends before an answer, aborts and leaves the file untouched. In a
non-interactive session (CI, a pipe) it warns and proceeds. The write is never
blocked outright (a project-local secret can be deliberate) but prefer
env-var or OS-keychain storage (see the tool's `init`) for anything sensitive.
A credential is recognised by its value or its key, with the same list of names that
[masking](../../explanation/components/config/index.md#sensitive-value-masking) uses;
env-var and keychain *references* (`…​.env`, `…​.keychain`) are not secrets and
never trip the warning.

**Keys the tool keeps out of project files.** A key the tool declares in
`ConfigSpec.NotFromProject` never goes into a project-local file. When the
write would land in a trusted `.<tool>.yaml`, `set` writes it to your own
config instead and prints the path on stderr
([spec 0231](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0231-a-tool-can-keep-keys-out-of-project-files)).

The line that confirms the write masks a credential, as `config get` does.

### `config unset <key>`

Remove a single configuration value, the inverse of `config set`. Only the writable
file layer is affected. The post-removal config is re-validated **layered over the
tool's embedded defaults** before it is written: removing a key the defaults supply
(e.g. `log.level`) succeeds and the resolved value falls back to the shipped default,
while a removal that would leave the resolved configuration invalid is refused and
leaves the file untouched.

```bash
mytool config unset feature.enabled
mytool config unset ai.model --output json
```

A key that exists only via an environment variable or flag is reported as *not found*,
because there is nothing in the file for `unset` to remove.

### `config path`

Print the config file(s) that contributed to the live configuration. Because configuration
is merged across a precedence chain, several files can contribute; by default `path` lists
each contributing file in merge order plus the `writable` target that `set`/`unset`/`edit`
mutate.

```bash
# All contributing files plus the writable target
mytool config path

# Only the writable target — handy in scripts
mytool config path --writable

# Structured output
mytool config path --output json
```

When no config file is currently loaded, `path` prints only the writable target (the path a
future `set` would create) and notes that no file is loaded. It does not error.

**Flags:**

| Flag | Description | Default |
| :--- | :--- | :--- |
| `--writable` | Print only the single writable target path | `false` |
| `--output` | Output format: `text`, `json`, `yaml` | `text` |

### `config edit`

Open the writable config file in your editor, re-validate it on save, and persist the change
only if it is valid. The editor is resolved from `--editor`, then `$VISUAL`, then `$EDITOR`,
then a platform default (`vi` on Unix, `notepad` on Windows). Editor commands are parsed with
shell-quoting awareness, so both `EDITOR="code --wait"` and quoted paths containing spaces work.

```bash
mytool config edit
mytool config edit --editor "code --wait"
```

`edit` requires an interactive terminal; in CI or a non-interactive pipeline it refuses and
points you at `set`/`unset`. On a non-zero editor exit the original file is left untouched. On
invalid YAML or a schema validation failure the edit is aborted and your unsaved work is
preserved at a reported temp-file path so nothing is lost.

### `config list`

List all resolved configuration values, sorted alphabetically. Sensitive values are masked:
the credential registry's literal keys, keys and sections that name a token, password or secret,
and values that are a token or name one. Pointer keys such as `github.auth.env` (a variable name)
and settings such as `gitlab.ssh.key.type` are shown in full; see
[sensitive-value masking](../../explanation/components/config/index.md#sensitive-value-masking).

```bash
# Human-readable table
mytool config list

# Machine-readable JSON (for CI inspection)
mytool config list --output json
```

### `config validate`

Validate the current configuration against the tool's required schema. Exits non-zero if
any required fields are missing or invalid (e.g. `log.level` outside
`debug`/`info`/`warn`/`error`).

```bash
mytool config validate
```

Unknown-key warnings are reserved for keys that look like genuine mistakes. A
key under a framework section (`log.*`, `update.*`, `server.*`, the provider and
forge sections, …) or one the tool declares in its own embedded defaults is a
recognised key, not flagged. The schema cannot enumerate every feature and
tool key. A key matching neither still warns as a possible typo.

### `config trust`

Like the rest of `config`, this command is there only when the tool's author
[enables it](#feature-flag).

Trust a project-local `.<tool>.yaml` (or `.<tool>` in any format the tool
links) so its **security-sensitive keys** apply.
Until a project-local file is trusted, the framework ignores its self-update
verification, telemetry, credential, forge-address and AI-provider keys, so a
repository you clone cannot silently weaken security posture or choose where the
tool connects. Workflow-tuning keys (logging, output,
feature toggles) always apply, trusted or not, unless the file belongs to another
user: that one is ignored altogether until you trust it. A file in a temporary
directory is never read as a project file, so `config trust` refuses it and names
`--config` instead. See
[Project-local trust](../../explanation/components/config/index.md#project-local-trust-security-keys-are-ignored-until-you-trust-the-file).

```bash
mytool config trust            # trust the project file discovered from the cwd
mytool config trust ./path     # trust a specific file
mytool config trust --list     # list trusted project files
mytool config trust --forget   # revoke trust for the discovered/named file
```

Trust binds to the file's exact content (a SHA-256 recorded in
`~/.<tool>/trusted-projects.yaml`, or `trusted-projects.yaml` in the
[XDG directory](../../how-to/configure-the-config-stack.md#put-the-tools-directory-under-xdg_config_home) of a tool that uses it): editing a trusted file revokes trust until
you run `config trust` again. That includes an edit by `config set`, `config unset`,
`config edit` or `config migrate-credentials`, and each of them tells you when it
happens. An untrusted project-local file is read-only, so
`config set` in an untrusted repository writes to your own config rather than the
committed file. CI runs untrusted by default.

When the tool's config directory is inside a git checkout, no record in that
directory counts, because the repository could have shipped one. `config trust`
exits non-zero with a hint, `--list` shows nothing, and `--forget` has nothing to
revoke. Set the security-sensitive keys through environment variables or flags
instead.

`config trust` never admits `config.sources`, the keys that say where
configuration comes from: a project file cannot set them, trusted or not. Nor does
it admit the keys the tool declares in `ConfigSpec.NotFromProject`, and it
lists those patterns when it trusts a file.

### `config convert --from <file> --to <file>`

Rewrite a config file in another format, each chosen by its extension. Use it
when the tool's own config format has changed and it refuses to start on the
file it finds; the refusal prints the exact command. The values are converted,
comments and formatting are not, so `--from` is left in place for you to
compare and remove. `--to` must not exist yet, and its format must be one the
tool links and can write (yaml, toml, json or hcl). The new file is written
`0600`. It runs even while the tool refuses to start.

```bash
mytool config convert --from ~/.mytool/config.yaml --to ~/.mytool/config.toml
```
