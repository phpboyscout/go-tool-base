---
title: MCP Command
description: Expose CLI functionality to AI agents using the Model Context Protocol (MCP).
date: 2026-02-16
tags: [components, commands, mcp, ai, agents]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# MCP Command

The `mcp` command exposes your CLI tool's functionality to AI agents using the **[Model Context Protocol (MCP)](https://modelcontextprotocol.io/)**.

## Usage

```bash
mytool mcp [subcommand] [flags]
```

## Description

Serves your CLI's commands to AI assistants (Claude, Cursor, VS Code and any
MCP client) as tools, exports the catalogue, and registers the server with an
editor. Every call runs the command as a subprocess of the same binary.

By default the server publishes **compactly**: a client lists three discovery
tools (`search_tools`, `get_tool_details`, `call_tool`) and finds the command it
needs through them. `gtb set features.mcp.mode direct` publishes one native tool
per command instead. See [AI Agents & MCP](../../explanation/components/mcp-agents.md#compact-and-direct-publication).

## Subcommands

### `mcp start`

Serves over standard input and output. Logs go to standard error.

```bash
mytool mcp start [--log-level debug|info|warn|error]
```

### `mcp stream`

Serves the same tools over a **Streamable HTTP** endpoint, under the estate's
controls lifecycle: interrupting the process drains active calls and cleans up
running commands within the shutdown budget.

```bash
mytool mcp stream [--host <host>] [--port <port>] [--origin <origin>]... [--log-level <level>]
```

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--host` | `127.0.0.1` | Host to listen on. Empty means the default. |
| `--port` | `8080` | Port to serve on |
| `--origin` | none | A browser origin to trust besides the server's own (repeatable). Any other browser origin is refused with 403; clients that are not browsers send no `Origin`. |
| `--log-level` | | Log level |

By default only programs on this machine can connect. The command adds no
authentication, so a wider host offers every exposed command to anyone who can
reach it. `--host 0.0.0.0` listens on every IPv4 interface. A server in a
container needs a wider host before anything outside the container can connect.

Use `mcp start` for editor and desktop integrations that launch your tool as a
subprocess; use `mcp stream` for a client that connects to a running endpoint.

### `mcp tools`

Writes the full authorised catalogue as JSON.

```bash
mytool mcp tools [--output mcp-tools.json]
```

Each entry carries `name`, `title`, `description`, `inputSchema`,
`outputSchema` and `annotations`. It is an offline export of what a client
could discover; in compact mode the wire still publishes the three discovery
tools. Use it to confirm which commands a build exposes and what a client is
told about each.

### `mcp claude`, `mcp cursor`, `mcp vscode`

Register the server with an editor:

```bash
mytool mcp vscode enable [--workspace] [--config-path <file>] [--server-name <name>] [--log-level <level>] [--env KEY=value]...
mytool mcp vscode disable [--workspace] [--config-path <file>] [--server-name <name>]
mytool mcp vscode list [--workspace] [--config-path <file>]
```

`enable` writes an entry pointing at this binary's `mcp start` into the
editor's MCP configuration (Claude Desktop's `claude_desktop_config.json`,
`~/.cursor/mcp.json`, VS Code's user `mcp.json`; `--workspace` uses the
project's `.cursor/mcp.json` or `.vscode/mcp.json`). Other entries are
preserved, running it again replaces this entry only, `disable` removes it, and
a file that is not valid JSON is refused untouched. When the
user's own file depends on a home directory and there is no absolute one, the
command fails; pass `--config-path`, or `--workspace` for Cursor and VS Code.
Claude Desktop and VS Code need none where `XDG_CONFIG_HOME` (Linux) or
`APPDATA` (Windows) is an absolute path. A relative one is ignored.

## Choosing what an agent can run

A command is on the MCP tool surface only when it is enabled. With nothing
enabled, a tool serves the framework's default set, the built-ins that only
read: `version`, `doctor`, `changelog`, `config get`, `config list`,
`config validate` and `telemetry status`. A command that is not on the surface
still runs on the CLI.

Enable one of the tool's own commands where it is built:

```go
setup.IncludeInMCP(mycmd.NewCmdDeploy(props))
```

An enable covers that command alone. `deploy status` under an enabled `deploy`
is off until it is enabled too. Your own commands need nothing to stay
off, because off is the default.

`setup.ExcludeFromMCP` keeps a command off, and the framework's defaults beneath
it. Use it on a framework command you add yourself, such as `config`:

```go
return setup.ExcludeFromMCP(gtbconfig.NewCmdConfig(p)) // config get, list and validate stay off
```

- A subcommand you enable yourself, in code or by path, is still on. `Withhold`
  below covers those too.
- On the same command, the exclusion wins. If the code also calls
  `setup.IncludeInMCP` on it, `mcp start`, `mcp stream` and `mcp tools` warn and
  name it. If its path is on `Enable`, they refuse to run, with
  `mcp.ErrEnabledPathExcluded`.

The generator records the same decision in `.gtb/manifest.yaml`:

```bash
gtb generate command -n post --mcp-enabled
```

### Built-in and attached commands

A command the project did not generate has no `cmd.go` to mark. Name it by its
path from the root in `props.Tool.MCP`:

```go
Tool: props.Tool{
    MCP: props.MCPConfig{
        Enable:   []string{"config/set", "update"},
        Withhold: []string{"doctor"},
    },
},
```

- **`Enable`** puts each listed command on the surface. A path covers that
  command alone.
- **`Withhold`** takes each listed command, and everything beneath it, off the
  surface. It wins over every enable, `setup.IncludeInMCP` and `Enable`
  included, which is how a tool takes a default built-in off.

A path may not be on both lists. A generated project writes them with
`gtb enable mcp <path>` and `gtb disable mcp <path>`, which record them as
`properties.mcp.enable` and `properties.mcp.withhold` and re-render the root.
See [enable and disable](enable-disable.md#mcp).

No list can publish the plugin host's commands: `plugin`, `plugin trust` and
every plugin stay off the surface. An enable path that names one stops
`mcp start`, `mcp stream` and `mcp tools` with `mcp.ErrEnabledPathKeptOff`,
naming it. `gtb enable mcp` refuses `plugin` and `plugin/trust` up front. It
can't tell a plugin's name from an attached command's, so it accepts one and
the built tool refuses it.

A path on either list that names no command stops `mcp start`, `mcp stream`
and `mcp tools` with an error naming it (`mcp.ErrEnabledPathNotFound` or
`mcp.ErrWithheldPathNotFound`), because a mistyped path does nothing it was
meant to. The one exception is a path whose first segment is a feature the
tool has turned off: that command is absent on purpose. A deeper command a feature adds, such as `docs/ask` while ai is off,
is still reported, because it cannot be told from a typo. A generated project
never meets that report for a built-in whose feature is off, such as
`plugin/trust` with plugins off: gtb leaves the path out of the rendered root
and keeps it in the manifest, and every command that rewrites the
root (`regenerate project`, `gtb disable <feature>`) names the paths it left
out. They return to the root when the feature is turned back on. The one
exception is a withheld path whose root an attached command could own (an attachment
named after it, any unnamed one, or the external-commands adapter): gtb cannot
see those commands, so it keeps the path rather than risk serving a withheld
command. In a hand-written root, keep such a path on the list and turn the
feature on.

### Withhold one flag

To offer a command but keep one of its flags from MCP clients, mark the flag in code after you define it:

```go
cmd.Flags().Bool("force", false, "overwrite existing files")
setup.WithholdFlagFromMCP(cmd, "force")
```

A client doesn't see the flag, and a call that sends it is refused. On the command line nothing changes.

- **A persistent flag** is withheld from the command and every command beneath it. Mark it on the command that
  defines it.
- **A wrong name stops the server.** A mark on a flag that the command doesn't define itself, such as a mistyped or
  inherited one, withholds nothing. `mcp start`, `mcp stream` and `mcp tools` then stop with
  `mcp.ErrWithheldFlagNotFound`, naming the command and the flag. The tool's other commands still run.
- **A command's own flag that shares a name** with a marked one is not withheld.
- **Nothing puts a marked flag back**, so a module's mark holds in every tool that attaches its command.
- **A required flag can't be withheld.** `mcp start`, `mcp stream` and `mcp tools` stop with
  `mcp.ErrWithheldFlagRequired`, naming the command and the flag, because every call would fail. Flag groups such as
  `MarkFlagsOneRequired` are not checked.

This works in code only. The manifest has no list of flags, so for a built-in command you can withhold the whole command
but not one flag.

### Flags of the built-in commands that are never offered

When you put one of these commands on MCP, a client gets it without the flags below. They show a secret, overwrite or
delete without asking, or reach outside the tool's own files. They still work at a terminal.

| Command | Flags withheld | Why |
|---------|----------------|-----|
| every command | `--unmask` | shows a stored credential in clear |
| `update` | `--force` | reinstalls or rolls back without asking |
| `update` | `--allow-version-mismatch` | installs a binary that isn't the version asked for |
| `update` | `--from-file` | installs a local archive, whose signature can't be checked |
| `config migrate-credentials` | `--yes`, `--skip-verify` | remove a stored credential from the config with nobody to confirm it. `--dry-run` is offered |
| `init` | `--clean` | replaces the config with the defaults |
| `init` and every command beneath it | `--dir` | writes a config file in any folder |
| `man` | `--dir` | writes files in any folder. Without it, the page is returned |
| `docs serve` | `--host` | can open the docs to the network |

`config convert` keeps `--from` and `--to`, because it can't run without them. An agent that has the command can turn any
file in a config format the tool links into a new one in any folder. It never replaces a file.

### Exposure is build-time only

There is no configuration key or flag that changes the MCP surface at runtime.
The decision is baked into the binary, as a cobra annotation
(`gtb.mcp.exposure`), a flag annotation (`gtb.mcp.withheld`) or the compiled-in enable and withhold lists, so the surface a shipped
binary presents is fixed and
auditable. An operator cannot widen it, and a compromised config file cannot
either.

Confirm what a given build actually exposes with `mytool mcp tools`, which
writes the full tool definitions to `mcp-tools.json`. A pure command group is
never exposed, whatever the markers say: it has nothing to run.
