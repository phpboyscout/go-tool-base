---
title: enable / disable Commands
description: Framework-developer commands to toggle capabilities (signing, MCP, features) on a generated project.
date: 2026-06-26
tags: [reference, commands, enable, disable, features, gtb]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# `enable` / `disable` Commands

`gtb enable` and `gtb disable` toggle capabilities on a generated project, either
named features, or the dedicated `signing`, `mcp` and `plugins` capabilities. Part of the
**framework-developer** CLI. For runtime feature flags in your tool's own code,
see [Configuring Built-in Features](../../how-to/builtin-features.md).

## Usage

```bash
gtb enable [feature...] [flags]
gtb enable signing [flags]
gtb enable mcp [command-path...] [flags]
gtb enable plugins [flags]

gtb disable [feature...] [flags]
gtb disable signing [flags]
gtb disable mcp [command-path...] [flags]
```

All commands accept `--path, -p` (default `.`) for the project root.

## `enable` / `disable` `[feature...]`

Enable or disable named built-in features on the project. Pass one or more
feature names to toggle several at once (e.g. `gtb enable ai config telemetry`).
Each toggle flips `properties.features` in `.gtb/manifest.yaml` and re-renders
the generated root command's `props.SetFeatures(...)`. Because the change lives
in the manifest, it **survives `gtb regenerate project`**. The same command
runs the derived-file sync `regenerate` runs (the root command, the adapter
files, the signing files, the derived fields), so the tree builds without a
regenerate afterwards. The links `keychain` and `mcp` are toggleable too, and
for them the file is the toggle: `disable <id>` removes `cmd/<name>/<id>.go`
and `enable <id>` writes it back; nothing is rendered into `SetFeatures`. A
project without `mcp.go` ships without `go/mcp` and the MCP SDK (unless its
`claude-local` or `codex-local` chat provider brings the SDK in through
`go/chat-mcptools`, the tool bridge those providers need, and
`chat.tool_bridge` is not `false`).

Enabling a feature is refused when the project has its own top-level command
with the feature's command name, or an alias of it, because only one of them
could run. `gtb wizard` refuses it too. Remove the command, or generate it under
another name, first. For an alias, remove it from the command's entry in
`.gtb/manifest.yaml` and run `gtb regenerate project`, then enable the feature.

With **no feature argument**, an interactive multi-select of the candidate
features (those not already in the target state) is shown. In a
non-interactive session or under CI there is nothing to prompt with, so the
command errors (`a feature name is required in non-interactive/CI mode`) rather
than printing state.

## Files you have edited

`enable`, `disable` and their subcommands ask before they replace a file you've
edited. With no terminal, or with `--ci`, they keep it, name it and say what to
change by hand. `--overwrite allow` replaces it, `--overwrite deny` keeps it
without asking, and neither overrides a rule in `.gtb/ignore`.

Most of what these commands write is framework files, such as the root command,
which gtb rewrites without asking. To keep your own version of one, add it to
[`.gtb/ignore`](../../how-to/configure-generator-ignore.md).

They run `go mod tidy` and `golangci-lint` afterwards. The linter reports what it
finds and changes nothing.

## `signing`

