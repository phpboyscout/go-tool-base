---
title: plugin
description: The plugin command of a tool with the plugin host linked, and plugin trust, which approves, lists and forgets plugins.
date: 2026-12-22
tags: [reference, cli, plugins]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# plugin

`plugin trust <name>` approves a plugin's current build so the tool will run
it. `plugin trust --list` shows what is trusted, and `--forget` withdraws it.

The `plugin` command (alias `plugins`) exists only in a tool with the plugin
host linked: `gtb generate --features ...,plugins` or `gtb enable plugins`.
`gtb` itself has none. `plugin trust` is its only subcommand. Every plugin the
tool finds also appears as a top-level command of its own, `<tool> <name>`.

None of these commands is published over MCP, whatever the tool's MCP lists say.

## Usage

```text
<tool> plugin trust <name>                      trust it for you
<tool> plugin trust <name> --system --as <user> trust it for every user (as root)
<tool> plugin trust <name> --system --forget    stop trusting it for every user (as root)
<tool> plugin trust --list                      list trusted plugins
<tool> plugin trust <name> --forget             stop trusting it
```

## Flags

| Flag | Meaning |
| :--- | :--- |
| `--list` | List trusted plugins from both trust files, with the file each record is in. Takes no name. |
| `--forget` | Remove the named plugin's record from your trust file, or with `--system` from the system file. Runs nothing. |
| `--system` | Work on the system trust file, `/etc/<tool>/plugins.yaml`, which trusts a plugin for every user. Needs root. Refused on Windows and on a build with verification off. |
| `--as <user>` | With `--system`, the unprivileged user the plugin is launched as to describe itself, so root never runs it. Required with `--system` unless `--forget` is given, and refuses root. |
| `--yes` | With `--system`, record the trust without asking. Needed when no terminal is attached. |

## Trusting a plugin

```text
$ mytool plugin trust deploy
trusted deploy sha256:98485cbfd2a91fe5f3d03970f5d51094060996da548e71384eee847a37404e9e
  signed by 117948C1D68556A30B5B461A5DE872F2484FC8BC
  commands: show
  may read config github.url.api
  may ask for secret plugins.deploy.token
  its commands run in the folder you are in, and files there can affect them
```

`plugin trust` checks the plugin's signature against the plugin keys the tool
was built with, launches it once to ask what it offers, and records the result
in your trust file, `plugins.yaml` in the tool's config directory (mode 0600).
The output lists:

- the digest of the build trusted, and the fingerprint of the key that signed it;
- the plugin's commands;
- each config path it may read outside its own `plugins.<name>` section, with
  `[]` for each entry of a list and `*` for each entry of a map;
- each secret it may ask for.

Trusting a new build marks each path or secret the last build didn't ask for
with `(new)`, and lists what it no longer asks for.

A system trust shows the same list and writes `/etc/<tool>/plugins.yaml`
(mode 0644) only once you agree.

## Listing

```text
$ mytool plugin trust --list
NAME     FILE  DIGEST                                                                   SIGNER
deploy   user  sha256:946777cf628eca027b175853cd210ec120c148eb95a5bc057483ee4293199515  117948C1D68556A30B5B461A5DE872F2484FC8BC
greeter  user  sha256:e6f13504b0c66b195b0dd03ebab2ac604793407e29950fc6bba5ced04ed83356  117948C1D68556A30B5B461A5DE872F2484FC8BC
```

`FILE` is `user` or `system`. When both files hold a record for a plugin, the
one whose digest matches the plugin on disk is used, yours first.

## Forgetting

```text
$ mytool plugin trust greeter --forget
no longer trusting greeter
```

The plugin stays where it is and still appears as a command, but is refused
until it is trusted again.

## Errors

| Message | Cause |
| :--- | :--- |
| `name the plugin to trust` | No name was given, and neither was `--list`. |
| `--as and --yes go with --system` | `--as` or `--yes` was given without `--system`. |
| `--system writes the system trust file` | `--system` was run as a user other than root. |
| `<name>: trust it with plugin trust <name>: the plugin is not trusted` | A plugin was run before it was trusted. |
| `<name>: trust this build with plugin trust <name>: the plugin has changed since it was trusted` | The plugin was replaced after it was trusted. |
| `<name>: the plugin's signature does not verify` | The `.sig` beside the plugin doesn't match its bytes, often a stale signature from an older build. |
| `"<name>": that name is taken by one of the tool's own commands` | The plugin has the name or alias of a command the tool already has, so it can never run. Rename the plugin. |
| `<name>: build <digest> (since <date>): the plugin has been revoked` | The tool's maintainers have withdrawn that build. Install a newer one and trust it. |
| `signed by a revoked key` | The key that signed the plugin has been withdrawn. Install a build signed with a current key. |
| `that version has been revoked` | The plugin refuses to run on this version of the tool, because its maintainers have withdrawn it. Update the tool. |
| `the plugin revocation record cannot be read` | The tool's record of withdrawn plugins is damaged or unreadable. The message names the file. |
| `<plugin> has no command "<word>"` | The plugin has no such command. The hint lists the ones it has. |
| `<path> can be written by other users` | The plugin, its entry file, or a directory above either is writable by someone other than you or root. Remove the write permission with `chmod go-w`. A root-owned sticky directory such as `/tmp` is allowed above, but not as the plugin's own directory. |

Each of these exits 1. `mytool doctor` reports every plugin that would be
refused, with the reason, and fails when the version of the tool you are running
has itself been withdrawn.

## Related

- [Ship your first plugin](../../tutorials/ship-your-first-plugin.md)
- [Ship a plugin](../../how-to/ship-a-plugin.md)
- [Plugins explanation](../../explanation/components/plugins.md)
- [`gtb enable plugins`](enable-disable.md#plugins)
