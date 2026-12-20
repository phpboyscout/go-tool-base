---
title: AI Agents & MCP
description: Expose your CLI as an autonomous agent using the Model Context Protocol (MCP).
date: 2026-02-16
tags: [concepts, ai, mcp, agents]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# AI Agents & MCP

GTB enables your CLI applications to act as powerful autonomous agents through native support for the **Model Context Protocol (MCP)**. Instead of just being a manual tool, your application can become a "brain extension" for an AI assistant.

## The Model Context Protocol (MCP)

MCP is an open standard that allows AI models (like Claude or Gemini) to safely discover and interact with local tools. By implementing this protocol, GTB removes the need for custom integrations or wrapper scripts for every different AI service.

### How it Works

When you build a CLI with GTB, the framework automatically maps your **Cobra command tree** to a set of **MCP Tool Definitions**:

- **Command Name** -> **Tool Name**
- **Short Description** -> **Tool Description**
- **Flags & Arguments** -> **JSON Schema Parameters**

## Exposing your Tool

Every GTB application includes a built-in `mcp` command group. `mcp start` runs a
JSON-RPC server over standard I/O, the default transport for editor and desktop
integrations such as Claude Desktop:

```bash
mytool mcp start
```

For a client that connects to a running endpoint, `mcp stream` serves the same
tools over streamable HTTP. It listens on `127.0.0.1:8080` unless `--host` or
`--port` says otherwise, and it adds no authentication, so widen the host only
on a network you trust:

```bash
mytool mcp stream
```

### Integration with AI Assistants

To use your tool as an agent, you simply configure your preferred AI client (like Claude Desktop) to run your tool in MCP mode. The assistant will:

1.  **Call `mytool mcp start`** on startup.
2.  **Discover** all available commands as tools.
3.  **Contextually call** your commands when a user's prompt requires it.

## Why use MCP?

- **Universal Compatibility**: Write once, and your tool works across any AI assistant that supports the protocol.
- **Zero Effort**: No extra code required. If it's a command in your CLI, it's a tool for the agent.
- **Safety & Control**: The AI is restricted to the specific commands and parameters you've defined in your tool's manifest.

---

!!! tip
    To see how to configure specific AI clients (like Cursor or Claude Desktop) to use your tool as an agent, refer to the [MCP CLI Guide](../../reference/cli/mcp.md).


## Gating sensitive commands

By default **every runnable command is exposed as an MCP tool**. For tools with
commands that publish, spend irreversibly, or touch secrets (`post`, `approve`,
`auth`, `deploy`, …), you usually want those **off the MCP surface** so an
assistant cannot invoke them unprompted, while keeping them fully usable on the
CLI. GTB provides per-command, **build-time** exposure control for exactly this.

### The model

- **Exposed by default.** A command with no decision is an MCP tool, exactly as
  before. Tools that gate nothing behave identically to earlier versions.
- **Explicitly excluded per command.** The decision is a property of the
  command's own manifest entry (`mcp_enabled`), tri-state:
  `true` = exposed, `false` = excluded, absent = inherit.
- **Subtree inheritance with override.** Excluding a parent withholds its whole
  subtree; a descendant may set itself back to exposed to override an excluded
  ancestor (and that descendant's own subtree follows it, until some deeper
  command excludes again). Resolution takes the **nearest explicit decision**
  walking up the command tree, defaulting to exposed.
- **Build-time only: no runtime toggle.** Exposure is baked into the binary as
  a command annotation; no config file, env var, or flag can re-expose an
  excluded command at runtime. The MCP tool surface is therefore **fixed and
  auditable in the shipped binary**, a deliberate security property, not an
  oversight. Changing it requires re-generating from an updated manifest (or the
  `gtb enable/disable mcp` verbs below) and shipping a new build.

### Turning exposure on and off

For a tool built with GTB's generator, use the framework verbs (they update
`.gtb/manifest.yaml` and re-render the affected command's `cmd.go`). `gtb
enable/disable mcp` is **dual-purpose**, with **no argument** it toggles the
`mcp` *feature* (the MCP server subsystem); with **one or more command paths** it
gates those commands' exposure:

```bash
# Withhold a command (and its subtree) from the MCP tool surface
gtb disable mcp post

