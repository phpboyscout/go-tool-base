---
title: Plugins
description: How a gtb tool finds, verifies and trusts plugin executables, and revokes the keys that sign them.
---

# Plugins

`pkg/pluginhost` lets a tool ship heavyweight commands as separate executables,
called plugins. The tool lists each plugin as a command and runs it only once it
is trusted. Trusting a plugin checks its signature against a plugin key built
into the tool, then records its digest. A new build, a stranger's signature or a
revoked key is refused, and the error names the fix.

The design is [spec 0223](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0223-a-tool-can-ship-heavyweight-commands-as-a-plugin).

!!! warning "Plugins are a preview"
    The plugin transport's credentials are still under review (spec 0223 D22).
    Until that review passes, a tool that hosts plugins says so in `version`
    and with a doctor warning, and gtb labels the feature "preview" wherever it
    offers it.

!!! note "Launching is not in this release"
    This release finds, verifies and trusts plugins. A plugin that passes every
    check is refused with "this build of the tool checks plugins but cannot
    launch them yet". Launching arrives in a later release.

## Linking the host

The host is a link: a blank import from the tool's `main` gives the tool plugins,
and a binary without it has no `plugin` command.

A generated tool gets it by choosing the `plugins` feature, which is off unless
asked for: `gtb generate --features ...,plugins`, or
[`gtb enable plugins`](../../reference/cli/enable-disable.md#plugins) on an
existing project. Either writes `cmd/<tool>/plugins.go`, the trust-keys
package's `internal/trustkeys/plugins.go` with its `plugins/` directory, and two
constants in the root that fix verification and the key source.
`gtb generate --plugin-key` and `gtb enable plugins --public-key` embed the
plugin key there, and a re-run of `enable` adds a rotated key or a partner.
Without one, an interactive `generate` with `sigillum` on the `PATH` offers to
make the key, and a host left keyless is warned about at generate and refuses
its plugin commands at run time.

```go
import _ "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
```

The import declares the `plugins` feature (`props.PluginsCmd`) and contributes:

- the `plugin` command (alias `plugins`), with `plugin trust`;
- a top-level command for each plugin found;
- doctor's plugin checks.

None of these commands is published over MCP, so an MCP client can neither run
nor trust a plugin.

The host's security settings live on `props.Tool.Plugins` and are fixed when
the tool is built. No config key, flag or environment variable changes them.

| Field | Meaning |
| :--- | :--- |
| `Keys` | The armored public plugin key, or keys. A tool with none refuses every plugin, says so in `version` and fails doctor, unless it was built with verification off. Its own commands are unaffected. |
| `Partners` | Partner keys, each with an endorsement: a detached signature by the plugin key over the partner key's fingerprint. A partner without a valid endorsement is ignored, and doctor fails. |
| `KeySource` | `embedded` (the default), `external` or `both`. With `external` or `both`, `plugin trust` also requires the plugin key published over WKD to be the key that signed. |
| `KeyEmail` | The plugin key's WKD address. Leave it empty, as a generated tool does, and the host reads it from the keys: every plugin key must carry exactly one shared email in its user IDs, or `external` and `both` fail. |
| `Unverified` | Run plugins without checking who signed them. Such a build warns on every plugin run, fails doctor and says so in `version`. |
| `RevocationList`, `RevocationListSignature` | A plugin revocation list built into the tool. |
| `RevocationListURL` | Where `plugin trust` fetches the current revocation list. |

## Where plugins are found

Plugins live in the tool's plugin directory, `plugins/` under the tool's config
directory (`~/.<tool>/plugins` by default). A plugin named `heavy` for the tool
`mytool` is either:

- the executable `mytool-heavy` (`mytool-heavy.exe` on Windows), or
- an entry file `mytool-heavy.path` holding one absolute path to the executable
  elsewhere.

Its signature, `<executable>.sig`, sits beside the executable, not beside the
entry file. A name must match `^[a-z][a-z0-9-]{0,62}$`; other files are ignored.

The plugin, its entry file and every directory above either must be owned by
you or root and writable by nobody else. A root-owned sticky directory such as
`/tmp` is allowed further up, but not as the plugin directory itself or as the
directory holding an entry file's executable. On Windows, Administrators, SYSTEM and TrustedInstaller count as root.

A plugin whose name is already taken by a command, or an alias, is skipped with
a warning, and doctor fails naming it. `plugin` and `plugins` are always taken.

## Trusting a plugin

```text
mytool plugin trust heavy                        trust it for you
mytool plugin trust heavy --system --as alice    trust it for every user (as root)
mytool plugin trust --list                       list trusted plugins
mytool plugin trust heavy --forget               stop trusting it
```

`plugin trust` checks the plugin's signature, then records its digest and the
fingerprint of the key that signed it in `plugins.yaml` in the tool's config
directory. With `--system` the record goes in `/etc/<tool>/plugins.yaml` instead.
`--system` needs root and `--as`, the user who will run the plugin, and is
refused on Windows and on a build with verification off. The system file is
readable by everyone (mode 0644), since every user's plugins depend on it, and
your own is readable only by you (0600). The host creates `/etc/<tool>` at
0755 whatever root's umask; if you create it yourself, every user needs search
permission on it, or every plugin is refused for them.

Replacing a plugin with a new build is how it is upgraded: run `plugin trust`
again. Until then the new build is refused, because its digest no longer
matches.

When a plugin runs, the host reads it once, checks the signature of the bytes it
read, then looks for a record whose digest matches: yours first, then the
system's. It makes no network call. If either trust file cannot be read, every
plugin is refused and the other file is never used in its place.

## Revoking a plugin key

A compromised plugin key is revoked by a list signed by the tool's rotation
authority (`props.Tool.Signing.RotationAuthorityKeys`), in the same format as a
release key rotation. A plugin revocation list only revokes. It never adds a
key, because only a new build of the tool adds a plugin signer.

The host reads a list from three places:

- the one built into the tool;
- one beside the plugin's executable, `<executable>.rotate-keys.json` with its
  `.minisig`;
- the keys site, fetched by `plugin trust` from `RevocationListURL`.

The newest valid list is stored in `plugin-rotation.json` in the tool's config
directory and applies to every run after, offline. An older, expired or badly
signed list is logged and ignored. Revoking the only plugin key is allowed: every
plugin is then refused until a new build of the tool ships a new key. A refusal
names the revoked key and its revoke date.

## Project files

An untrusted project-local `.<tool>.yaml` can set no `plugin_host.*` key, and no
`.env`, `.keychain` or `.value` key under `plugins.<name>.`. See
[project-local trust](config/index.md#project-local-trust-security-keys-are-ignored-until-you-trust-the-file).

## Doctor

| Check | Fails when |
| :--- | :--- |
| Plugin host | Never: it warns while plugins are a preview. |
| Plugin verification | The build has verification off, no plugin key, a partner key without a valid endorsement, or a key source of `external` or `both` with plugin keys that do not share one email. |
| Plugin trust files | A trust file cannot be read. It warns when a plugin has a record in both files. |
| Plugins | Any plugin would be refused, with each reason. |
| Command names | A plugin was skipped because its name is taken. |

The errors are listed under [`pkg/pluginhost`](errors.md#pkgpluginhost).
