---
title: Auto-Update Lifecycle
description: Throttled version checks and atomic binary replacement for seamless CLI updates.
date: 2026-02-17
tags: [components, update, lifecycle, automation]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Auto-Update Lifecycle

GTB includes a robust self-update mechanism that ensures users are always running the latest version of your tool without manual intervention. This system balances user convenience with operational stability.

## The Self-Update Workflow

The update process is typically split into two stages: **Discovery** and **Execution**.

### 1. Discovery (The Throttled Check)

To prevent overwhelming GitHub APIs and slowing down CLI usage, update checks are throttled using a file-based marker system.

```mermaid
graph TD
    Start[Command Execution] --> Check[Should check for updates?]
    Check -- No (Throttled) --> Continue[Run Command]
    Check -- Yes --> API[Query GitHub Releases]
    API --> Compare[Compare Versions]
    Compare -- Latest --> Save[Update 'checked' Marker]
    Compare -- Outdated --> Prompt[Prompt User]
```

- **Markers**: Status files (e.g., `last_checked`) are stored in the tool's config directory.
- **Throttling**: By default, checks occur at most once every 24 hours. Under the `enabled` policy a throttled run still blocks while the binary is older than the version the last check cached (see [the policy table](#background-update-checks-the-forcedupdate-policy)).
- **Command exemptions**: some commands never trigger the check, decided by typed command metadata rather than command names: anything wrapped with the `UpdateCmd`/`InitCmd` feature, and anything stamped with `setup.MarkSkipUpdateCheck` (`version`, `doctor`, `mcp` stamp themselves; a stamped group covers its whole subtree). Cobra's generated `help`/`completion`/`__complete` commands never reach the check at all: they take the root pre-run's [auxiliary fast path](setup/root-command.md#the-auxiliary-fast-path).
- **Two channels, one seam**: the updater reads releases through a `ReleaseChannel` (spec 0203 D4) with two branches. The **forge** branch is the tool's forge provider (GitHub, GitLab, Gitea, Bitbucket, or go/forge's direct source). The **static** branch reads a plain https location and imports no forge: `<base>/latest.json`, the pointer, names the current tag and its manifest; `<base>/<tag>/release.json` lists that release's archives with platform, size and SHA-256, its `checksums.txt`, its signature and the tag before it, so the manifests form a chain a reader can walk with no listing. The pointer is the one object on the channel that ever changes, moved last and by a conditional write, so a reader never sees a release the location does not fully hold; everything under a tag is immutable. Verification is the same code on both branches. On the static channel `update` is also exempt from the root pre-run's unlinked-forge check and missing-config gate, because its updater needs neither and exists to let a broken install pull its own fix (D10). gtb itself is on this channel. The layout is [the static release channel reference](../../reference/static-release-channel.md).
- **An unreachable channel says so**: when no answer comes back from the static channel's host at all (no DNS, no route, a refused connection, a timeout), the error is `static.ErrUnreachable` and its hint tells the user to check their connection and, if it works, to try again later, because the release host may be down. A host that answered is never reported this way: a certificate failure or a server error keeps its own message, and so does a cancelled update.
- **Consent default**: the update prompt defaults to **No**, and an aborted prompt declines rather than updates. A run nobody can answer (no terminal, or CI) never reaches the prompt, because the pre-run check is skipped for it altogether (see [Background update checks](#background-update-checks-the-forcedupdate-policy)). Update such an install with the explicit `update` command.

### 2. Execution (Atomic Installation)

When an update is triggered, the `SelfUpdater` performs an atomic replacement of the running binary. This "bait and switch" approach is technically necessary because most filesystems (particularly Windows, but also many Unix-based systems) prevent writing to or deleting a binary file while it is actively being executed by the operating system.

The installation follows these steps to bypass this limitation:

1.  **Download**: The platform-specific `.tar.gz` asset is downloaded into memory.
2.  **Extract**: The binary is extracted from the archive.
3.  **Temp Buffer**: The new binary is written to a temporary file (e.g., `mytool_`) in the same directory as the current executable.
4.  **Check**: The version Go recorded in the new binary must be the version asked for (see [Version check](#version-check)).
5.  **Swap**: The temporary file is renamed to the target filename (overwriting the old one), and permissions are set.

By writing to a temporary file first and then performing a rename, we ensure that the update is atomic: either it succeeds completely, or the old binary remains untouched.

## Key Components

### `SelfUpdater`
The core engine (`pkg/setup/update.go`) that communicates with GitHub, compares semantic versions, and manages the local filesystem during the update.

### `IsLatestVersion`
A method on `SelfUpdater` that compares the `CurrentVersion` (compiled into the binary via ldflags) against the latest GitHub release. It handles edge cases like future versions and development builds using `pkg/version.CompareVersions` and `IsDevelopment` detection.

### Downgrade guard

Checksum and signature verification authenticate that an artefact is a
genuine release: they say nothing about its **recency**. If the release
source reports a "latest" version *older* than the running binary (a stale
listing, a deleted newest release, or a rollback attack re-serving an old,
validly signed release), the implicit update path (`update` with no
`--version`) **refuses** with a non-zero exit rather than silently
downgrading. The refusal names both versions and hints at the sanctioned
routes:

- `update --version <tag>`: an explicit version is sufficient intent on its
  own; at a terminal it asks first, and unattended it proceeds;
- `update --rollback`: asks first, then pins the older release (see
  [Rollback and pin](#rollback-and-pin));
- `update --force`: overrides the guard on the implicit path.

The guard compares against the running binary version only (no persisted
high-water mark), and does not change development-build (`v0.0.0`)
behaviour, which already requires `--force` for any update. The throttled
background check merely *notifies* that the source reports an older latest;
it never applies a downgrade automatically, and no
update policy prompts or blocks. See
[`0167-self-update-downgrade-guard`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0167-self-update-downgrade-guard).

### Version check

A signature says who built an archive and nothing about which release it belongs to, because archive names carry no
version. So an old, validly signed archive served under a new tag would pass every check above it and downgrade the
tool. Go records the main module's version in the binary from the tag at `HEAD`. The binary is inside the signed
archive, so that version is as authentic as the code. The updater reads it from the extracted file before the rename
and refuses a different one with `ErrVersionMismatch`.

The version asked for comes from the user or from the tag the channel names, never from an unsigned document about
the release. A release fetched by tag whose own tag differs is refused too, on the static channel and on a forge.
A tool that doesn't require signatures can still be served an attacker's own binary with any recorded version. There
the check catches a relabelled genuine release or a publishing mistake, and nothing more.

`update --allow-version-mismatch`, or `update.WithVersionMismatchAllowed` in code, overrides a mismatch and nothing
else. It is separate from `--force`, so a script that already passes `--force` doesn't lose the check. See
[`0220`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0220-update-installs-a-release-only-when-its-binary-is-the-version-asked-for)
and the [behaviour table](../../reference/cli/update.md#version-check).

### Package-managed guard

Before it downloads or reads anything, the updater asks `internal/pkgmanager`
whether a package manager owns the binary it would replace: a Homebrew Caskroom
or Cellar path (after resolving symlinks), or a file `dpkg` or `rpm` records as
installed. If one does, both `Update` and `UpdateFromFile` return
`ErrManagedInstall` with that manager's own upgrade command as the hint, and
`--force` does not override it. The detector is shared so that apt and dnf
packaging can defer to the same answer. The command reference lists what is
recognised: [Package-managed installs](../../reference/cli/update.md#package-managed-installs).

A manager the detector cannot recognise names itself in the environment, with
`GTB_INSTALL_MANAGER` or the tool's own `<PREFIX>_INSTALL_MANAGER`
(`setup.ManagedInstallFromEnv`). The updater checks that before the detector,
and the `update` command checks it before its pin, release-source and prompt
steps, so the refusal comes first. The pre-run check returns before it reads
the pin marker, and `version` asks the release source only under `--check`.
The variables are read with `os.Getenv` rather than through the config store,
so no config layer can set them
([spec 0217](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0217-an-installer-can-tell-a-gtb-tool-its-install-is-managed)).

The pre-run check leaves a package-managed install alone too, as it does one its
environment names. It makes no probe, shows no reminder, does not block under
the `enabled` policy, and does not say that policy was not enforced. The manager
is that install's update channel, and a prompt to run `update`, or a block only
`update` clears, is one the user cannot act on. dpkg and rpm have to be run to
answer, so the check asks only when it is about to warn or probe, and at most
once a run. No probe means no `last_checked` marker, so at a terminal a packaged
install asks on every command the check covers. A run without a
terminal under `enabled` asks as often, unless it is under CI
([spec 0097](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0097-linux-package-signing) D7).

### Rollback and pin

A rollback is a downgrade a person asked for, so it is verified exactly as any update is and confirmed first. Without
a pin it would not last: once the check interval passed, the pre-run check would find the newer release again and
offer it, remind about it, or under the `enabled` policy refuse every command until the user moved forward. So a
successful rollback pins its target, and a pinned tool's pre-run check makes no probe at all. The pin wins over the
author's `enabled` policy, because it records a choice the user has already made. A hard minimum version set by an
author would be a separate feature.

The pin is a marker file, `pinned_version`, beside `last_checked` in the tool's config directory, not a config key.
It is operational state for one installation: it survives `init`, it never shows in a config diff, and it is
owner-only like the other markers. A marker that does not hold a release tag is ignored with a warning, so a corrupt
file cannot wedge the tool.

A config directory inside a git checkout holds no pin. The repository could have shipped one, and a shipped pin would
stop `update` doing anything, so a pin there is ignored and `--pin` and `--rollback` refuse before installing. The
`last_checked` markers are kept as usual. They throttle the update check, its reminder and the warning that the update
policy is not enforced without a terminal. None of those installs anything or changes how an update is verified.

The release before the running one is chosen by version, not by publish order. On the static channel each manifest
names the tag published before it, but a patch to an older line published after a newer release would make that
pointer name the newer release. The updater lists the newest releases and takes the highest version below the running
one. See [`0104-update-channels-rollback`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0104-update-channels-rollback).

## Testability via Abstraction

The update system is designed to be fully testable despite its heavy reliance on the network and filesystem:
- **`ReleaseChannel`**: the seam both branches sit behind; a test injects a forge double (`go/forge/test`) or serves a static channel from an `httptest.Server`.
- **`afero.Fs`**: Used for all filesystem operations, allowing the entire download/extract/swap flow to be verified in-memory.

## Offline Update Path

For air-gapped or restricted environments, the update system supports installing from a local `.tar.gz` archive via `UpdateFromFile`. This path skips both the Discovery and Download stages entirely. The binary is extracted directly from a pre-downloaded archive using the same atomic installation flow.

When a `.sha256` sidecar file exists alongside the archive, `VerifyChecksum` validates the file integrity before extraction. This matches the GoReleaser checksum output format.

See [Configure Self-Updating: Air-Gapped Environments](../../how-to/configure-self-updating.md#air-gapped-offline-environments) for the full workflow.

## Best Practices

- **Explicit Update Command**: Always provide an `update` command (via `setup.Register`) for users who want to force a sync manually.
- **Developer Safeguards**: The updater detects development versions (e.g., `v0.0.0`) and prompts for a `--force` flag to avoid accidental overrides of local builds.


## CLI Implementation & Architecture

## Online Update Process

1. Validates version format (if specified).
2. Downloads the target version from GitHub/GitLab.
3. Checks the binary's recorded version, and replaces the current binary.
4. Updates configuration files in standard locations.
5. Displays release notes for the new version.

## Offline Update (Air-Gapped Environments)

When `--from-file` is provided, the command bypasses all network calls:

```bash
# Standard offline update
mytool update --from-file /path/to/mytool_Linux_x86_64.tar.gz
```

If a `.sha256` sidecar file exists alongside the tarball (e.g., `mytool_Linux_x86_64.tar.gz.sha256`), the checksum is verified before extraction. If no sidecar is present, a warning is logged and installation proceeds, unless `update.require_checksum` is set, when the install is refused. With `update.require_signature` set, the offline path is always refused, because a local archive carries no signature to check.

No VCS client, API token, or network access is required for offline updates.

## Implementation

The update command is implemented in `cmd/update/update.go`. Online updates use `pkg/setup.NewUpdater()` while offline updates use `pkg/setup.NewOfflineUpdater()`.

### Injecting updater factories (testing)

`NewCmdUpdate`, `Update`, and the offline path accept `UpdateConfigOption`s. To substitute the updater in tests (without touching any package-level state) pass a factory option:

```go
cmd := update.NewCmdUpdate(props,
    update.WithUpdater(func(ctx context.Context, p *props.Props, version string, force bool) (update.Updater, error) {
        return myFakeUpdater, nil
    }),
    update.WithOfflineUpdater(func(p *props.Props) update.Updater {
        return myFakeOfflineUpdater
    }),
)
```

Each call site receives its own factory, so concurrent (`t.Parallel`) tests cannot clobber one another.

!!! warning "Deprecated: `ExportNewUpdater` / `ExportNewOfflineUpdater`"
    The package-level vars `ExportNewUpdater` and `ExportNewOfflineUpdater` are **deprecated**. They are mutable global test seams that race under parallel tests. They still work (consulted as the default when no option is given) and are retained for one minor release; migrate to `WithUpdater` / `WithOfflineUpdater`.

### Error handling in `init` subcommands

The `init ai`, `init github`, and `init bitbucket` subcommands use cobra `RunE` and **return** configuration errors rather than calling `logger.Fatalf`. Returning the error routes it through the framework's standard error path (user-facing hints, the configurable `ExitFunc`, and the deferred telemetry flush all apply) instead of terminating the process abruptly and bypassing them.

## Background update checks: the ForcedUpdate policy

On every invocation with a person at a terminal, the root command may run a
throttled update check. Its behaviour is governed by a **three-state policy** so a background
check never silently hijacks an unrelated command:

| Policy | When a newer release is found |
|---|---|
| `disabled` | Log that an update is available and **continue**. No prompt, no block. **Framework default.** |
| `prompt` | Ask "update now?"; **decline** continues with the command, **accept** updates then asks you to re-run. The `gtb` CLI itself uses this. |
| `enabled` | **Block** every command run at a terminal until updated. A declined required update exits **non-zero** (never a masked exit 0). A run with nobody at the terminal is not blocked (see below). |

Under `enabled` the block lasts between checks too. A throttled run judges from the latest version the last check
cached in the `last_checked` marker, with no network call. So until the binary reaches that version, every command
at a terminal asks again and is refused if the update is declined.

**Resolution precedence:** `--ci` / `ci: true` / the `CI=true` environment
variable bypass the check entirely → then the `update.policy` config key → then
the tool author's baseline (`props.Tool.UpdatePolicy`, default `disabled`). The
flag/config key and the `CI=true` environment variable are treated identically,
so a CI run that forgets `--ci` is still recognised.

**Only a person at a terminal is checked.** When stdin is not a terminal (a
service under systemd, a pod, cron, piped input, MCP stdio), nobody can answer,
so the check is skipped altogether under every policy: no probe, no prompt, no
block and no self-update, and stdin is never read
([spec 0208](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0208-an-unattended-run-starts-without-a-person)).
Under `enabled` such a run logs one warning that the policy was not enforced, so
whoever set it can see why, unless the install is
[package-managed](#package-managed-guard). Keep a service current by redeploying it, or by
running `update` from the deployment. The out-of-date reminder is suppressed
too, as under CI. A service whose stdin is a terminal (`tty: true`,
`docker run -t`) is treated as attended; pass `--ci` there.

```yaml
update:
  policy: prompt        # disabled | prompt | enabled   (empty = tool baseline)
  check_interval: 24h   # any Go duration; 0 = check every invocation
```

A tool author sets the baselines on the `Tool`:

```go
props.Tool{
    // ...
    UpdatePolicy:        props.UpdatePolicyPrompt,
    UpdateCheckInterval: 7 * 24 * time.Hour, // optional; zero = framework default (24h)
}
```

**Check-interval precedence:** a valid `update.check_interval` config value
(where `0`/`0s` means "check every run") → the `props.Tool.UpdateCheckInterval`
baseline (if positive) → the framework default (24h). A zero-value baseline is
treated as "unset" and falls through to 24h, so an "every run" cadence is only
reachable via runtime config, never as a compiled-in baseline.

**Persistent out-of-date reminder.** The latest version discovered by a check is
cached in the `last_checked` marker's body (its modtime still drives the
`check_interval` throttle. One file, two jobs). While the running binary is
behind that cached version, a single `WARN` is emitted on **every** invocation
(even when the network check is throttled), so a user who declined, or who runs
a `disabled`-policy tool, keeps being reminded to upgrade. `--ci` / `ci: true`
/ `CI=true` suppress it, for full flag/environment parity with the check itself.

**Failed updates exit non-zero.** A successful update that needs a restart exits
0 and asks you to re-run; a *failed* update (e.g. no release asset for the
platform) propagates a non-zero exit rather than masking the failure as success.

See [`0087-forced-update-feature`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0087-forced-update-feature).