# Put a command back on the surface (records an explicit, auditable re-enable)
gtb enable mcp post

# Gate several at once (each is a command path)
gtb disable mcp post approve auth

# No argument → toggles the mcp FEATURE on/off (not per-command exposure)
gtb disable mcp
```

Or decide at scaffold time:

```bash
# Generate a command kept off the MCP surface (still runnable on the CLI)
gtb generate command -n post --mcp-enabled=false
```

The interactive `gtb generate command` wizard asks **"Expose to MCP?"** as a
dedicated step (defaulting to expose), so the decision is a conscious one. On
an existing project, [`gtb wizard`](../../reference/cli/wizard.md) lists every
command on its MCP page with its current exposure ticked; each tick you change
is the same `enable mcp`/`disable mcp` call.

A protected command is refused by `enable/disable mcp`, unprotect it first.

### Built-in and attached commands

The per-command decision lives in a generated command's own `cmd.go`, so it
cannot reach a command gtb did not generate: a built-in such as `update` or
`config trust`, or one a module attaches with `gtb attach command`. Those are
withheld by path:

```bash
gtb disable mcp config/trust update
```

Each path goes on `properties.mcp.withhold` in the manifest, and the root is
re-rendered with the list in `props.Tool.MCP`. From the next build those
commands, and everything beneath them, are not MCP operations. They still run
on the CLI. `gtb enable mcp <path>` takes a path off again.

The list differs from the per-command marker in three ways:

- **Nothing overrules it.** A module that stamps `setup.IncludeInMCP` on its
  own command does not get a say over the author of the binary, and neither
  does a marker on a descendant. A path under a listed command cannot be
  exposed on its own: `gtb enable mcp keys/publish` under a listed `keys` is
  refused and names `keys`.
- **gtb cannot check the path.** A built-in or attached command is not visible
  from the project, so `gtb disable mcp` accepts any well-formed path and tells
  you to confirm with `<tool> mcp tools` after the build. The built tool checks
  instead: if a listed path names no command, `mcp start`, `mcp stream` and
  `mcp tools` refuse to run and name it, so a typo guarding `sign` fails your
  first run and never ships. A path whose first command is a feature that is
  off (`update` with the update feature off) is let through. A deeper command
  a feature adds is not: `docs/ask` with ai off stops the server. Keep that
  path and turn the feature on, because taking it off would expose `docs ask`
  once ai is on.
- **It outlives the mcp feature.** `gtb disable mcp` with no path leaves the
  list alone, so turning MCP back on re-exposes nothing.

Only those two verbs write the list. `gtb set mcp.withhold` is refused, and the
wizard's MCP page lists generated commands only and never writes the list.

### How it works

GTB stamps a `setup.ExcludeFromMCP(cmd)` or `setup.IncludeInMCP(cmd)` marker
into the generated command constructor (`pkg/setup`, `MCPExposure` enum), and
hands `setup.IsExposedToMCP` (the nearest-ancestor walk) to the go/mcp Cobra
binding as its exposure policy, so a command resolving to excluded is never
bound. The marker round-trips through both `regenerate project` (manifest → code)
and `regenerate manifest` (code → manifest), so the gating is never silently lost.

The withhold list is a second test on the same binding. `pkg/mcp.BindingOptions`
drops a command when its path, or an ancestor's, is on
`props.Tool.MCP.Withhold`, whatever `IsExposedToMCP` says, and the list
round-trips through both regenerate directions as well.

See the [generated command exposure
spec](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0089-mcp-command-exposure-gating) for the
full design, and `setup.IsExposedToMCP` / `setup.ExcludeFromMCP` for the API.

## Telling a client what a command does

Exposure says *whether* a command is a tool. MCP's tool annotations say *what
kind* of tool it is: a display `title` and four behavioural hints,
`readOnlyHint`, `destructiveHint`, `idempotentHint` and `openWorldHint`. A
client uses them to decide what to surface, what to confirm and what to call
freely, without reading the description prose. They are hints, not permissions:
a client may act on them, and nothing in GTB grants access because of one.

### The model

- **Per command, tri-state, no inheritance.** Each hint is `true`, `false` or
  unset. Unset writes no key, so a client sees only what was actually declared.
  A hint describes one executable command; a group states nothing about its
  children, unlike exposure.
- **Recorded in the manifest, rendered into the code.** The command's manifest
  entry carries an `mcp_hints` block, and its `cmd.go` carries one
  `setup.AnnotateMCP(cmd, setup.MCPHints{...})` call after the exposure marker.
  `regenerate project` and `regenerate manifest` round-trip it in both
  directions.
- **Additive.** `setup.AnnotateMCP` adds its keys to `cmd.Annotations` beside
  GTB's feature and exposure keys; it never replaces the map.
- **The keys are ophis's spellings** (`readOnlyHint` and friends). A tool that set
  them by hand under the previous library keeps working, and the go/mcp Cobra
  binding reads the same keys.

### Built-in defaults

Every command the framework ships declares its own hints, so a tool built on
GTB gets them without saying anything:

| Commands | read-only | destructive | idempotent | open-world |
|---|---|---|---|---|
| `version`, `docs`, `changelog`, `doctor`, `config get`, `config list`, `config validate`, `telemetry status` | true | false | true | false |
| `config set`, `config unset`, `telemetry enable`, `telemetry disable` | false | false | true | false |
| `update`, `init` and its subcommands | false | false | false | true |
| `config migrate-credentials` | false | true | false | false |

The four presets behind that table are `setup.MCPReadOnly()`,
`setup.MCPLocalWrite()`, `setup.MCPOpenWorld()` and `setup.MCPDestructive()`; a
hand-written command can apply one the same way:

```go
setup.AnnotateMCP(setup.Wrap("", cmd), setup.MCPReadOnly())
```

### Setting them on a generated command

```bash
gtb annotate report --read-only --title "Spend report"
gtb annotate generate --open-world --idempotent=false
gtb annotate generate --clear
```

See the [annotate reference](../../reference/cli/annotate.md) and
[spec 0201](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0201-gtb-consumes-go-mcp),
which answers [issue #36](https://gitlab.com/phpboyscout/go-tool-base/-/issues/36).

## Common Use Cases

- Integrating your CLI with AI coding assistants (e.g., Cursor, Windsurf).
- Enabling autonomous agents to perform infrastructure or DevOps tasks.
- Providing a standard interface for AI-to-tool communication.

## Implementation

The MCP command is the estate's own [`go/mcp`](https://mcp.go.phpboyscout.uk)
module, wired through `pkg/mcp` (spec 0201 D1). `pkg/mcp` is also the **link**
that gives a tool the feature (spec 0202): a blank import of it from the tool's
`main` declares `mcp` as a link kind and contributes the command to the root
through `setup.SlotRootCommand`, and nothing else in the framework imports
`go/mcp`. `pkg/mcp.NewCmdMCP` builds the `mcp` tree with GTB's conventions
applied once, so a tool built on GTB gets them without saying anything:

- **Exposure** comes from the tree's own markers (`setup.IsExposedToMCP`), and a
  pure command group (`setup.GroupRunE`) is never published: a tool that prints
  usage is noise to a client.
- **The global flags are withheld.** `--config`, `--debug`, `--ci` and
  `--accessible` steer the process, not the command, and `--config` would let a
  client point the tool at another configuration file. `--output` stays, because
  a client wants JSON.
- **`--unmask` is withheld from every command.** It shows a stored credential
  in clear, so an agent can call `config get` and read the masked value, never
  the secret. A tool's own command with an `--unmask` flag loses it on the MCP
  surface too. At a terminal the flag is unchanged.
- **Operations are grouped by feature.** The `setup.Wrap` feature ID becomes the
  operation's group, so `search_tools` narrowed by `config` or `telemetry` means
  the same thing in every GTB tool.
- **The publication mode** comes from `props.Tool.MCP`, rendered from the
  `mcp` feature's `mode` option in the manifest. The binary never reads the
  manifest.
- **The withhold list** is the same field's `Withhold`, rendered from
  `properties.mcp.withhold`: commands kept off the surface by path, for the
  ones a marker cannot reach.
- **Logs go to stderr** at the level the root's `--debug` and config reload
  already move (`Props.LogLevel`); stdout carries the protocol, so the command
  is stamped `setup.MarkProtocolStdout` and the root renders no prompt under it.

### A tool without MCP

The feature is the file. A generated project carries `cmd/<name>/mcp.go`, one
blank import of `pkg/mcp`, and the manifest's `mcp` entry decides whether it
exists: the feature defaults on, so a manifest that says nothing links it, and
`gtb disable mcp` (or `mcp: false`) removes the file. A binary built without the
import has no `mcp` command, no `mcp` feature, and neither
`gitlab.com/phpboyscout/go/mcp` nor the MCP Go SDK in its build:

```sh
go version -m ./bin/<tool> | grep -E 'go/mcp|modelcontextprotocol'
```

prints nothing for such a build, and an SBOM taken from the binary agrees. One
caveat: a tool whose `ai` feature selects `claude-local` or `codex-local`
links `go/chat-mcptools`, the tool bridge those providers need to accept
tools, which imports the same SDK, so such a tool still carries the SDK (not
`go/mcp`) through that module. The generator writes that import into
`cmd/<name>/chat.go` when either provider is selected; no other provider
needs it. A tool that selects one but never passes it tools opts out with
`chat.tool_bridge: false` (`gtb set chat.tool_bridge false`, or
`--chat-tool-bridge=false`), and then carries no MCP SDK at all. A
hand-wired tool adds or omits the import itself; the
[migration note](../../reference/migration/v0.x-mcp-link-kind.md) covers a tool
that predates the link.

### Compact and direct publication

By default a client sees **three tools**, whatever the size of the command
tree: `search_tools`, `get_tool_details` and `call_tool`. The model searches or
browses, inspects the schema of the one it needs, and calls it. This is
progressive discovery: the catalogue is not pushed into every context window,
and a tool with 78 commands costs a client the same as one with three.

The trade is native per-tool approval. A client sees `call_tool` as *the* tool,
so its annotations are conservative (destructive, open-world), and the
per-command hints from `annotate` reach the model through `get_tool_details`
rather than the client's approval UI. A tool that wants one native tool per
command, with each tool's own annotations in the client's UI, sets the mode:

```bash
gtb set features.mcp.mode direct
```

That records `options: {mode: direct}` on the `mcp` entry under
`properties.features`, renders `MCP: props.MCPConfig{Mode: props.MCPDirect}`
into the generated root, and takes effect on the next build.
`gtb set features.mcp.mode compact` returns to the default. The option is kept
while the feature is disabled, so `gtb disable mcp` and `gtb enable mcp` leave
it as it was.
The mode is project-level publication configuration: `gtb disable mcp` still
wins, and per-command `mcp_enabled` and the withhold list still gate exposure.

### Execution

Every call runs the command as a **subprocess of the same binary**, with the
host's environment and working directory, stdin closed, a five-minute timeout
and one MiB of retained output. One command runs at a time; a second call gets
a retryable `busy` failure while search and inspection stay available. A
cancelled call stops the command and everything it started (a process group on
Unix, a job object on Windows). Non-zero exit is a `command_failed` result that
still carries stdout, stderr and the exit code.

`mytool mcp tools` writes the full authorised catalogue to `mcp-tools.json`
regardless of mode: it is the offline view of what a client could discover.

For the module's own contracts see [mcp.go.phpboyscout.uk](https://mcp.go.phpboyscout.uk)
and [go/mcp spec 0001](https://gitlab.com/phpboyscout/go/mcp/-/wikis/specs/0001-progressive-mcp);
for GTB's side, [spec 0201](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0201-gtb-consumes-go-mcp).
