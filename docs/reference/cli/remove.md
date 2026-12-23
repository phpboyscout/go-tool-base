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
| `--force, -f` | `false` | Also delete files a plain `.gtb/ignore` rule covers and files that are not in the last commit. Never deletes a sealed file. |
| `--dry-run` | `false` | Print what would be deleted, or why the run would be refused, and change nothing. |

Removal deletes the command's whole folder, its subcommands included, and their
documentation pages. It also takes the command out of its parent, the manifest and
any rule `gtb generate command protect` added for it. The run lists each subcommand
it removes, and each file that gtb did not write or that has changed since.

It works all of that out first, and refuses without changing anything when:

| What it finds | With `--force` |
|---|---|
| a file in the command's folder is under a plain [`.gtb/ignore`](../../how-to/configure-generator-ignore.md) rule | the file is deleted |
| a file in the command's folder is sealed | still refused: run `gtb ignore unseal` first |
| a file it would delete is not in the last git commit as it stands | the file is deleted, and git cannot give it back |
| the parent's `cmd.go` is sealed and still registers the command | still refused: take the registration out by hand, or unseal the parent |

The refusal names every file of the first three kinds. The git check covers
uncommitted, edited and git-ignored files. It leaves out a `cmd.go`, `init.go` or
`main_test.go` that is still as gtb wrote it. A command you generated and never
committed is refused too, because its `main.go` is only on your disk. Without git, a
repository or a first commit, every other file counts as uncommitted.

A documentation page under a rule is kept and named, and the command still goes. So
is anything in the command's docs folder that is not one of these commands' pages,
such as an image.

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

> Run with `--help` for the complete, authoritative flag set.
