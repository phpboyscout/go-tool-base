---
title: template Command
description: Framework-developer command to manage custom template-overlay sources on a generated project.
date: 2026-06-26
tags: [reference, commands, template, overlays, gtb]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# `template` Command

`gtb template` manages custom template-overlay sources on a generated project,
letting you layer your own scaffolding over the built-in templates. Part of the
**framework-developer** CLI. See [Applying Custom Templates](../../how-to/framework-cli/apply-templates.md)
and [Custom Templates](../../how-to/custom-templates.md).

## Usage

```bash
gtb template <subcommand> [flags]
```

All subcommands accept `--path, -p` (default `.`) for the project root.

`add`, `update` and `remove` regenerate the project, and take `--overwrite allow|deny|ask`
for the files you've edited. The default, `ask`, asks about each one. With no
terminal, or with `--ci`, your version stays and the run names it, says which
template's version wasn't applied, and leaves the merge to you. That covers a
file a template's `replaces:` would take away as well. No value overrides a rule
in `.gtb/ignore`.

## Subcommands

| Subcommand | Purpose |
|---|---|
| `add <src>@<ref>` | Add a custom template-overlay source. |
| `update <name>` | Re-resolve a git source's ref to a new commit and regenerate. |
| `remove <name>` | Remove a source and restore any scaffold it replaced. |
| `list` | Show recorded template sources. |

### `template add <src>@<ref>`

Add an overlay source. `<src>` is a git URL or local path; `@<ref>` pins a git
ref (branch, tag, or commit).

| Flag | Default | Description |
|------|---------|-------------|
| `--name` | *(repo/dir name)* | Source handle used by `update`/`remove`. |
| `--path, -p` | `.` | Project root. |

### `template update <name>` / `remove <name>`

`update` re-resolves the source's ref and regenerates; `remove` deletes the source
and restores any scaffold it replaced. Both take the source handle as their single
argument.

### When one fails

`add`, `update` and `remove` change every file or none. If a source can't be fetched or rendered, the command exits
non-zero and the project, its manifest included, is as it was.

If the files are written but `go mod tidy` or the linter then fails, the change stays and the command exits 3. Fix the
cause and run the check again.

### `template list`

Show the recorded template sources for the project.

> Run any subcommand with `--help` for the complete, authoritative flag set.
