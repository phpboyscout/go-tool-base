---
title: regenerate Command
description: Framework-developer command to regenerate a project from its manifest, or the manifest from source.
date: 2026-06-26
tags: [reference, commands, regenerate, manifest, gtb]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# `regenerate` Command

`gtb regenerate` rebuilds a project from its `manifest.yaml`, or rebuilds the
manifest by scanning source. Part of the **framework-developer** CLI. See
[Regenerating Components](../../how-to/framework-cli/regenerate-components.md).

## Usage

```bash
gtb regenerate <subcommand> [flags]
```

## Subcommands

| Subcommand | Purpose |
|---|---|
| `project` | Regenerate the project from the manifest. |
| `manifest` | Regenerate the manifest from source code (AST scan). |

Persistent flags:

| Flag | Default | Description |
|------|---------|-------------|
| `--dry-run` | `false` | Preview changes without writing files. |
| `--ai` | `false` | Let this run call a model for a missing doc page. |
| `--no-ai` | `false` | Call no model in this run. Cannot be combined with `--ai` or `--update-docs`. |
| `--provider` | — | Provider to use when the run calls a model. On its own it asks for nothing, and a warning says so. |

### `regenerate project`

| Flag | Default | Description |
|------|---------|-------------|
| `--path, -p` | `.` | Project root. |
| `--force` | `false` | Overwrite existing `main.go` implementation files, except those a rule in `.gtb/ignore` covers. On a flat-layout project, also migrates the docs to the [Diátaxis layout](../../explanation/concepts/documentation-layout.md), unless a rule or an existing file stops one of the pages moving. |
| `--overwrite` | `ask` | Conflict handling: `allow`, `deny`, or `ask`. Applies to every generated file: skeleton assets and per-command `cmd.go`/`init.go`/`main_test.go` alike. |
| `--update-docs` | `false` | Rewrite the command documentation with a model. It is an explicit ask, so it holds under `--ci` too. Without it or `--ai` a regenerate never consults a chat provider: a missing page gets boilerplate and an existing one is left alone, whatever the manifest or config says ([#35](https://gitlab.com/phpboyscout/go-tool-base/-/issues/35), [spec 0211](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0211-ai-generation-is-an-explicit-choice)). |
| `--no-verify` | `false` | Skip `go mod tidy` and `golangci-lint` afterwards; exit 0 unverified (see exit codes). |
| `--mcp-enable` | — | Put the command at this slash path on the MCP surface before regenerating, as `gtb enable mcp <path>` does; repeatable. Refused with `--dry-run`, since it writes the manifest. |
| `--mcp-withhold` | — | Take the command at this slash path off the MCP surface before regenerating, as `gtb disable mcp <path>` does; repeatable. Withholds are applied first. Refused with `--dry-run`. With either flag, a `cmd.go` that is kept (edited by hand under `--overwrite deny`, or covered by `.gtb/ignore`) fails the run once the rest is regenerated, as it fails those verbs. |
| `--dry-run` | `false` | Preview changes without writing. |

#### What it rewrites

Every generated file the framework owns is brought to the current skeleton on
every run: the root command (`pkg/cmd/root/cmd.go`), the entry point
(`cmd/<name>/main.go`), the version package (`internal/version/version.go`),
the generate directives (`pkg/cmd/root/generate.go`), the adapter and link
files beside the entry point, the signing files, and each command's `cmd.go`.
The entry point's package comment is the tool's description from the manifest, which is
what pkg.go.dev and `go doc ./cmd/<name>` show for the command.
The files beside the root carry no hash, so they never raise a conflict; a rule
in [`.gtb/ignore`](../../how-to/configure-generator-ignore.md) is what keeps one
as it is. A Go file of your own at a feature's path is kept without a rule, as
[described below](#conflicts). The exception is `pkg/cmd/root/provenance.go`, which is written with
the manifest whatever the rules say. The per-command `main.go` implementation files are yours and are
rewritten only with `--force`.

`go.mod` is edited in place, never re-rendered (spec 0200). On every run the
seed adds a `require` line for each module the generated tree imports, drops
the line of an adapter whose import has gone, raises the framework's own line
to at least the version of the gtb running (the regenerated code is written
against it), and raises an adapter the generator owns (the forge and chat
adapters, the keychain and signing links) to at least the version this gtb
was built against, since those move with the framework; a module you added
yourself is never touched. It also drops the
`tool` directives a scaffold carried before gtb, golangci-lint and mockery
became installed binaries, and keeps the framework's own (`cmd/changelog`,
`cmd/docs`). `go mod tidy` then owns the result.

#### The framework version check

The code gtb writes needs go-tool-base v0.59.0 or later: from that version, a
command is offered to AI agents over MCP only when you enable it. So every gtb
command that writes a project's Go files or its MCP settings first works out
which version the project builds with, from `go.mod`, any `go.work` that uses the
project, and their `replace` directives. If a `go.work` applies, the version has
to be new enough both with it and without it, because CI and release builds
usually don't have it.

| The project builds with | What gtb does |
|---|---|
| v0.59.0 or later, pre-releases included | Carries on. |
| An older version, and this command updates `go.mod` | Raises it and carries on. `regenerate project`, `set`, `enable` and `disable` for a feature or signing, `attach`, `detach` and `template` do this. |
| An older version otherwise | Exits 1 and changes nothing. `--force` and `--overwrite` don't skip this. |
| A local folder, through `replace` or `go.work` | Warns that the version wasn't checked, and carries on. With `go.work`, the version in `go.mod` is still checked. |
| A version it can't tell: no line for the framework, a `replace` with another module, a file that doesn't parse, or `-modfile` in `GOFLAGS` | Exits 1 and changes nothing. A development build of gtb only warns when the line is missing. |

The message names the fix. It is usually this, run in the project's folder:

```bash
go get gitlab.com/phpboyscout/go-tool-base@v0.59.0 && go mod tidy
```

In a workspace, the printed command has `GOWORK=off` in front of each part. Then
run the gtb command again. You need this when `.gtb/ignore` covers `go.mod`,
because gtb then never updates it.

#### Exit codes: emitted is not verified

After the files are written, `go mod tidy` and `golangci-lint run` run over
the tree. The linter reports and rewrites nothing, because the author owns
parts of the tree. Only `generate project` into a new folder lints with `--fix`,
since gtb wrote every file there. If a rule seals `go.mod` or `go.sum`,
`go mod tidy` is not run and a warning says to run it by hand; a plain rule doesn't
stop it. The result is the run's exit code:

| Code | Meaning |
|---|---|
| `0` | Files written and every verification step passed. |
| `2` | Usage error (a bare or mistyped invocation); nothing written. |
| `3` | Files written, but a verification step failed or could not run. The last line names the step and the reason (`go mod tidy failed: module … not found`; `not verified: no Go toolchain on PATH`; `not verified: golangci-lint not on PATH`). The files stay; fix the cause and run the step yourself. |

`--no-verify` skips the steps and exits `0` with a warning that the tree was
emitted, not verified: for a machine that cannot tidy (offline, or before the
pinned framework is tagged). Spec
[0197](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0197-author-settings-as-one-surface)
D10.

Neither a declined step nor `--no-verify` leaves `go.mod` incomplete: the
generator seeds the direct `require` lines its own imports imply before
verification runs, so a machine without Go gets a `go.mod` that needs only
`go.sum` and the indirect lines, which the first `go build` on a Go machine
supplies. Spec
[0200](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0200-the-generator-owns-the-scaffolds-go-mod-requirements)
D5.

#### Conflicts

A generated file whose content no longer matches the hash recorded in the
manifest raises a conflict. Keeping it is a **skip, not a failure**: the file is
left exactly as it is, the run continues through every remaining command, and
the summary at the end names what was kept along with the rule that would make
it permanent.

```
WARN kept your version path=pkg/cmd/deploy/cmd.go reason="declined at the prompt" remedy="gtb ignore add pkg/cmd/deploy/cmd.go"
```

The exit code is **0**. You asked for your changes to be kept and they were
kept. Only a genuine failure (an unreadable file, a render fault) aborts the run.

On a GitLab project, `.goreleaser.yaml` and `.gitlab-ci.yml` have to agree on how
a release is created. If the run keeps one of them on the old flow (declined, or
covered by `.gtb/ignore`) and rewrites the other, the summary adds a warning that
names the kept file and what to change in it:

```text
WARN kept file is on the old release flow, and the other release file was rewritten for the new one path=.goreleaser.yaml rewritten=.gitlab-ci.yml ...
```

Left alone, the next release is created empty or refused. See the
[GitLab release assets migration](../migration/v0.x-generated-gitlab-releases-carry-their-assets.md).

- `--overwrite ask` (default) prompts per file. With no usable terminal: under
  `--ci`, `CI=true`, `GTB_NON_INTERACTIVE=true`, or no TTY. Nothing is
  prompted and every conflict resolves to keep.
- `--overwrite allow` rebuilds everything, `.gtb/ignore` still excepted. This is
  the deterministic mode for a pipeline that regenerates.
- `--overwrite deny` keeps every diverged file without asking.

None of the three modes applies to the framework's own files listed under
[What it rewrites](#what-it-rewrites), the root command's `pkg/cmd/root/cmd.go`
among them. They carry no hash, so a run cannot tell your edit from an older
skeleton, and it rewrites them every time. To keep one as you wrote it, add a
rule to [`.gtb/ignore`](../../how-to/configure-generator-ignore.md). A run that
replaces different content in one of them says so in its summary, and names
the rule:

```text
WARN rewrote a framework file whose content differed from the skeleton; if that was an edit of yours, it is gone path=pkg/cmd/root/cmd.go remedy="gtb ignore add pkg/cmd/root/cmd.go"
```

A feature's own Go file, such as `cmd/<name>/keychain.go`, is different. If the
file there doesn't carry the `// Code generated by gtb. DO NOT EDIT.` header it's
yours, so a run neither rewrites nor deletes it, and names it in the summary. To
have gtb's file there instead, move yours and run it again.

A gtb upgrade that alters what the skeleton renders is reported the same way,
because without a hash the run cannot tell that from an edit. Every command
that rewrites these files says so, `gtb enable`, `gtb disable`, `gtb set`,
`gtb attach` and `gtb detach` included. They leave out the change you asked
them to make, so the warning means the file held something else as well.

A run also removes files it no longer needs: a retired workflow, a script from
a release channel you left, an adapter for a feature you turned off, a file a
template now replaces. It deletes a skeleton file only while the file still
matches its recorded hash. One you have edited, or that `.gtb/ignore` covers,
stays, and the run names it.

Any other file the manifest has no hash for, but which exists with different
content, was not created by gtb: a project scaffolded into an existing repository, or a
file a newer gtb adds that the project already had. It is treated as a conflict
in the same way, reported with the reason `not created by gtb`, and stays
unrecorded, so it is protected on every later run too. Likewise, a project
already configured for Renovate under another name (`renovate.json`,
`.renovaterc`, and the like) does not get gtb's `renovate.json5` beside it.

A file covered by [`.gtb/ignore`](../../how-to/configure-generator-ignore.md) is
not compared, prompted about or written at all, and outranks both `--force` and
`--overwrite allow`. To find diverged files before regenerating, run
`gtb doctor`.

A plain rule stops the file being **regenerated**. It does not stop the
localised edits that wire a subcommand into its parent, refusing those would
leave the command absent from the built CLI with nothing to say why. Add the
`sealed` attribute (`gtb ignore seal <path>`) to forbid every write; the run
then names what it could not register and still exits 0.

### `regenerate manifest`

| Flag | Default | Description |
|------|---------|-------------|
| `--path, -p` | `.` | Project root. |
| `--dry-run` | `false` | Preview changes without writing. |

The scan rebuilds the command tree and the fields the root's `Tool` literal
carries. With a manifest present, everything else in it is kept as authored,
`release_source.backend` included: the literal has no backend, so the scan
cannot rebuild it and must not drop it. On a from-scratch rebuild (no manifest
on disk) the backend is derived the way an older manifest's is, from the one
forge feature the project enables, else the release source's type, so a
generate, delete-manifest, `regenerate manifest`, `regenerate project` round
trip reproduces the manifest byte for byte. The same rebuild reads `version.go`
back from the go directive in `go.mod`, and `properties.chat.default` from the
defaults bundle under `cmd/<name>/chat/assets/`.

`Use`, `Short` and `Long` are read from a string, or from constants and
variables declared in the same file, joined with `+` or not. A `Use` set to
anything else stops the run. A `Short` or `Long` set to anything else, such as a
function call, logs a warning and the manifest keeps the text it had.

A Go file or directory under `pkg/cmd` that cannot be read or parsed stops the
run before the manifest is written, and the error names it. Without that, the
manifest would lose the command and everything beneath it. The scan leaves out
test files and files whose names start with `.` or `_`, which Go never builds
into the tool. A directory named that way, or `testdata`, is built only when
something imports it. One that cannot be read or parsed stops the run when a
command in the tool registers it or a package beneath it, and is left out with a
warning otherwise.

`regenerate project` puts each command at `pkg/cmd/<parent commands>/<name>`,
and the root's own commands at `pkg/cmd/<name>`, so keep each package there:
`pkg/cmd/serve/api/cmd.go` registers `pkg/cmd/serve/api/status`. A manifest
recording a command anywhere else is one `regenerate project` would break, by
scaffolding a stub where it expects the command, so four cases stop the run
before the manifest is written, and the error names the directories involved:

- a registration from outside the directory that holds the registering
  command, such as `pkg/cmd/serve/api/cmd.go` registering
  `pkg/cmd/lib/status`. The hint gives the directory to move the package to.
- a second registration of a package a command the root reaches already
  registers, such as the root and `pkg/cmd/serve` both registering
  `pkg/cmd/serve/api`, or `pkg/cmd/serve` and `pkg/cmd/serve/api` both
  registering `pkg/cmd/serve/status`. The hint names the registration to keep,
  here `serve`'s, because that is where `regenerate project` puts the package.
  When neither matches, it gives the directory to move the package to for each.
- any other command the root reaches that is not at the directory its name and
  its parents give, such as `pkg/cmd/serve/api` registering
  `pkg/cmd/serve/status`, a command whose `Use` names it apart from its
  directory, or a command in a `_legacy` or `testdata` directory. The hint
  gives the directory to move the package to. When that directory holds
  another command out of place, it says which to move first, or to swap the
  two. When two commands beneath one parent share a name, and so want the same
  directory, it asks for one to be renamed instead.
- a command package under `pkg/cmd` that another file in the module imports but whose
  registration the scan does not follow. The manifest would drop the command.
- a registration of a `NewCmd…` constructor from another package under
  `pkg/cmd` that the scan did not read as a command. That covers a package
  moved without renaming its constructor, a second constructor in a package
  beside its first, and a constructor in `root.go`. The manifest would drop
  the command and everything beneath it.

The scan finds a command's constructor as `NewCmd<Directory>`, such as
`NewCmdStatus` in `pkg/cmd/serve/api/status`, or as a function returning
`*cobra.Command`, in any file but `main.go`, `root.go` and tests. A generated
constructor returns `*setup.Command`, so a package moved to a directory of
another name needs its constructor renamed to match. `regenerate project` also
names the package clause, the `<Name>Options` type, `Run<Name>` and the
`setup.Wrap` feature after the command, and the hint lists those too. A
command whose `Use` names it apart from its directory can instead have its
`Use` set back to the directory's name. A constructor one command registers
twice is recorded once.

The scan follows a registration written as `cmd.AddCommand(pkg.NewCmdX(props))`
or `cmd.Register(...)` on the command the constructor returns, anywhere in the
constructor, including inside an `if`, a loop, a `switch` or a `select`. The
constructor has to return that command as a variable, as `return cmd`, a
generated root's `return rootCmd, p, nil`, or through a helper handed that one
variable, as `return setup.IncludeInMCP(cmd)`. The registration's receiver
has to be that variable or the cobra command it embeds (`cmd.Command`), never a
field such as `s.kid`. A constructor whose return names no variable, or
several, has none of its registrations followed. A parameter counts as one
binding of its name, so a constructor may return the command it is handed, but
not one it shadows in a block. Children passed
as arguments, as in the generated root's `gtbRoot.NewCmdRoot(p, children...)`,
are recorded only when that call builds the command the constructor returns.
The
constructor may be called in the registration, through a dot import of its
package, or assigned to a variable (`k := pkg.NewCmdX(props)` or
`var k = pkg.NewCmdX(props)`) that the constructor assigns nowhere else. Inside a
block it reads only registrations, so a flag or a `return` in a branch is not
recorded as part of the command. A registration inside a branch is recorded
like any other, because the manifest has no way to say a command is registered
only sometimes.

It does not follow a registration in a function literal, a helper function, a
`go` or `defer` statement, a loop over a list of commands, on another command,
or through a variable assigned more than once or through a pointer. When a
command left out of the tree that way is still imported by a non-test file
anywhere in the module (outside `vendor` and directories starting with a dot),
the scan stops rather than drop it, and names the file and the command. A
command nothing imports, or only tests or other left-out commands import, is
dead code and is left out with an orphan warning.

`regenerate project` and `remove` act only on registrations the scan reads the
same way, so a registration the scan follows is never written twice. `remove`
takes out a registration written as its own statement, directly or through a
variable, and stops without changing anything when the parent registers the
command in another form, such as inside an `if`.

The scan reads one command from each file. The manifest records only
commands with a package of their own. A command built in its parent's own
package, such as `cmd.AddCommand(newExtraCmd())` in `pkg/cmd/hook/cmd.go`, or
by a call wrapped around a constructor, such as `shared.Hidden(...)`, is left
out of the manifest without stopping the run, unless the wrapped command has a
package nothing else registers. To have
it recorded, give it its own package at the directory its name gives, with a
`NewCmd<Directory>` constructor.

A command that nothing reachable from the root registers is left out with an
orphan warning.

A loop that one directory's scan sees also stops the run before the manifest is
written, even when nothing else registers it, and the error names every
directory in it. That covers commands in one directory registering each other,
such as `pkg/cmd/ring` and `pkg/cmd/loop`, and a command registering its
parent, such as `pkg/cmd/serve/api` registering `pkg/cmd/serve`. A longer loop,
such as `pkg/cmd/serve/api/v1` registering `pkg/cmd/serve`, stops the run as a
second registration when the root reaches it, naming two of its directories,
and is left out with an orphan warning when it does not.

> Run any subcommand with `--help` for the complete, authoritative flag set.
