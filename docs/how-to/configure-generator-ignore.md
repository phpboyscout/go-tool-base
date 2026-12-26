---
title: Configure Generator Ignore Rules
description: How to use .gtb/ignore to prevent the generator from overwriting customised files during regeneration.
date: 2026-03-31
tags: [how-to, generator, ignore, regeneration]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Configure Generator Ignore Rules

When you run `regenerate`, the GTB generator walks every file it owns: the skeleton assets (CI workflows, build configs, `.goreleaser.yaml`, docs) *and* each command's generated `cmd.go`, `init.go` and `main_test.go`, and either writes or prompts to overwrite each one. If you've heavily customised certain files, you'll be prompted to decline overwrites every time.

The `.gtb/ignore` file lets you permanently mark files as "hands off". The generator will skip them without prompting.

**A rule stops the generator *regenerating* a file, not touching it.** Those are
different things, and the difference matters. See
[Two kinds of write](#two-kinds-of-write-regenerate-versus-wiring) below.

If the file is there but can't be read, `gtb` stops with an error and changes nothing, because it can't tell which files are yours.

A fresh `generate project` scaffold already ships a commented, inert `.gtb/ignore` (a header explaining the syntax and nothing else), so the mechanism is discoverable in every new project.

---

## Quickest path: the `gtb ignore` command

Rather than editing the file by hand, use the `gtb ignore` command group, which manages `.gtb/ignore` for you:

```bash
gtb ignore add justfile              # append a rule (idempotent; creates the file with a header)
gtb ignore add '.github/workflows/**'  # quote globs so your shell does not expand them
gtb ignore seal pkg/cmd/x/cmd.go     # stronger: forbid every write, wiring included
gtb ignore unseal pkg/cmd/x/cmd.go   # back to a plain ignore
gtb ignore check justfile            # managed, ignored or sealed? and which rule decides?
gtb ignore list                      # resolve rules against the manifest's tracked files
gtb ignore remove justfile           # drop the literal rule line
```

Notes:

- These verbs are **pure file edits**: unlike `gtb template`, they do **not** regenerate. The rule takes effect on the next `gtb regenerate`.
- `add` is idempotent: re-adding a present pattern is a reported no-op and never duplicates a line; existing comments and ordering are preserved.
- `remove` matches the **literal rule line**, not any path the glob happens to match, so `remove justfile` never touches an overlapping `*.yml`.
- `check` names the **winning** rule under last-match-wins evaluation, including a `!` negation that re-includes a file: answering "why is this file still being overwritten?".
- `--dry-run` on `add`/`remove` prints the resulting file without writing it.

The rest of this guide describes the file format the command manages, for when you prefer to edit it by hand.

---

## Two kinds of write: regenerate versus wiring

The generator does two quite different things to a generated file.

**Regenerating** rewrites it from source: the generator authors the whole
content and whatever was there is gone. That is what an ignore rule refuses, and
refusing costs nothing. The file simply stays as it is.

**Wiring** is a small, surgical edit that leaves everything around it intact:
registering a subcommand in its parent's `cmd.go`, or injecting a hook stub into
`main.go`. A plain rule does **not** refuse these, because the cost of refusing
lands on your program rather than on the file:

- an unregistered subcommand still **compiles**: it is simply **absent from
  your CLI**, with nothing to tell you why;
- a missing hook stub leaves `cmd.go` calling a function that does not exist,
  which is a compile error.

A stub is only added when another file in the folder calls the function and none
declares it. So you can move `Run<Name>` to a file of its own, and the generator
won't add a second one to `main.go`.

So a hand-tuned `cmd.go` with an ignore rule keeps your edits *and* keeps
picking up new subcommands. That is almost always what you want.

The same carve-out covers **creating** a command's `main.go`. If you delete one
that a plain rule covers, the generator writes it back when another file in the
folder calls a function it defined, because refusing would leave a package that
does not compile. It holds only the functions that are missing. When nothing
calls into it, as with a hand-written `cmd.go`, it stays gone. Use `sealed` when
you mean it should stay gone whatever calls it.

### Keeping `go.mod` to yourself

A rule on `go.mod` means gtb never raises the framework's version there. When the
version falls below what gtb needs, gtb refuses to write the project's Go files or
its MCP settings, and prints the `go get` command that updates it. See
[the framework version check](../reference/cli/regenerate.md#the-framework-version-check).

### Protect a whole command

`gtb generate command protect <path>` adds the plain rule `pkg/cmd/<path>/*`,
which covers the files in that command's folder and not its subcommands. New
subcommands are still wired in. `unprotect` removes the line. Both only edit this
file, so writing the rule by hand does the same.

A verb that changes one command's `cmd.go` (`generate command`,
`generate add-flag`, `annotate`, `enable mcp`, `disable mcp`) is refused while any
rule covers that file, and changes nothing.

`gtb remove command` is refused while a rule covers any file in the command's folder
or its subcommands' folders. `--force` deletes files under a plain rule, and never a
sealed one.

### Files with their own rule

Most files have a recorded hash, so the generator can tell an edited one from
its own and asks before replacing it. These are different:

| Files | What a run does | To change that |
|---|---|---|
| The root command, `cmd/<name>/main.go`, `internal/version/version.go`, `pkg/cmd/root/generate.go`, the adapter files beside the entry point, the chat defaults, the signing files | rewrites them from the manifest, and says so when one held something else. A feature's Go file without the `// Code generated by gtb. DO NOT EDIT.` header is yours, so it is kept and named | add a rule |
| `README.md`, `docs/index.md`, `justfile`, a command's `assets/`, the external-command adapter | creates them when missing, then never writes them | nothing to do, they are yours |
| A command's or package's docs page | creates it when missing, then leaves it alone. `--update-docs` and `gtb generate docs` rewrite it | add a rule |
| The commands and packages index pages, and the navigation in `mkdocs.yml` | edits only its own part | add a rule, plain or `sealed` |
| `go.mod`, and the release-config edits a signing command makes | edits only its own lines | add a rule, plain or `sealed` |
| Trust keys, plugin keys, partner keys and the plugin revocation list | writes only the file you hand to a command such as `gtb enable plugins --public-key`, and a plain rule doesn't stop that | add a `sealed` rule, which stops the command before it writes anything |

A rule also stops the generator **deleting** a file it no longer needs, such as
an adapter for a feature you turned off. Without a rule, a skeleton file is
deleted only while it is still as the generator wrote it.

The generator writes and deletes nothing through a symbolic link inside the project,
whether the link is the file or a folder it is in. The run names the path. Replace the
link with a real file or folder, or add a rule for the path so the generator leaves it
alone.

### When you really do mean "never touch this"

Add the `sealed` attribute:

```bash
gtb ignore seal pkg/cmd/deploy/cmd.go
```

which writes:

```
pkg/cmd/deploy/cmd.go sealed
```

A sealed path is never rendered, never wired, never created and never deleted.
Sealing implies ignoring, so one rule is enough.

That includes `pkg/cmd/root/cmd.go`, the file a project most often has to
edit by hand (a `BootstrapPolicy` the manifest cannot express, say). It
carries no hash, so it cannot conflict, but a rule still outranks the write:
sealed, it is left byte for byte and the run counts it as sealed; with a
plain rule, its wholesale render is skipped while new commands are still
wired into it, and `gtb ignore list` knows the rule is live rather than stale
([#32](https://gitlab.com/phpboyscout/go-tool-base/-/issues/32)).

Sealing `go.mod` or `go.sum` also stops `go get` and `go mod tidy`, which gtb
otherwise runs even under a plain rule. The run says which command to run by hand.

When a sealed file would have been wired, the run says so and names what it
could not register, then exits 0, you asked for this:

```
WARN sealed, not wired path=pkg/cmd/deploy/cmd.go skipped="registering subcommand push"
WARN sealed file is out of step with the manifest path=pkg/cmd/deploy/cmd.go
     detail="subcommand 'push' in the manifest but cannot be registered in a sealed file — it will be missing from the CLI"
```

Expect to wire it yourself. `gtb ignore unseal <path>` drops back to a plain
ignore (the path stays ignored, use `gtb ignore remove` to hand it back to the
generator entirely).

`-sealed` carves an exception out of a broader rule:

```
docs/**            sealed
docs/index.md      -sealed   # ignored, but the generator may still wire it
```

!!! warning "Sealed rules need gtb v0.37.0 or newer"

    An older gtb does not understand the attribute. It reads
    `pkg/cmd/deploy/cmd.go sealed` as a single pattern containing a space,
    matches nothing, and therefore **regenerates a path you sealed**, silently.
    If your project pins gtb, check the pin before relying on a seal.

---

## Step 1: Create the Ignore File

The scaffold ships one already. To create it manually elsewhere, add `.gtb/ignore` in your project's `.gtb/` directory (alongside `manifest.yaml`), or just run `gtb ignore add <pattern>`, which creates it with a header:

```bash
touch .gtb/ignore
```

## Step 2: Add Patterns

The syntax is gitignore-like. Add one pattern per line:

```
# Ignore my custom CI workflows
.github/workflows/**

# But keep the release workflow managed by the generator
!.github/workflows/release.yml

# Ignore my custom build config
justfile

# Ignore Docker files
Dockerfile
docker-compose.yml
```

### Pattern Types

| Pattern | What it matches |
|---------|----------------|
| `justfile` | A file or folder of that name, at any depth |
| `docs/` | A folder of that name and everything in it, at any depth |
| `/docs` | The same, only at the top of the project |
| `pkg/cmd/deploy/` | That folder and everything in it, its subfolders included |
| `pkg/cmd/deploy/*` | The files in that folder, and not its subfolders |
| `*.yml` | All `.yml` files in any directory |
| `.github/**` | Everything under `.github/` |
| `**/testdata/` | A `testdata` folder at any depth, and everything in it |
| `.github/workflows/test.yml` | Exact path only |
| `!pattern` | Re-includes a file excluded by an earlier pattern |
| `pattern sealed` | Forbids **every** generator write, wiring included |
| `pattern -sealed` | Ignored, but wiring is allowed again (undoes a broader `sealed`) |
| `# comment` | Ignored (comment line) |

`gtb ignore add` and `gtb ignore seal` say so when a pattern matches no file gtb has
written in the project, which usually means a typing mistake.

Patterns are evaluated top-to-bottom. Later patterns override earlier ones. This is how negation works.

## Step 3: Regenerate

Run `regenerate` as normal:

```bash
gtb regenerate project
```

Ignored files are skipped without a conflict warning. The run reports a count
at the end, and names each one at debug level:

```
INFO 2 files ignored
DEBU ignored (covered by .gtb/ignore) path=justfile
DEBU ignored (covered by .gtb/ignore) path=.github/workflows/test.yml
```

## What happens to a diverged file you have *not* ignored

Declining an overwrite keeps that one file and the run carries on. It does not
abort, and later commands still regenerate. Whatever is kept is named in a
summary at the end, with the rule that would make the decision permanent:

```
INFO 1 file kept
WARN kept your version path=pkg/cmd/deploy/cmd.go reason="declined at the prompt" remedy="gtb ignore add pkg/cmd/deploy/cmd.go"
```

A kept file keeps the hash the manifest already had, so it conflicts again next
time. That is the prompt still doing its job. Adding the rule is what stops the
question being asked.

If keeping a parent command's `cmd.go` would leave one of its subcommands
unregistered, the summary names the subcommand rather than leaving you to find
out from a build failure.

To see which files will conflict before you regenerate, run `gtb doctor`, its
generator-coverage check reports every tracked file that has diverged and is not
covered by a rule, command files included.

## How Hashing Works

Ignored files stay **tracked** in the manifest, and their recorded hash is
**frozen** at whatever it was when the rule was added. The generator does not
refresh it from disk while the rule is in place.

That is deliberate, and it changed in gtb v0.37.0. Previously the hash tracked
the file on disk, which made this sequence destroy work silently:

```bash
# edit a generated file, then:
gtb ignore add pkg/cmd/deploy/cmd.go
gtb regenerate project          # hash refreshed to match your edit
gtb ignore remove pkg/cmd/deploy/cmd.go
gtb regenerate project          # looks unmodified -> overwritten, no prompt
```

Freezing the hash means un-ignoring raises a conflict and asks you, which is the
safe outcome. The trade is that while a rule is in place the manifest's hash no
longer reflects what is on disk, it reflects the last content the generator
itself wrote.

One consequence worth knowing: a file ignored before it was ever tracked has no
recorded hash at all. There is no baseline to compare against, so the first
regenerate after you un-ignore it will write it. Copy anything you want to keep
before removing such a rule.

## Common Patterns

### Protect All CI, Keep Release Managed

```
.github/workflows/**
!.github/workflows/release.yml
```

### Protect Build Configuration

```
justfile
Makefile
Dockerfile
docker-compose.yml
```

### Protect Everything Except Go Code

```
*.yml
*.yaml
*.json
!go.mod
```

## Targeted `enable` / `disable` commands honour it too

`.gtb/ignore` is not just a `regenerate project` concern. The targeted commands
that write a framework-structural asset, currently `gtb enable signing` and
`gtb disable signing`, which touch `.goreleaser.yaml`, also load these rules
and will **never** write an ignored path, even though they run the generator
with an "allow" overwrite mode. When `.goreleaser.yaml` is ignored (or otherwise
unsafe to edit), enable signing leaves it byte-for-byte untouched and instead
prints the exact top-level `signs:` block for you to paste, while still
scaffolding `internal/trustkeys`, wiring the root command, and updating the
manifest. They follow the hashing rule above as well: the recorded hash of
`.goreleaser.yaml` stays frozen, and when they do edit a file you've changed, your
changes don't become the new baseline, so the next regenerate still asks before
overwriting it. See [How-to: secure releases](secure-releases.md#customised-goreleaseryaml-and-gtbignore).

The signing posture itself is different, because it lives in the files these
commands write. A change to the signing settings stops before writing
anything, and names the file, when it would rewrite a file a rule covers:
`pkg/cmd/root/cmd.go`, whose `Signing:` block carries the trust keys and the
enforcement baseline, a `pkg/cmd/root/signing.go` an older gtb generated, which
every route now removes, or, when signing is turned on, the trust keys file
`internal/trustkeys/trustkeys.go`. That holds for
`gtb enable signing` and `gtb disable signing`, for `gtb set` and `gtb unset`
on a `signing.*` key, and for `gtb wizard`. Carrying on would record a posture
the built tool does not have. Remove the rule and run the command again.

A change those files do not render goes ahead: disabling signing that is
already off, a setting recorded while signing is off (other than
`signing.require_checksum`, which the root carries either way), or one such as
`signing.backend` that only the release pipeline reads. A change outside the
signing block can stop too. While signing is on, the root's trust keys need the module path, so the first
`module_path` or release source that gives a signed project one stops under a
rule on the root, with whichever command set it. A `gtb wizard` revisit
keeps the rotation overlap and a `both` key source it does not ask about, so
revisiting to change something else leaves the signing files as they are.

`gtb regenerate project` keeps those files when a rule covers them, because
that is what the rule asks for. A kept root that would ship a weaker signing
posture than the manifest records is the exception: with signing on, any
command that writes the project refuses before writing anything. Weaker means
a required signature or cross-check the root's `Signing:` block leaves off, or
a key source or external key email that differs. The root is read as Go, so
`props.BoolPtr(false)`, or the field named only in a comment, counts as off.
The error names each field and the value to set by hand:

```text
a root a .gtb/ignore rule keeps would ship a weaker signing posture than the manifest asks for: pkg/cmd/root/cmd.go needs RequireSignature: props.BoolPtr(true)
```

Set those fields in the kept root, or remove the rule, and run the command
again. Disabling signing is never refused this way.

Any other difference, such as a kept root that still carries the trust keys
after signing is turned off, or lacks a required checksum, or a kept old
`signing.go`, warns and names the file instead:

```text
WARN a .gtb/ignore rule keeps this file without the manifest's signing settings, so the built tool does not have them path=pkg/cmd/root/cmd.go remedy="gtb ignore remove pkg/cmd/root/cmd.go"
```

A link file such as `cmd/<name>/mcp.go` or `keychain.go` is the switch for its
feature. When a rule keeps one that the manifest says should be gone, or keeps
one away that it says should be there, the run warns that the feature stays as
the file has it.

## The Generated Index Pages

The CLI commands index, `docs/reference/cli/index.md` (Diátaxis layout) or
`docs/commands/index.md` (flat layout), is regenerated on every `generate
command` / `generate add-flag` run so the command table stays current. It is
handled specially so hand-added prose is never silently discarded:

- The generated table is delimited by marker comments:

  ```markdown
  <!-- gtb:commands:start -->
  | Command | Description |
  | :--- | :--- |
  | [deploy](deploy.md) | Deploy the app |
  <!-- gtb:commands:end -->
  ```

  Only the region **between** the markers is rewritten. Any prose you add before
  or after them is preserved. Each marker must sit on a line of its own, and
  markers inside a code fence don't count, so a page can quote them in an
  example like the one above. Scaffolded projects ship the index with an empty
  marker pair already in place. `regenerate project` leaves an index holding its
  markers as it stands rather than comparing it with the scaffold, so the prose
  around them never raises a conflict there either.

- If the on-disk index has **diverged** from its generated form (the markers were
  removed and hand-written prose is present), the generator leaves it untouched
  and logs a warning rather than clobbering it. Re-add the markers to resume
  automatic table updates.

- Listing the index in `.gtb/ignore` also protects it: the generator then skips
  it entirely, exactly like any other ignored file:

  ```
  docs/reference/cli/index.md
  ```

The packages index, `docs/explanation/components/index.md` (Diátaxis layout) or
`docs/packages/index.md` (flat layout), works the same way. `gtb generate docs
--package` updates it, and its markers are `gtb:packages:start` and
`gtb:packages:end`. An index from an earlier gtb gains the markers on the next
update: in place of the whole page when it holds only the generated table, or in
place of the line `_Component pages are generated by ..._` when that is still
there.

## Notes

- A pattern may contain spaces. Trailing words are only read as attributes when
  **every** one of them is a known attribute (`sealed`, `-sealed`), so a rule
  like `my file.yaml` still matches that path. An unrecognised trailing word
  makes the whole line the pattern, `gtb ignore check` will show it matching
  nothing.
- The `--force` flag does **not** override ignore rules. Ignored files stay ignored regardless, a command's `main.go` included.
- A rule also covers a file that does not exist yet, so the generator does not create it. A command's `main.go` under a plain rule is the one exception, described above.
- A rule stops a deletion as well. When you turn a command's initialiser off, an `init.go` that a rule covers stays, and so does one you have edited or written yourself.
- The ignore check takes precedence over the overwrite mode: an ignored path is never written, even under `--overwrite allow` or `enable signing`'s "allow" overwrite.
- Rules cover command files as well as skeleton files: `pkg/cmd/deploy/cmd.go` is
  a valid pattern, and `gtb ignore check`, `gtb ignore list`, `gtb doctor` and
  `regenerate` all resolve it the same way.
- Missing `.gtb/ignore` is valid: the generator behaves exactly as before (no files ignored).
- Blank lines and lines starting with `#` are ignored.
- Patterns without a `/` match by filename (basename) in any directory.
- Patterns with a `/` match against the full relative path.

---

## Related Documentation

- [Generator Package](../explanation/components/cli/generator.md): full generator architecture and ignore file format
- [Generator Ignore File Spec](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0048-generator-ignore-file): design specification
