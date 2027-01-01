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

When you build a CLI with GTB, the framework turns each command you [choose to expose](#choosing-what-an-agent-can-run) into an **MCP tool definition**:

- **Command Name** -> **Tool Name**
- **Short Description** -> **Tool Description**
- **Flags & Arguments** -> **JSON Schema Parameters**

## Exposing your Tool

A tool has the `mcp` command group when its binary links `pkg/mcp`, which a
generated project does by default. No command is exposed until you say so: see
[Choosing what an agent can run](#choosing-what-an-agent-can-run). `mcp start` runs a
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
2.  **Discover** the commands you have exposed as tools.
3.  **Contextually call** your commands when a user's prompt requires it.

## Why use MCP?

- **Universal Compatibility**: Write once, and your tool works across any AI assistant that supports the protocol.
- **Little effort**: no wrapper code. `gtb enable mcp <command>` exposes a command, and its flags and arguments become the tool's parameters.
- **Safety & Control**: The AI is restricted to the commands you've exposed and the parameters they define.

---

!!! tip
    To see how to configure specific AI clients (like Cursor or Claude Desktop) to use your tool as an agent, refer to the [MCP CLI Guide](../../reference/cli/mcp.md).


## Choosing what an agent can run

A command is an MCP tool **only when it is enabled**. A tool that links `mcp`
serves the framework's read-only built-ins and nothing else until its author
enables more, so a command that publishes, spends or touches secrets never
reaches an assistant because someone forgot to withhold it. Every command stays
fully usable on the CLI whatever its exposure.

### The model

- **Off unless enabled.** A command is on the surface when it carries its own
  enable (`setup.IncludeInMCP`, which a generated command gets from
  `mcp_enabled: true`) or its path is on `props.Tool.MCP.Enable`.
- **Each command on its own.** Enabling `deploy` exposes `deploy` and nothing
  beneath it. `deploy status` needs its own enable, so a subcommand added later
  never lands on the surface without someone deciding it should.
- **The framework's default set.** These built-ins are enabled out of the box,
  because they only read: `version`, `doctor`, `changelog`, `config get`,
  `config list`, `config validate` and `telemetry status`. `docs` only reads
  too, but it opens an interactive viewer that an MCP client has no terminal
  for, so it is off. Every other built-in (`update`, `init`, `config set`,
  `config unset`, `config migrate-credentials`, `telemetry enable`, `telemetry disable`) is
  off until the author enables it.
- **Withholding beats enabling.** A path on `props.Tool.MCP.Withhold` takes that
  command and everything beneath it off the surface, whatever enables it. That
  is how a tool takes a default built-in off.
- **An author's exclusion beats a default.** `setup.ExcludeFromMCP` on a command
  keeps it off, along with any framework default beneath it. A subcommand the
  author enables is still on, because that decision is nearer to it.
- **Plugins are never published.** The plugin host keeps `plugin`,
  `plugin trust` and every plugin off the surface, whatever either list says,
  because a plugin's commands come from whichever build is installed and no
  author can vouch for them. The built tool refuses to serve while its enable
  list names any of them. `gtb enable mcp` refuses `plugin` and `plugin trust`,
  but it can't tell a plugin's name from an attached command's, so it lists one
  and the built tool catches it.
- **Build-time only: no runtime toggle.** Exposure is baked into the binary, as
  a command annotation and the root's `props.Tool.MCP`. No config file,
  environment variable or flag changes it at run time, so the MCP surface is
  **fixed and auditable in the shipped binary**. Changing it is a regenerate
  (or the `gtb enable/disable mcp` verbs below) and a new build.

A hand-written tool does the same in code:

```go
deploy := setup.IncludeInMCP(setup.Wrap("deploy", newDeployCmd(props)))

tool.MCP = props.MCPConfig{
    Enable:   []string{"config/set"}, // a built-in beyond the default set
    Withhold: []string{"doctor"},     // a default built-in taken off
}
```

### Turning exposure on and off

For a tool built with GTB's generator, use the framework verbs (they update
`.gtb/manifest.yaml` and re-render the affected command's `cmd.go`). `gtb
enable/disable mcp` is **dual-purpose**, with **no argument** it toggles the
`mcp` *feature* (the MCP server subsystem); with **one or more command paths** it
decides those commands' exposure:

```bash
# Put a command on the MCP tool surface
gtb enable mcp post

# Put it and every command beneath it on, each as if named
gtb enable mcp --subtree post

# Take a command off (still runnable on the CLI); its children stay as they are
gtb disable mcp post

# No argument → toggles the mcp FEATURE on/off (not per-command exposure)
gtb disable mcp
```

Or decide at scaffold time:

```bash
# Generate a command assistants can run (it stays runnable on the CLI either way)
gtb generate command -n status --mcp-enabled

# Start a project with a writable built-in on, and a default one off
gtb generate project --mcp-enable update --mcp-withhold doctor
```

The interactive `gtb generate command` prompt asks **"Expose to MCP?"** and
defaults to leaving the command off. `gtb generate project` and
`gtb regenerate project` take `--mcp-enable` and `--mcp-withhold`, repeatable,
for generated commands and built-ins alike.

Whenever `mcp` is selected, the project wizard's MCP page lists every generated
command and every built-in of the selected features, with what is on today
ticked: on a new project that is the read-only built-ins. On an existing project,
[`gtb wizard`](../../reference/cli/wizard.md) applies each tick you change as the
same `enable mcp`/`disable mcp` call.

A command whose `cmd.go` a `.gtb/ignore` rule covers is refused by
`enable/disable mcp`, and the wizard lists it without a tick box. Take the rule
away, or add or remove `setup.IncludeInMCP` in the file by hand.

### Built-in and attached commands

The per-command decision lives in a generated command's own `cmd.go`, so it
cannot reach a command gtb did not generate: a built-in such as `update` or
`config set`, or one a module attaches with `gtb attach command`. Those are
decided by path:

```bash
gtb enable mcp update config/set   # onto properties.mcp.enable
gtb disable mcp doctor             # a default built-in, onto properties.mcp.withhold
```

gtb knows the framework's built-ins from a catalogue, so it knows which are in
the default set and which feature each needs. A built-in outside the default
set goes on `properties.mcp.enable`. A default one is turned off by putting it
on `properties.mcp.withhold`. A built-in of a feature the project does not
select is refused, naming the feature. The root is re-rendered with both lists
in `props.Tool.MCP`, and they take effect from the next build.

The withhold list differs from every enable in three ways:

- **Nothing overrules it.** A withheld path covers the command and everything
  beneath it, and a module that stamps `setup.IncludeInMCP` on its own command
  does not get a say over the author of the binary. A path under a withheld
  command cannot be enabled on its own, and a built-in with an enabled command
  beneath it cannot be withheld without `--subtree`.
- **gtb cannot check an attached path.** An attached command is not visible from
  the project, so gtb accepts any well-formed path and tells you to confirm with
  `<tool> mcp tools` after the build. The built tool checks instead: if a path
  on either list names no command, `mcp start`, `mcp stream` and `mcp tools`
  refuse to run and name it, so a typo fails your first run and never ships. A
  path whose first command is a feature that is off (`update` with the update
  feature off) is let through. A deeper command a feature adds is not:
  `docs/ask` with ai off would stop the server, and so would `plugin/trust`
  with plugins off, whose root is not named after its feature. So gtb leaves a
  built-in whose feature is off out of the rendered root, and keeps it in the
  manifest until the feature comes back.
- **It outlives the mcp feature.** `gtb disable mcp` with no path leaves both
  lists alone, so turning MCP back on changes nothing about the surface.

Only those two verbs write the lists. `gtb set mcp.withhold` and
`gtb set mcp.enable` are refused.

### How it works

`setup.IncludeInMCP` stamps an annotation on the command, and
`setup.IsExposedToMCP` reports whether a command carries it. The framework's
built-ins use `setup.IncludeInMCPByDefault` instead, which gives way to
`setup.ExcludeFromMCP` on the command or any ancestor. `pkg/mcp.BindingOptions` hands the go/mcp Cobra binding one exposure
policy: a command is bound when it carries its own enable or its path is on
`props.Tool.MCP.Enable`, it is not a pure group, neither its path nor an
ancestor's is on `props.Tool.MCP.Withhold`, and neither it nor an ancestor was
stamped with `setup.KeepOffMCP`, as the plugin host stamps its commands.

Both lists are checked where serving starts. If a path on either names no
command, `mcp start`, `mcp stream` and `mcp tools` refuse to run and name it, so
a typo fails your first run rather than shipping a surface you did not mean.
An enabled path that names a command kept off MCP refuses the same way.

See the [opt-in exposure
spec](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0232-mcp-exposure-is-opt-in) for the full
design, and `setup.IncludeInMCP` / `setup.IsExposedToMCP` for the API.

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
- **A marked flag is withheld.** `setup.WithholdFlagFromMCP` takes one flag of a
  command off the surface and leaves the rest. See
  [Withhold one flag](../../reference/cli/mcp.md#withhold-one-flag).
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
