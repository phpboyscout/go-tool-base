---
title: Removing Commands 🧹
description: How to cleanly remove commands and their associated assets from your project.
date: 2026-02-16
tags: [cli, generator, maintenance]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Removing Commands 🧹

Sometimes less is more. As your tool evolves, some commands might become obsolete or deprecated. The `remove` command helps you prune your CLI without leaving ghost code behind.

## The Remove Command

The `remove command` utility cleanly excises a command from your project. It handles the cleanup across three layers:

1.  **Filesystem**: Deletes the command's directory (e.g., `pkg/cmd/my-command`), its subcommands and their documentation pages.
2.  **Manifest**: Removes the entry from `.gtb/manifest.yaml`.
3.  **Registration**: Updates the parent command's `cmd.go` to remove the `Register` call and its import.

```bash
# formatting: off
gtb remove command --name my-command
# formatting: on
```

### Flags

-   `--name`, `-n`: **(Required)** The name of the command to remove (kebab-case).
-   `--parent`: The parent command name (default: `root`). Use path-like syntax for nested parents (e.g., `server/start`).
-   `--path`, `-p`: Path to the project root (default: current directory).
-   `--force`, `-f`: Also delete files a plain `.gtb/ignore` rule covers and files that are not in the last commit (default: `false`).
-   `--dry-run`: Print what would be deleted, or why the run would be refused, and change nothing (default: `false`).

### Examples

**Removing a top-level command:**

```bash
gtb remove command --name status
```

**Removing a nested subcommand:**

If you have a command structure like `server -> start`, you can remove the `start` subcommand like this:

```bash
gtb remove command --name start --parent server
```

**Removing a deeply nested command:**

For `cloud -> provider -> aws`:

```bash
gtb remove command --name aws --parent cloud/provider
```

**Checking first:**

```bash
gtb remove command --name status --dry-run
```

This lists every file, documentation page and subcommand that would go.

### When it refuses

`remove command` changes nothing and names the files when it would delete:

- **a file a `.gtb/ignore` rule covers**, because the rule says the file is yours.
  `gtb generate command protect` adds such a rule;
- **a file that is not in the last commit as it stands**, because git could not give
  it back. That includes a command you have just generated and not committed.

Commit the work and run it again. If you do want those files gone, pass `--force`,
which agrees to both kinds at once:

```bash
gtb remove command --name secret --force
```

`--force` never deletes a sealed file. Run the `gtb ignore unseal` command the error
gives you first.

!!! warning "Destructive action"
    `--force` deletes files git has no copy of. Read the `--dry-run` list first.
