---
title: Setup Package
description: Tool initialization and self-updating capabilities, including GitHub auth and SSH key setup.
date: 2026-02-16
tags: [components, setup, initialization, bootstrapping]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---
# Setup Package

The setup package provides comprehensive functionality for tool initialization and self-updating capabilities within the GTB framework. This package enables CLI applications to bootstrap their configuration, manage SSH keys, authenticate with GitHub and GitLab, and maintain themselves through automated updates from pluggable release providers.

## Overview

The setup package implements three core functionalities:

**Tool Initialization**
: Automated creation and configuration of default settings, GitHub authentication, and SSH key management for new tool installations.

**Self-Update System**
: Complete binary update mechanism that downloads, validates, and installs new versions from pluggable release providers (GitHub, GitLab, Bitbucket, Gitea, Codeberg, Direct HTTP, or custom) with proper configuration migration.

**Version Management**
: Semantic version comparison utilities and development version detection for proper update handling.

**Command Middleware**
: A functional chain pattern for injecting cross-cutting concerns (auth, timing, recovery) into CLI commands.

## Quick Start

Initialize a new tool configuration:

```go
package main

import (
    "os"

    "gitlab.com/phpboyscout/go-tool-base/pkg/logger"
    "gitlab.com/phpboyscout/go-tool-base/pkg/setup"
    "gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func main() {
    // Create props with tool information
    props := &props.Props{
        Tool: props.Tool{
            Name: "mytool",
        },
        Logger: logger.NewCharm(os.Stdout,
            logger.WithTimestamp(),
            logger.WithLevel(logger.InfoLevel),
        ),
    }

    // Get default configuration directory
    configDir := setup.ConfigDir(props.Tool)

    // Initialize configuration (interactive setup)
    configFile, err := setup.Initialise(ctx, props, setup.InitOptions{Dir: configDir})
    if err != nil {
        props.Logger.Error("Failed to initialize", "error", err)
        return
    }

    props.Logger.Info("Configuration initialized", "file", configFile)
}
```

## Setup & Initialization

The Setup component is designed to be modular and extensible. While it handles core tasks like creating the configuration directory and file, it delegates specific configuration tasks to **Initialisers**.

### The Initialise Function

The entry point for bootstrapping a tool is the `Initialise` function:

```go
func Initialise(ctx context.Context, props *props.Props, opts InitOptions) (string, error)
```

**InitOptions:**

- `Dir` - Target directory for configuration file creation
- `Clean` - Force overwrite existing configuration (true) or merge (false)
- `Initialisers` - Additional `Initialiser` implementations to run
- `Interactive` - Overrides terminal detection for the credential wizards
  (`*bool`; when `nil`, interactivity is detected from stdin). Non-interactive
  runs skip the credential wizards and write only the base configuration,
  which is how the `--skip-*` flags take effect (the wizard providers return
  `nil` when their flag is set), not via deleted `InitOptions` fields.

**Process Flow:**

1.  **Directory Creation**: Creates the target directory (0755); the config file itself is written `0600`, since it may hold credentials.
2.  **Template Materialisation**: Loads the init template (`assets/init/config.yaml` merged across every registered asset bundle) and writes it to the config file (existing values are merged over the template unless `Clean=true`), so there is a document to edit in place.
3.  **Registration**: Discovers registered Initialisers (including built-ins like GitHub and AI).
4.  **Execution**: Opens a `setup.Editor` over the config file and runs each Initialiser that reports it is not yet configured. Each writes its keys through the Editor's transactional `Apply`, which edits the target document **in place** (comments survive and only the named keys change) so values land in the file as they happen. There is no separate final merge-and-write step.

### Initialisers

To keep the setup process modular, GTB uses the **Initialiser Pattern**.

*   **Conceptual Overview**: For a high-level understanding of the pattern, see [Initialisers Concept Documentation](initialisers.md).
*   **Technical Reference**: For implementation details and built-in initialisers, see [Initialisers Technical Reference](initialisers.md).

## Self-Update System

The `SelfUpdater` struct provides comprehensive binary update capabilities:


> [!NOTE]
> See [pkg.go.dev/gitlab.com/phpboyscout/go-tool-base/pkg/setup](https://pkg.go.dev/gitlab.com/phpboyscout/go-tool-base/pkg/setup) for the full API definition.


**Factory Function:**
```go
func NewUpdater(ctx context.Context, props *props.Props, version string, force bool) (*SelfUpdater, error)
```

**Key Methods:**

#### Version Checking
```go
func (s *SelfUpdater) IsLatestVersion() (bool, string, error)
```

Compares current version against latest release from the configured provider:

- Returns `(true, message, nil)` if already latest or development version
- Returns `(false, message, nil)` if update available with descriptive message
- Handles development versions (v0.0.0) requiring --force flag

#### Binary Update
```go
func (s *SelfUpdater) Update() (string, error)
```

Downloads and installs the target version:

1. Detects current executable path via `os.Executable()`
2. Handles multiple installation detection with user selection
3. Downloads appropriate platform-specific release asset (.tar.gz)
4. Extracts the binary in bounded chunks, aborting if the cumulative
   decompressed size exceeds 1 GiB. A gzip bomb cannot expand without limit
   even when checksum/signature enforcement is off
5. Sets the temporary file to `0o755` **before** the rename, so the installed
   binary is never observable in an intermediate execute-only state
6. Atomically replaces the current binary via the temporary file
7. Updates last-checked timestamps

#### Offline Update (Air-Gapped Environments)

For environments without network access, `UpdateFromFile` installs a binary from a local `.tar.gz` release archive:

```go
updater := setup.NewOfflineUpdater(props.Tool, props.Logger, props.FS,
    setup.WithVerificationFrom(props.Config.View()))
targetPath, err := updater.UpdateFromFile(ctx, "/path/to/tool_Linux_x86_64.tar.gz")
```

If a `.sha256` sidecar file exists alongside the tarball (e.g., `tool_Linux_x86_64.tar.gz.sha256`), the checksum is verified automatically before extraction. If no sidecar is present, a warning is logged and installation proceeds, unless checksums are required.

The offline updater is built without `Props`, so it reads `update.require_checksum` and `update.require_signature` only through `setup.WithVerificationFrom`. Without that option it applies the tool author's `Signing.RequireChecksum` baseline and nothing else. The `update` command always passes it.

**CLI usage:**
```bash
# Standard offline update
mytool update --from-file /path/to/mytool_Linux_x86_64.tar.gz

# With sidecar checksum (auto-detected)
mytool update --from-file /path/to/mytool_Linux_x86_64.tar.gz
# expects: mytool_Linux_x86_64.tar.gz.sha256 alongside the tarball
```

The `--from-file` flag is mutually exclusive with `--version`. No VCS client or network access is required.

**Checksum verification:**
```go
err := setup.VerifyChecksum(fs, "/path/to/file.tar.gz.sha256", fileData)
```

`VerifyChecksum` accepts the standard `sha256sum` sidecar format (`<hex-hash>  <filename>`) and GoReleaser checksums.txt entries.

#### Remote Checksum Verification (Phase 1)

Remote updates via `Update()` automatically verify the downloaded binary against the release's `checksums.txt` manifest before extraction. GoReleaser produces this file by default on every release, so no `.goreleaser.yaml` change is required.

**How it works:**

1. After downloading the target binary, `Update()` looks for a `checksums.txt` asset in the same release.
2. The manifest is downloaded (capped at `setup.DefaultMaxChecksumsSize`, 1 MiB) and parsed line-by-line. A single malformed line rejects the whole manifest (`ErrChecksumManifestMalformed`), and a filename listed **more than once** rejects it too (`ErrChecksumManifestDuplicate`). A duplicate is never silently resolved last-wins, since that would let a tampered manifest shadow the genuine hash with an attacker-chosen one.
3. The binary's SHA-256 is compared against the manifest entry in constant time.
4. A mismatch aborts the update; a match logs `"checksum verified"` at INFO and proceeds to extraction.

**Fail-open by default, fail-closed by opt-in:**

The library defaults to fail-open: a release without `checksums.txt` logs a warning and proceeds, preserving backward compatibility with legacy releases. A redirect the [static release channel](../../../reference/static-release-channel.md) refuses to follow is the exception: it stops the update either way. Tool authors who want fail-closed verification from day one set:

```go
func main() {
    setup.DefaultRequireChecksum = true  // refuse unverified updates
    // ...
}
```

End users can override at runtime via config:

```yaml
update:
  require_checksum: true
  checksum_asset_name: ""    # override default "checksums.txt" if needed
```

Or via env var (respects the tool's env prefix): `MYTOOL_UPDATE_REQUIRE_CHECKSUM=true`.

**Non-standard asset layouts:**

Providers that don't publish `checksums.txt` as a release asset (notably the Direct HTTP provider and Bitbucket Downloads) opt in to the optional `release.ChecksumProvider` interface, retrieving the manifest via an alternate path (a URL template for Direct, an exact-name lookup in the downloads list for Bitbucket). The `Update()` flow prefers this interface when implemented and falls back to the asset-list scan otherwise.

See [Secure Releases How-To](../../../how-to/secure-releases.md) for the full setup and config story.

#### Signature Verification (Phase 2)

Phase 1 proves a download matches its manifest, but not that the manifest itself is authentic. Phase 2 adds OpenPGP signature verification of `checksums.txt` against a trust set whose anchor is diffused away from the VCS: an embedded key cross-checked against a Web Key Directory key. The verification primitives (`TrustSet`, the `KeyResolver` chain, `BuildKeyResolver`, now live in the standalone [`gitlab.com/phpboyscout/go/signing-openpgp/verify`](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-openpgp/verify) module, key rotation in [`gitlab.com/phpboyscout/go/signing-trust`](https://pkg.go.dev/gitlab.com/phpboyscout/go/signing-trust), and the `DefaultRequireSignature` family on `gitlab.com/phpboyscout/go/signing/verify`; `SelfUpdater` consumes them, injecting an `*slog.Logger` and a hardened `*http.Client`. (`DefaultRequireChecksum` for Phase 1 stays in `pkg/setup`.) See [Signature Verification: Trust Anchors & Key Resolvers](signature-verification.md) for the minimum-strength policy and the pluggable `KeyResolver` chain (embedded, WKD, composite).

#### Release Information
```go
func (s *SelfUpdater) GetReleaseNotes(from string, to string) (string, error)
func (s *SelfUpdater) GetLatestVersionString() (string, error)
func (s *SelfUpdater) GetLatestRelease() (release.Release, error)
```

## Version Management

Version comparison and formatting utilities live in `pkg/version`, not in
`pkg/setup`. The self-updater uses them internally:

```go
import ver "gitlab.com/phpboyscout/go-tool-base/pkg/version"

// Compare two version strings — returns -1, 0, or 1
result := ver.CompareVersions("v1.2.3", "v1.3.0") // -1 (upgrade available)

// Normalise v prefix
ver.FormatVersionString("1.2.3", true)   // "v1.2.3"
ver.FormatVersionString("v1.2.3", false) // "1.2.3"
```

See the [Version component documentation](../version.md) for the full API.

## Command Middleware

The Setup package provides a comprehensive middleware system for wrapping CLI commands with cross-cutting concerns.

*   **Conceptual Overview**: For a high-level understanding of how middleware works in GTB, see [Command Middleware Concept Documentation](middleware.md).
*   **Technical Reference**: For the full API and built-in middleware details, see [Command Middleware Technical Reference](middleware.md).

### Core Features
- **Functional Chain Pattern**: Middleware "wraps" the execution, allowing for logic before and after the command runs.
- **Global & Feature Scopes**: Register middleware globally for all commands, or specifically for a feature.
- **Built-ins**: Includes `WithTiming`, `WithRecovery` (panic protection), and `WithTelemetry`.
- **Thread-Safe Registry**: Secure registration during initialization with a "sealing" mechanism to prevent runtime modifications.
- **Composed `Command` type**: Since v0.5, command constructors return `*setup.Command` (`{*cobra.Command, Feature props.FeatureID}`). Parents attach children via `cmd.Register(child...)`, which wraps each child's `RunE` exactly once with global and feature-specific middleware: no separate middleware-wiring call required. (The former `AddCommandWithMiddleware` helper was removed in v0.20.)

## Configuration Management

#### Directory Utilities
```go
func ConfigDir(tool props.Tool) string
```

Returns the tool's user directory, in the style it declares in `props.Tool.Config.Dir`:

| `Config.Dir` | Directory |
|---|---|
| empty, or `props.ConfigDirHome` | `~/.<tool>` |
| `props.ConfigDirXDG` | `$XDG_CONFIG_HOME/<tool>`, or `~/.config/<tool>` when the variable is unset, empty or relative |

- `<tool>` is the lower-cased tool name, and both styles are the same on every platform.
- The config file, the update-check and pin state, the trusted projects, the applied key rotation record and every
  `--dir` default follow it. `/etc/<tool>` does not.
- It only computes the path. Whatever writes under it creates it, so `--help` never leaves a directory behind.
- It is empty when the directory can't be resolved. Skip the read or write then, since joining a filename onto it
  would name a file in the working directory.
- A tool that changes style after release moves its users' files itself: the framework does not migrate
  `~/.<tool>` or warn that one was left behind. An applied key rotation left behind is forgotten, so a release key
  revoked before the change is trusted again until a release carries a rotation manifest.
- Trusted projects, a pin and an applied key rotation are neither kept nor read in a directory inside a git checkout.
  With `props.ConfigDirXDG`, that includes a `~/.config` that is itself a git repository. A release key revoked by a
  rotation is trusted again there on the next update whose release carries no rotation manifest, and both `update` and
  `doctor` warn.

#### SSH Key Management
```go
func ConfigureSSHKey(ctx context.Context, profile Profile, p *props.Props, cfg config.Reader, opts ...ConfigureSSHKeyOption) (SSHKeySelection, error)
```

Interactive SSH key configuration:

1. Scans `~/.ssh/` directory for existing keys
2. Validates key types (RSA, Ed25519, ECDSA, DSA)
3. Offers key generation options if none found
4. Prompts user for key selection via charmbracelet/huh
5. For a generated key, stores its passphrase in the OS keychain when the person agrees, or relies on ssh-agent, or declines when neither could open it
6. Returns the key type, path and any keychain reference for configuration

## Integration Patterns

### CLI Command Integration

The setup package integrates seamlessly with the GTB command composition pattern (`*setup.Command` returned from each constructor):

```go
// In cmd/init/init.go
func NewCmdInit(p *props.Props) *setup.Command {
    return setup.Wrap("init", &cobra.Command{
        Use:   "init",
        Short: "Initialize tool configuration",
        RunE: func(cmd *cobra.Command, args []string) error {
            dir, _ := cmd.Flags().GetString("dir")
            clean, _ := cmd.Flags().GetBool("clean")

            if dir == "" {
                dir = setup.ConfigDir(p.Tool)
            }

            configFile, err := setup.Initialise(p, setup.InitOptions{
                Dir: dir,
                Clean: clean,
            })
            if err != nil {
                return err
            }

            p.Logger.Info("Configuration created", "file", configFile)
            return nil
        },
    })
}
```

### Automatic Update Checking

Integration with root command for periodic update checks:

```go
// In cmd/root/root.go PreRunE
func checkForUpdates(ctx context.Context, cmd *cobra.Command, props *props.Props) error {
    if setup.SkipUpdateCheck(props.FS, props.Tool, cmd, setup.DefaultCheckInterval) {
        return nil
    }

    updater, err := setup.NewUpdater(ctx, props, "", false)
    if err != nil {
        return err
    }

    isLatest, message, err := updater.IsLatestVersion()
    if err != nil {
        props.Logger.Warn("Update check failed", "error", err)
        return nil
    }

    if !isLatest {
        props.Logger.Warn(message)
        // Prompt user for update...
    }

    setup.SetTimeSinceLast(props.FS, props.Tool, setup.CheckedKey)
    return nil
}
```

## Release Provider Registry

`NewUpdater` resolves the `forge.Provider` from `props.Tool.ReleaseSource.Type` via the provider registry in the external `gitlab.com/phpboyscout/go/forge` module. Only `direct` is registered by the framework (`pkg/setup/providers.go`); a forge adapter is a blank import in the binary that ships it (spec 0194), which for gtb is `cli/cmd/gtb/providers.go` and for a generated tool is what its enabled forge features select. Two guards make a tool that enables a forge without linking its adapter fail before it is used: the root command's pre-run checks every enabled forge feature against the registry (`forge.Unlinked`) and fails with a hint naming the import, and `doctor` reports the same as its **Forge adapters** check. `forge.ModuleFor(type)` is the table both read.

### Supported source types

| `Type` value | Provider | Auth env var |
|---|---|---|
| `"github"` | GitHub / GitHub Enterprise | `GITHUB_TOKEN` |
| `"gitlab"` | GitLab / self-managed | `GITLAB_TOKEN` |
| `"bitbucket"` | Bitbucket Cloud Downloads | `BITBUCKET_USERNAME` + `BITBUCKET_APP_PASSWORD` |
| `"gitea"` | Gitea / Forgejo | `GITEA_TOKEN` |
| `"codeberg"` | Codeberg (Forgejo) | `CODEBERG_TOKEN` |
| `"direct"` | Arbitrary HTTP / S3 / CDN | `DIRECT_TOKEN` |

### Provider-specific settings

`props.ReleaseSource` carries connection identity only, `Type` and `Host` address
the forge, `Owner` and `Repo` name what to operate on. Everything a provider needs
beyond that is configuration, read from a subtree named for the source type:

```go
ReleaseSource: props.ReleaseSource{
    Type: "direct",
    Repo: "mytool",
},
```

```yaml
direct:
  url_template: https://dl.example.com/{tool}/{version}/{tool}_{os}_{arch}.{ext}
  version_url: https://dl.example.com/latest.json
```

GTB passes the factory a `forge.Endpoint` and the whole resolved configuration;
`Endpoint.Section` scopes it to `<type>`, or `<type>.<name>` for a named source.
That indirection is what lets two sources of one type coexist, each with its own
settings, which a single struct field could not express.

See the [Release Provider component](https://forge.go.phpboyscout.uk/reference/providers/) for the configuration keys each built-in provider reads.

### Custom providers

Register a custom `forge.Provider` factory before calling `NewUpdater`:

```go
import "gitlab.com/phpboyscout/go/forge"

func main() {
    forge.Register("s3", func(src forge.ReleaseSourceConfig, cfg forge.Config) (forge.Provider, error) {
        return myS3Provider(src, cfg)
    })
    // ...
}
```

See [How to add a custom release source](../../../how-to/custom-release-source.md) for a step-by-step guide.

---

## Security Considerations

### VCS Authentication
- Supports environment variable and direct token configuration for all release providers
- Tokens are stored in user's config directory with restricted permissions
- Enterprise URL support for private installations (GitHub Enterprise, GitLab Self-Managed, self-hosted Gitea)

### Credential Storage Modes

The `gtb init ai` and `gtb init github` wizards now present a credential storage mode selector backed by [`go/credentials`](../credentials.md). Users choose how their secret is persisted, with sensible defaults:

| Mode | Config output | When offered |
|------|---------------|--------------|
| Env-var reference (default) | `{provider}.api.env: ENV_NAME` / `github.auth.env: ENV_NAME` | Always. Selected by default. |
| OS keychain | `{provider}.api.keychain: service/account` | Only when the tool's `main` imports `gitlab.com/phpboyscout/go/credentials/keychain` (or registers a custom [`Backend`](https://credentials.go.phpboyscout.uk)) AND [`credentials.Probe`](https://pkg.go.dev/gitlab.com/phpboyscout/go/credentials#Probe) succeeds against that backend at wizard start. Phase 2. |
| Literal | `{provider}.api.key: sk-...` / `github.auth.value: ghp_...` | Hidden entirely under `CI=true`; the wizard refuses to persist a plaintext credential into a config file that will almost certainly leak via CI artefacts or logs. |

The AI wizard then prompts for an env var name (defaulting to the provider standard, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY`). The literal key is never written to disk in env-var mode.

The GitHub wizard:

1. **Short-circuits** when a credential is already configured at any resolution layer: env-var reference, literal config (including prefix-aware env via the store's `WithEnv` layer), keychain reference, or the unprefixed `GITHUB_TOKEN` ecosystem fallback. Re-running `init` after a successful prior run does not overwrite an existing mode with a fresh OAuth token.
2. **Refuses literal mode under `CI=true`** with a hint directing the user to the CI platform's secret-injection mechanism.
3. **Presents the same three-mode selector as the AI wizard**, gated on CI (hides literal) and on `credentials.Probe` (hides keychain when no backend is reachable).
4. **Env-var mode → OAuth + display-once.** The wizard prompts for an env var name (default `GITHUB_TOKEN`) then asks whether to run OAuth now. If yes, it captures a token via `gh auth login` (or the manual PAT entry fallback on headless hosts), displays the token once inside a protected note with instructions to `export GITHUB_TOKEN=<token>` in the shell profile, and waits for the user to acknowledge before continuing. Only the env-var reference is written to config, the token itself never hits disk.
5. **Keychain mode → Store + ref.** Runs OAuth (or manual fallback) to capture a token, writes it via `credentials.Store(ctx, <toolname>, "github.auth", token)`, and records `github.auth.keychain: <toolname>/github.auth` in the config. No plaintext on disk.
6. **Literal mode → legacy write.** Runs OAuth (or manual fallback) and writes the captured token to `github.auth.value`. Refused under CI.
7. **Falls back to manual token entry** when the OAuth device flow cannot launch a browser: common on dev servers, containers, and SSH-only hosts. The wizard prints a personal-access-token creation URL with the required scopes (`repo,read:org,gist`) pre-populated and reads the pasted token via a hidden input. The captured token is persisted via the mode chosen in step 3.

    The guidance takes one of three shapes, depending on what the forge's profile knows. With a host and a URL template it prints the resolved link and the scope list. With a host but no template it names the host in a generic message. **With no host at all** (a forge that is always self-hosted has no default to print) it names the forge and lists the scopes without a link, rather than rendering one that cannot be visited.

The Bitbucket wizard (`init bitbucket`) mirrors the same three modes but handles Bitbucket's dual-credential model natively:

- **Env-var mode** prompts for two env var names (defaults `BITBUCKET_USERNAME`, `BITBUCKET_APP_PASSWORD`) and writes both references: `bitbucket.username.env` and `bitbucket.app_password.env`.
- **Keychain mode** collects the username and app password in one form (app password input uses a hidden echo mode), serialises the pair as `{"username": "...", "app_password": "..."}`, and stores it under a single `bitbucket.keychain` entry via the registered backend.
- **Literal mode** collects both fields and writes them as plaintext (`bitbucket.username`, `bitbucket.app_password`). Refused under CI.

Related surfaces that rely on the same taxonomy:

- **`pkg/chat`**: each provider's key resolves through the walk `doctor` reports from, `{provider}.api.env` → `{provider}.api.keychain` → `{provider}.api.key` → the unprefixed ecosystem env. See [Credentials: per-subsystem resolution cascades](../credentials.md#per-subsystem-resolution-cascades-gtb-owned).
- **`go/forge-bitbucket`** (external module): the dual-credential resolver (`username` + `app_password`) walks the full chain per field: `bitbucket.<field>.env` → shared `bitbucket.keychain` JSON blob (`{"username": ..., "app_password": ...}`) → literal `bitbucket.<field>` → well-known `BITBUCKET_<FIELD>` env. Corrupt or incomplete keychain blobs abort resolution rather than silently falling back to stale literals. GTB adapts its config subtree via `SettingsFromConfig`.
- **`pkg/cmd/doctor`**: the `credentials.no-literal` check warns when any literal credential remains in config, with a migration hint.
- **`pkg/cmd/config`**: the sensitive masker now matches mid-path segments so `github.auth.value`, `bitbucket.username`, and `bitbucket.app_password` are rendered as `****<tail>` in `config list` / `config get`.

See the end-user guide at [How to configure credentials](../../../how-to/configure-credentials.md) for practical examples, the [Custom credential backend how-to](../../../how-to/custom-credential-backend.md) for implementing a `Backend` against Vault, AWS SSM, or any other secret store, and the [Credential Storage Hardening spec](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0054-credential-storage-hardening) for the full design.

### SSH Key Handling
- Keys are read but never logged or transmitted
- Only key metadata (type, path) stored in configuration
- User prompted for key selection with clear descriptions

### Binary Updates
- Downloads verified against release assets from the configured provider
- Atomic binary replacement prevents corruption
- Decompression bomb protection during extraction
- Executable permission preservation

## Best Practices

### Initialization
- Always use `ConfigDir()` for consistent configuration placement
- Implement clean and merge modes for different installation scenarios
- Provide skip options for automated/CI environments
- Include proper error handling with user-friendly messages

### Updates
- Implement periodic update checking in root command PreRunE
- Respect user preferences for update frequency
- Display release notes after successful updates
- Handle multiple installation scenarios gracefully

## In this section

- **[Command Constructors & Tree](command-tree.md)**: the `NewCmd*` pattern and building the command tree
- **[Root Command](root-command.md)**: root architecture, `PersistentPreRunE`, signal handling
- **[Command Middleware](middleware.md)**: chain semantics and execution order
- **[Initialisers](initialisers.md)**: modular, self-registering feature configuration
- **[Signature Verification](signature-verification.md)**: interpreting verifier log output