`enable signing` wires consumer-side release-signature verification; `disable
signing` removes it. With `--key-id` it also wires the release pipeline: the
GoReleaser `signs:` block, and in the file that runs GoReleaser
(`.gitlab-ci.yml` or `.github/workflows/goreleaser.yaml`) the `sigillum` install on GitHub, the
`aws-kms` OIDC credentials, and `--skip=sign` on GitHub builds that aren't tags.
The `aws-kms` backend reads the signer role from a `SIGNER_ROLE_ARN` CI variable,
which you set. A CI file you've edited, listed in `.gtb/ignore`, or take from a
template source is left as it is with a warning (see
[files you have edited](#files-you-have-edited)). An existing `signs:` block is
updated if it's gtb's own and the file is unedited; otherwise you get the block to
paste.

For a project that already holds a release-rotation key, `--key-id` on a forge
channel also adds the lines that put a committed
key-rotation manifest on each release, and `disable signing` takes them out. On
GitHub, Gitea and Codeberg they are a `before` hook and `release.extra_files` in
`.goreleaser.yaml`. On GitLab they are the hook, an `extra_files` glob on the
`gitlab-generic` upload, and `optional_assets` in `.colophon.yaml`. gtb writes
the GitLab lines only for a colophon that reads `optional_assets` (cicd
`v0.68.3` or later), and writes both files or neither. See
[which channels carry the manifest](../../how-to/generate-rotation-key.md#which-channels-carry-the-manifest).

| Flag | Default | Description |
|------|---------|-------------|
| `--email` | — | Release WKD email (`external_key_email`); enables the external trust-anchor leg. |
| `--key-source` | `both` | Trust-anchor source: `embedded`, `external`, or `both`. |
| `--require-signature` | `false` | Fail updates closed when no valid signature is present (flip only once a signed release has shipped). |
| `--require-external-crosscheck` | `false` | Fail closed when the external (WKD) resolver is unreachable. |
| `--key-id` | — | Signing key id/ARN/alias (or PEM path) the release pipeline signs with. |
| `--backend` | *(aws-kms when `--key-id` set)* | Signing backend for the release pipeline: `aws-kms` or `local`, the two `sigillum` links. |
| `--kms-region` | `eu-west-2` | AWS region for the `aws-kms` backend. |
| `--public-key` | *(embedded signing-key)* | Path to the embedded public key the signature identifies. gtb warns when it isn't in `internal/trustkeys/keys/`, the only release keys the tool embeds. |
| `--overlap-key-id` | — | Opens a rotation overlap: the new key each release is also signed with, on the same backend. |
| `--overlap-public-key` | — | The new key's public key. It must be in `internal/trustkeys/keys/`, and a released version should already embed it. |
| `--overlap-kms-region` | *(the primary's)* | AWS region of the new key, when it differs from the primary's. |
| `--promote-overlap` | `false` | Closes the overlap on the new key, which becomes the only signing key. |
| `--end-overlap` | `false` | Closes the overlap on the old key, abandoning the rotation. |

While an overlap is open, the `signs:` entry runs `sigillum sign` twice through
`sh`, and `checksums.txt.sig` holds a signature from each key. The manifest
records the new key under `properties.signing.overlap`. `enable signing`
refuses an overlap with no primary `--key-id`, a public key outside
`internal/trustkeys/keys/` or not in the tree, both closing flags at once, a
closing flag with an `--overlap-*` flag, and a closing flag with no overlap open.
[Rotate your signing key](../../tutorials/rotate-your-signing-key.md) walks the
whole rotation.

See [Secure Releases](../../how-to/secure-releases.md).

## `mcp`

`enable mcp` enables the MCP feature, or puts specific commands on the MCP tool
surface. `disable mcp` disables it, or takes specific commands off. Pass
`command-path` arguments to scope to individual commands. A command is on the
surface only when it is enabled, and the framework enables its read-only
built-ins by default (`version`, `doctor`, `changelog`, `config get`,
`config list`, `config validate` and `telemetry status`). See
[Expose an MCP Server](../../how-to/framework-cli/expose-mcp-server.md).

What a path does depends on where its command comes from:

| The path names | `enable mcp <path>` | `disable mcp <path>` |
|---|---|---|
| A command gtb generated | Records `mcp_enabled: true` and re-renders its `cmd.go` with `setup.IncludeInMCP`. | Records `mcp_enabled: false` and re-renders its `cmd.go` without it. |
| A built-in in the default set, such as `doctor` | Takes it off `properties.mcp.withhold`. | Puts it on `properties.mcp.withhold`. |
| Any other built-in, such as `update` or `config/set` | Puts it on `properties.mcp.enable`. | Takes it off `properties.mcp.enable`. |
| An attached command, such as `sign` | Puts it on `properties.mcp.enable`, and takes it off `properties.mcp.withhold`. | Takes it off `properties.mcp.enable`, or, if that list did not put it on, puts it on `properties.mcp.withhold`. |
| A group of built-ins, such as `config` | Nothing: a group is never served. Name its commands, or add `--subtree`. | The same. |

```bash
gtb enable mcp update config/set   # on the surface from the next build
gtb disable mcp doctor             # a default built-in, withheld
gtb disable mcp --subtree deploy   # deploy and every command beneath it
```

A change to either list re-renders the root.

- **An enable covers one command.** Enabling `deploy` leaves `deploy status` as
  it was.
- **A disable covers one command too.** Disabling `deploy` leaves the commands
  beneath it as they are, and the run names any that stay on.
- **`--subtree`** applies the change to the path and every command beneath it
  that the project has when it runs, as if each had been named. A command
  added beneath it later is off until someone enables it.
- **Built-ins come from a catalogue.** gtb knows the framework's built-ins and
  which feature each needs. `enable mcp` refuses a built-in of a feature the
  project does not select and names the feature to turn on.
- **A built-in your own command may add is refused.** If the `config` feature is
  off and the project has its own `config` command, gtb can't see whether that
  command adds `config/get`. Decide it in that command's `cmd.go`, with
  `setup.ExcludeFromMCP` or `setup.IncludeInMCP`.
- **A command whose `cmd.go` a `.gtb/ignore` rule covers is refused**, and
  nothing changes. The error names the rule. Take the rule away, or add or
  remove `setup.IncludeInMCP` in the file by hand.

`--overwrite` (`ask` by default, or `allow` or `deny`) says what to do with a
generated `cmd.go` that you have edited by hand. `--subtree` needs at least one
path.

- A kept `cmd.go` fails the run. The manifest records the decision, the file
  does not change, and one warning per kept command gives the command to run to
  apply it. The other paths are still done, and the summary counts only those.
- `--overwrite allow` replaces an edited file. It doesn't override a
  `.gtb/ignore` rule.
- A path on either list is carried by the root's `cmd.go`. If `.gtb/ignore`
  covers that file, the run fails until the root carries the lists. Take it out
  of `.gtb/ignore` and run the command again, or edit the root by hand.
- `ask` prompts at a terminal. With no terminal, or with `--ci`, it keeps the
  file.

For a path on the lists:

- A withheld path covers the command and everything beneath it, and no enable
  overrules it. `enable mcp` on a path under a withheld command is refused and
  names that command.
- `disable mcp` on a built-in with an enabled command beneath it is refused,
  because withholding it would take that command off too. Add `--subtree` to
  turn them all off.
- gtb cannot see an attached command from the project, so it does not check
  that the path exists. The run names the paths it changed and tells you to
  confirm with `<tool> mcp tools` after the build. A listed path that names no
  command stops the built tool's `mcp start`, `mcp stream` and `mcp tools`.
- A path is command names separated by `/`, each of lowercase letters, digits,
  `-` or `_` and starting with a letter. Anything else is refused and nothing
  is written.
- Several paths in one call are all checked before any is written. Both lists
  are then written before any generated command is re-rendered, so a failure
  while re-rendering leaves the lists and the commands before it changed. Run
  the command again once the cause is fixed.
- The lists survive `gtb disable mcp` with no path, a regenerate and a wizard
  revisit. `gtb set` and `gtb unset` refuse `mcp.withhold` and `mcp.enable`;
  read the lists in `.gtb/manifest.yaml`.

## `plugins`

`enable plugins` makes the project a [plugin host](../../explanation/components/plugins.md)
and embeds the keys its plugins are signed with. Plugins are a **preview**: the
plugin transport's credentials are still under review, and the command says so
each time it runs. `disable plugins` is the ordinary feature toggle. It removes
the host's link and keeps its keys and options for the next `enable`.

| Flag | Default | Description |
|------|---------|-------------|
| `--public-key` | — | A plugin key to embed, an armored OpenPGP public key file. Repeatable. Copied to `internal/trustkeys/plugins/<name>.asc`. |
| `--partner` | — | A partner key to embed, named after its file. Repeatable, each with `--endorsement`. |
| `--endorsement` | — | The plugin key's detached signature over the `--partner` key's fingerprint, in the same position. |
| `--key-source` | `embedded` | `embedded`, `external` or `both`. `external` and `both` also check the plugin key published over WKD. |
| `--allow-unverified` | `false` | Build a host that runs plugins without checking who signed them. `--allow-unverified=false` turns verification back on. |
| `--no-key` | `false` | Confirm a host with no plugin key. Needs `--allow-unverified`. |
| `--email` | — | The plugin key's email. Checked against the keys, and printed into the `sigillum` commands. |
| `--backend` | `aws-kms` | `aws-kms` or `local`, printed into the `sigillum keys mint` command. |
| `--key-id` | — | The key id, ARN or PEM path printed into the `sigillum keys mint` command. |
| `--revocation-authority` | — | The minisign public key that signs the tool's plugin revocation lists, as a `.pub` file made with [`sigillum keys minisign`](https://sigillum.phpboyscout.uk/how-to/revoke-a-plugin/#before-you-ship-your-first-plugin). Copied to `internal/trustkeys/plugin-revocation/authority.pub`. |
| `--revocation-list` | — | A plugin revocation list to embed, with its signature beside it as `<file>.minisig`. [`sigillum revoke`](https://sigillum.phpboyscout.uk/reference/cli/revoke/) makes both, and needs sigillum v0.9.0 or later. See [how to revoke a plugin](https://sigillum.phpboyscout.uk/how-to/revoke-a-plugin/). Copied to `internal/trustkeys/plugin-revocation/`. |
| `--revocation-url` | — | Where the keys site publishes the current plugin revocation list. Written to `internal/trustkeys/plugin-revocation/url`. An `https` address with no query or fragment: the signature is read from the same address with `.minisig` added. |

What it checks, all before writing anything:

- A plain `.gtb/ignore` rule doesn't hold back a file you hand the command. A
  `sealed` one stops the run before anything is written.
- Each `--public-key` and `--partner` file holds exactly one public key. A private
  key, or a second armoured block after the first, is refused.
- Each partner is endorsed by a plugin key, embedded already or given in the
  same run.
- With `external` or `both`, every plugin key carries the same one email, which
  is where the host looks the key up over WKD. `--email` must match it.
- `--no-key` with verification on, or with a key, is refused.
- The three `--revocation` flags need release signing. Without it they are refused
  and the error points at `gtb enable signing`.
- `--revocation-list` and `--revocation-url` need a revocation authority, embedded
  already or given in the same run.
- A different `--revocation-authority` needs a `--revocation-list` in the same run
  when the project embeds a list or names a keys site.
- With verification off, all three are accepted with a warning: that tool reads no list.
- The list is signed by the revocation authority and names this tool. With a new
  authority, the new list is checked with the new key and the embedded one with the old.
- The list revokes everything the embedded one does. The refusal names each key,
  build or version it leaves out.
- The list's epoch is higher than the one already embedded, unless the tool was
  renamed. The first list under a new name starts again at epoch 1. Otherwise:

  ```text
  the embedded plugin revocation list is at epoch 4; refusing a list at epoch 3,
  because a release must not carry an older list than the one before it
  ```

- The URL is `https`, with no user name or password, no placeholder host such
  as `example.com`, no control character, and at most 2,048 bytes. The host
  checks it again before every fetch.

A re-run adds keys and partners and keeps the ones already embedded, so this is
how a rotated plugin key or a new partner reaches the next release. A file
already embedded with other content is refused. Removing a key is a deliberate
edit of `internal/trustkeys/plugins/`.

A newer `--revocation-list` is the one exception to that rule: it replaces the
embedded list. If one of the files
cannot be written, gtb puts the earlier ones back. If the files ever stop
matching, for example after a crash between them, the next run refuses them and
names the file. Restore the directory from version control and run it again.
Don't delete the list: the next one is checked against what it revokes. The
project also gets a test, `internal/trustkeys/plugins_test.go`, that fails when
the embedded list and key don't belong together. A re-run without the flag keeps
the list. A different `--revocation-url` is refused like any other changed file.

To stop using the keys site, delete `internal/trustkeys/plugin-revocation/url`. `disable plugins` keeps the
files in that directory, and they do nothing until the next `enable`. If the tool has no update feature, the
command says that the keys site is then fetched only by `plugin trust`. See
[Revoking a key, a build or a version](../../explanation/components/plugins.md#revoking-a-key-a-build-or-a-version).
`gtb generate` takes none of these flags: a new tool has no plugin key to revoke yet.

The key source and verification are the `plugins` feature's options, so `gtb set
features.plugins.key-source` changes them too. Both are fixed when the tool is
built.

gtb mints nothing and links no signing backend. With no plugin key, the command
warns that the host refuses every plugin and prints the commands to make one:

```text
  sigillum keys mint --backend aws-kms --key-id <key id, ARN or PEM path> \
      --name "mytool plugins" --email <plugins@your-domain> --output plugin-key.asc
  gtb enable plugins --public-key plugin-key.asc
```

With key source `external` or `both`, it prints the `sigillum keys wkd` command
that publishes the keys.

> Run any command with `--help` for the complete, authoritative flag set.
