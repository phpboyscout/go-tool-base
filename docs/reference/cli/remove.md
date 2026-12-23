---
title: remove Command
description: Framework-developer command to remove a generated command from a project.
date: 2026-06-26
tags: [reference, commands, remove, gtb]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# `remove` Command

`gtb remove` removes generated components from a project. Part of the
**framework-developer** CLI. See [Removing Commands](../../how-to/framework-cli/remove-commands.md).

## Usage

```bash
gtb remove command --name <name> [flags]
```

## Subcommands

| Subcommand | Purpose |
|---|---|
| `command` | Remove a command from the project. |

### `remove command`

| Flag | Default | Description |
|------|---------|-------------|
| `--name, -n` | — | Command name to remove (kebab-case). |
| `--parent` | `root` | Parent command name. |
| `--path, -p` | `.` | Project root. |
| `--force, -f` | `false` | Remove the command even if a `.gtb/ignore` rule covers its `cmd.go`. |

A command whose `cmd.go` a [`.gtb/ignore`](../../how-to/configure-generator-ignore.md)
rule covers is refused, because removal deletes the whole folder and the rule
says those files are yours. The error names the rule. Pass `--force` to remove
the command anyway. Removal also deletes the
command's documentation page (resolved through the project's docs layout, flat
or Diátaxis) and de-registers it from its parent.

A parent whose `cmd.go` you edited loses the registration and keeps the rest, and
the run warns. Its recorded hash does not move, so the next `regenerate project`
reports the edit. Removing its last child would turn the parent back into a leaf:
an edited `cmd.go` is kept instead, with or without `--force`, unless you agree
to the overwrite at the prompt.

A parent the manifest records no hash for (after `regenerate manifest`, say) is
treated the way `regenerate project` treats it, as not created by gtb: it loses
the registration, stays unrecorded, and is kept when its last child goes.

`remove` takes out a registration written as its own statement,
`cmd.Register(pkg.NewCmdX(props))`, or through a variable bound alone to the
constructor. A top-level command comes out of the root's `NewCmdRoot` call,
including the slice literal an adapter root spreads into it. When the parent still uses the command's package any other way,
such as a registration inside an `if`, `defer` or function literal, a dot
import, a variable bound beside another, or a registration call that also
registers another command, `remove` stops without changing
anything and names the parent. It also stops, and names the file, when any
non-test file outside the command's own directory still imports the command's
package or a package below it, beyond the one import it takes out of the parent:
a second import in the parent, a helper in another file of the parent's package,
or a package below the command that the parent calls into. It stops as well if
it cannot read the project to check, or cannot find the parent's `cmd.go` or its
constructor to take the registration out. Take the registration or the import
out by hand and run it again.

A parent sealed with `gtb ignore seal` is never written, so `remove` leaves its
registration and import in place and still deletes the command. Take them out
by hand.

> Run with `--help` for the complete, authoritative flag set.
