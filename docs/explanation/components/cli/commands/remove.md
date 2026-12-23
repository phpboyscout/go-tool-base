---
title: Remove Command
description: Internal command for safely removing components and their registrations.
date: 2026-02-16
tags: [components, internal, commands, remove]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Remove Command

The `remove` command group handles the safe deletion of components.

## Help Output (`remove --help`)

```text
Remove commands or other components from an existing gtb project.

Usage:
  gtb remove [flags]
  gtb remove [command]

Available Commands:
  command     Remove a command from the project

Flags:
  -h, --help   help for remove

Global Flags:
      --ci                   the tool is running in a CI environment: no prompts, no update check, no telemetry consent
      --config stringArray   config files to use (default [/home/mcockayne/.gtb/config.yaml,/etc/gtb/config.yaml])
      --debug                forces debug log output
```

## Subcommands

### Command

Deletes a command's implementation (`pkg/cmd/<name>`) and registration, and removes it from `manifest.yaml`.

De-registration removes **both** the parent's import and its registration of the
command: whether that registration is a standalone `cmd.Register(child…)` /
`AddCommand(child)` statement (a subcommand parent) or a variadic argument inside
the root's `NewCmdRoot(p, child…)` call (a top-level command). With the external
command adapter attached, the root's own commands sit in the slice literal of
`append([]*setup.Command{child…}, external.Commands(p)...)`, and the child comes
out of that literal. Removing only one
of the two would leave the project uncompilable; both go together.

**Help (`remove command --help`):**

```text
Remove a command from the project: filesystem cleanup, manifest update,
and parent de-registration.

The run is refused, and changes nothing, when it would delete a file that a
.gtb/ignore rule covers or that is not in the last commit. --force agrees to both,
but never to deleting a sealed file.

Examples:
  # Remove a command named 'test-command'
  gtb remove command --name test-command

  # Remove a subcommand 'child' under 'parent'
  gtb remove command --name child --parent parent

  # See what would be deleted
  gtb remove command --name test-command --dry-run

  # Remove a command and its uncommitted or ignored files
  gtb remove command --name secret --force

Usage:
  gtb remove command [flags]

Flags:
      --dry-run[=true|false]   Print what would be deleted, or why it would be refused, and change nothing
  -f, --force[=true|false]     Also delete files a .gtb/ignore rule covers and files not in the last commit; never a sealed file
  -h, --help[=true|false]      help for command
  -n, --name string            Command name (kebab-case)
      --parent string          Parent command name (default: root) (default "root")
  -p, --path string            Path to project root (default ".")
```
