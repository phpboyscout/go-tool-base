---
title: "Change a generated tool's settings after generation"
description: "Use gtb set, enable and disable to change what a generated project records, without editing YAML or running regenerate by hand."
---

# Change a generated tool's settings after generation

Every author setting of a generated project lives in `.gtb/manifest.yaml`, and
every command that changes it also brings the generated files into line, so you
never edit YAML and then remember to regenerate.

## Change a value

```bash
gtb set chat.default.provider openai
gtb set chat.default.model gpt-5
gtb set telemetry.endpoint https://telemetry.example.internal
```

`gtb set` validates the value the way the generate flags are validated: a chat
default the tool does not link, a malformed endpoint or an unknown config layer
is refused and nothing is written. The path is the manifest's (see the
[set reference](../../reference/cli/set.md)); `gtb set bogus x` prints the full
list.

## Turn a feature on or off

```bash
gtb enable ai
gtb disable keychain
gtb enable signing --email release@example.com
```

`enable` and `disable` re-render the root command, the adapter files and any
derived field the feature needs in the same run. Enabling `ai` records the
default provider list and writes `cmd/<name>/chat.go`; disabling `ai` removes
it again, the way disabling `keychain` removes `cmd/<name>/keychain.go`.

## Set a feature's option

```bash
gtb set features.mcp.mode direct
gtb get features.mcp.mode
gtb unset features.mcp.mode
```

A feature's options are recorded on its entry in the manifest, and only when
they differ from the default. Disabling the feature keeps them, so they apply
again when you enable it. `gtb generate project --feature-option mcp.mode=direct`
sets one when the project is created. The
[set reference](../../reference/cli/set.md#feature-options) lists the options.

## Choose how MCP publishes the tool

```bash
gtb set features.mcp.mode direct
gtb set features.mcp.mode compact
```

The mode is the `mcp` feature's option. `gtb wizard` asks it on its feature
options page. Its MCP page lists the project's commands and the built-ins of
its selected features, so you can tick which are on the surface. A changed tick
is `gtb enable mcp <path>` or `gtb disable mcp <path>`.

A built-in is decided by path, on two lists (`mcp.enable` and `mcp.withhold`)
that `gtb set` refuses. Only those two verbs, the wizard, and the
`--mcp-enable`/`--mcp-withhold` flags of `generate project` and
`regenerate project` write them. An attached command is not on the page, and
those verbs decide it by path too.

```sh
```

Compact (the default) publishes three discovery tools whatever the size of the
command tree; direct publishes one native tool per command so a client's own
approval UI sees each tool's annotations. The choice is rendered into the
generated root and takes effect on the next build.

## Describe a command to MCP clients

```bash
gtb annotate report --read-only --title "Spend report"
gtb annotate generate --open-world --idempotent=false
gtb annotate generate --clear
```

`annotate` records the command's MCP tool annotations in its manifest entry
(`mcp_hints`) and re-renders its `cmd.go`. Each hint flag is tri-state, so a
later call changes only the hints it names. See the
[annotate reference](../../reference/cli/annotate.md).

## Be asked instead

```bash
gtb wizard
gtb wizard --dry-run
```

The generation wizard runs again with every page pre-filled from the manifest.
Accept a page to keep it; change an answer to change the setting. `--dry-run`
prints what would change and writes nothing.

## Clear a value or read one back

```bash
gtb unset chat.default.model
gtb get chat.providers
```

## Why not delete the generated file?

Every `DO NOT EDIT` file under `cmd/<name>/` is
re-emitted from the manifest by every command that writes it, so a deleted file
comes back. The durable override is the manifest field: `chat.providers: []`
to ship no provider, `gtb disable keychain` to drop the keychain, `gtb disable
signing` to turn signing off. See the
[manifest concept](../../explanation/concepts/manifest.md).
