---
title: Security Decisions & Accepted Risks
description: Living record of security decisions, accepted risks, and mitigations from audits of the GTB project.
date: 2026-04-02
tags: [development, security, audit, decisions, risk]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Security Decisions & Accepted Risks

This document records security-related decisions and accepted risks identified during audits of the GTB project. It serves as a reference for contributors and tool authors who need to understand why certain behaviours exist and what responsibilities fall to the consuming developer.

Each entry includes the finding identifier, a description of the behaviour, the rationale for accepting it, and any guidance for tool authors.

---

## Audit: 2026-04-02

### Accepted Risks

#### M-1: Health Endpoint Error Messages

**Severity:** Medium | **Status:** Accepted

Health endpoint responses (`/healthz`, `/livez`, `/readyz`) include error detail messages returned by `StatusFunc` and `ProbeFunc` callbacks. This is intentional: health responses must convey enough information for operators to diagnose issues without requiring log access.

**Tool author responsibility:** Sanitize error messages before returning them from health check callbacks. Do not pass raw database connection strings, internal hostnames, credentials, or stack traces through `CheckResult.Message`. Return a descriptive but non-sensitive summary instead.

```go
// Bad — leaks connection string
return controls.CheckResult{
    Status:  controls.CheckUnhealthy,
    Message: fmt.Sprintf("connection failed: %v", err), // err may contain "postgres://user:pass@internal-host:5432/db"
}

// Good — descriptive without sensitive detail
return controls.CheckResult{
    Status:  controls.CheckUnhealthy,
    Message: "database connection failed: timeout after 2s",
}
```

See also: [Register Custom Health Checks](../how-to/register-health-checks.md#security-considerations).

---

#### M-4: Credentials Not Cleared from Memory

**Severity:** Medium | **Status:** Accepted

Go's garbage-collected runtime makes reliable memory zeroing of `string` values impractical. Strings are immutable and may be copied by the runtime, interned, or retained in dead stack frames until the garbage collector reclaims them. There is no portable way to guarantee that sensitive values (SSH passphrases, VCS tokens) are scrubbed from process memory.

**Mitigating factors:**

- **CLI tools** (the primary GTB use case) have short process lifetimes. Credentials exist in memory only for the duration of the command.
- **Long-lived services** should be aware that credentials remain in process memory for the lifetime of the struct that holds them. If this is a concern, isolate credential-holding components and consider process-level isolation (e.g., separate sidecar for secret retrieval).

**Guidance for tool authors:** For services handling multiple users or operating in high-security environments, avoid storing credentials in long-lived structs. Prefer short-lived credential retrieval (e.g., fetch a token, use it, let the variable go out of scope) over caching credentials for the process lifetime.

---

#### M-6: `update --from-file` Accepts Arbitrary Paths

**Severity:** Medium | **Status:** Accepted (by design)

The `update --from-file <path>` command accepts any filesystem path the user provides. This is intentional for a CLI tool where the invoking user explicitly supplies the path and the operating system's file permission model applies.

**Rationale:** Adding path restrictions (e.g., limiting to a specific directory) would reduce the utility of the feature without improving security. The user already has shell access and could copy the file to an allowed directory. OS-level permissions are the correct enforcement mechanism.

---

#### L-1: Debug-Mode Stack Traces

**Severity:** Low | **Status:** Accepted (by design)

When the log level is set to `DEBUG`, error responses include full stack traces via `cockroachdb/errors`. This is intentional for development troubleshooting: stack traces are essential for diagnosing error origins.

**Guidance for tool authors:** Ensure production deployments do not run with the log level set to `DEBUG`. Use `INFO` or `WARN` as the default, and document that `DEBUG` is for development use only.

---

#### L-2: Provider Environment Variable Logged at Debug Level

**Severity:** Low | **Status:** Accepted

The resolved AI provider name (e.g., `"anthropic"`, `"openai"`) is logged at `DEBUG` level during chat client initialisation. This aids troubleshooting when users have multiple providers configured.

**Clarification:** The API key is never logged. Only the provider name (a non-sensitive configuration value) appears in log output.

---

#### L-4: SSH Key Discovery Scans ~/.ssh

**Severity:** Low | **Status:** Accepted (by design)

The TUI key selection during `init` reads filenames from `~/.ssh` to present an interactive list of available keys. This is a directory listing only: file contents are never read unless the user explicitly selects a key.

**Rationale:** SSH key discovery is a standard requirement for the initialisation workflow. Keys from unrelated systems (personal keys, keys for other services) may appear in the list but are never accessed unless explicitly selected. The alternative (requiring users to type the full path manually) would degrade the setup experience without improving security.

---

#### L-5: Machine ID in Telemetry

**Severity:** Low | **Status:** Accepted (by design)

The machine ID transmitted in telemetry events is a SHA-256 hash of multiple system signals (OS machine ID, MAC address, hostname, username), truncated to 16 hex characters. Raw identifiable values are never transmitted.

**Privacy properties:**

- The hash is one-way: the original values cannot be recovered.
- Truncation to 16 hex characters further reduces collision resistance but also limits re-identification potential.
- The machine ID is used solely for deduplication and aggregate counting, not user identification.

See also: [Telemetry design](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0012-opt-in-telemetry) for the full privacy model.

---

## Audit: 2026-04-17

### Remediated Findings

#### H-2 & H-3: User-Supplied Regex Patterns Compiled Without Bounds

**Severity:** High | **Status:** Remediated

Two call sites compiled caller-supplied regex patterns via `regexp.Compile` without length or timeout bounds: `pkg/vcs/bitbucket/release.go` (the `filename_pattern` config key) and `pkg/docs/tui.go` (the docs-browser search query). Go's RE2 engine mitigates classical catastrophic backtracking at match time, but compile time is not guaranteed linear. A sufficiently large or pathological pattern can still stall the compile step long enough to be user-visible.

**Mitigation.** Introduced [`go/regexutil`](../explanation/components/regexutil.md) with `CompileBounded` and `CompileBoundedTimeout` helpers enforcing a 1 KiB length cap and a 100 ms wall-clock compile timeout. Both affected call sites route through the helper. Tool authors accepting patterns in their own config should use the same helper. See [the component doc](../explanation/components/regexutil.md#how-go-tool-base-uses-it) and `CLAUDE.md` § Regex Compilation.

**Tool author responsibility.** Never call `regexp.Compile` directly on a pattern that originates outside the binary. The helper is the designated entry point; bypassing it reintroduces the ReDoS class this remediation closes.

Spec: [`0061-regex-hardening`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0061-regex-hardening).

---

#### M-3: Chat Provider BaseURL Accepted Without Validation

**Severity:** Medium | **Status:** Remediated

`chat.Config.BaseURL` was accepted by the OpenAI-compatible and Gemini paths without validation. An operator who could influence config (tampered file, hostile environment variable, compromised setup wizard) could redirect API traffic (and its `Authorization` header) to an attacker-controlled HTTPS host. URLs of the form `https://user:pass@host/` were particularly risky: some HTTP libraries propagate the userinfo as Basic auth, others log the full URL.

**Mitigation.** Every `chat.New` call now routes through `chat.ValidateBaseURL`, which rejects non-HTTPS schemes, URLs with userinfo, oversize or control-character-bearing inputs, and placeholder hosts (`example.com` and subdomains). The test-only `Config.AllowInsecureBaseURL` opt-out is tagged `json:"-"` so configuration files cannot downgrade HTTPS enforcement. Every successful provider init logs the endpoint hostname at INFO for operational audit trail.

**Tool author responsibility.** Validate `BaseURL` values at the boundary (your setup wizard, CLI flag parser, or config loader) via `chat.ValidateBaseURL` (not only at `chat.New` time) so misconfiguration is reported with context.

Spec: [`0059-chat-baseurl-validation`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0059-chat-baseurl-validation).

---

#### M-5 & M-6: Telemetry and OTel Headers Could Leak Credentials

**Severity:** Medium | **Status:** Remediated

`TrackCommandExtended` shipped `errMsg` and `args` verbatim to the configured telemetry backend when `ExtendedCollection` was enabled. A typical error message such as `failed GET https://api.example.co/?apikey=sk-abc123: 401` embedded an API key in the outgoing event. Separately, `WithOTelHeaders` accepted arbitrary headers (tool authors routinely place bearer tokens in `Authorization` or `X-API-Key`) and the surrounding HTTP middleware could log those values at DEBUG.

**Mitigation.** Introduced [`go/redact`](../explanation/components/redact.md) with `String`, `Error`, `SensitiveHeaderKeys`, and `IsSensitiveHeaderKey`. `TrackCommandExtended` now applies `redact.String` unconditionally to both `errMsg` and every entry of `args` before the event is appended to the buffer. `WithOTelHeaders` records an advisory `WARN` per caller-supplied header key that matches the sensitive pattern, emitted at backend construction time via the configured logger. The HTTP middleware header-redaction map in `pkg/http/logging.go` is now sourced from `redact.SensitiveHeaderKeys` so all three surfaces share one catalogue.

**Tool author responsibility.** Any tool-owned log line, custom telemetry event, or third-party observability payload containing free-form strings should be routed through `redact.String` / `redact.Error`. The package is the single entry point for untrusted-string redaction across GTB.

Spec: [`0063-telemetry-redaction`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0063-telemetry-redaction).

---

#### Generator: Template Injection via User-Supplied Inputs

**Severity:** Medium | **Status:** Remediated

`cli/pkg/generator/skeleton.go` rendered scaffolded project files from `text/template` with user-supplied data (`Name`, `Description`, `Repo`, `Host`, `Org`, Slack/Teams identifiers, telemetry endpoints) and no automatic escaping. An adversarial or accidentally-malformed value could produce corrupted YAML, Markdown injection, path traversal via `..`, Unicode homoglyph spoofing, or broken Go compilation. The rendered output lands on the contributor's disk and typically gets committed verbatim.

**Mitigation.** Two-layer defence in `cli/pkg/generator/`:

1. **Input validation** (`validate.go`). Every user-influenced field is NFC-normalised and checked against a tight character-class rule: `Name ^[a-z][a-z0-9-]{0,63}$`, `Description ≤ 500 bytes + no control chars + no `{{`/`}}``, `Repo` Go-module-path shape, RFC 1123 `Host` (punycode-only), GitHub- or GitLab-specific `Org` rules, `EnvPrefix ^[A-Z][A-Z0-9_]{0,31}$`, Slack/Teams naming rules, and HTTP/HTTPS `URL.Parse` for telemetry endpoints. Rejections wrap `ErrInvalidInput`. Runs at wizard, flag, and manifest-load entry points.
2. **Output escaping** (`template_escape.go`): context-aware helpers (`escapeYAML`, `escapeMarkdown`, `escapeMarkdownCodeBlock`, `escapeTOML`, `escapeComment`, `escapeShellArg`) registered via `templateFuncMap` on every `text/template`. Non-code template sites in skeleton templates pipe values through the appropriate helper. Every helper is pure, infallible, idempotent-where-applicable, and identity on the safe character class `[a-zA-Z0-9 _.,/-]`.

**Tool author responsibility.** When adding a new user-facing field to the generator: add a validator in `validate.go`, update `ValidateManifest`, and pipe the field through the appropriate escape helper at every non-code template call site. See `docs/development/template-security.md` for the full contributor guide.

Spec: [`0055-generator-template-escaping`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0055-generator-template-escaping).

---

#### H-1 (2026-04-02 audit): Plaintext Credentials in Config Files

**Severity:** High | **Status:** Remediated, Phases 1 and 2 of 3

The interactive setup wizard for both AI providers and the VCS integrations wrote API keys and tokens to `~/.<tool>/config.yaml` as plaintext. Config file permissions are restricted to `0600`, but plaintext secrets on disk remain exposed to backups, dotfile sync, shared workstations, compromised local accounts, and accidental commits to public repositories.

**Mitigation (Phase 1 of 3).** Introduced [`go/credentials`](../explanation/components/credentials.md) with a `Mode` taxonomy (`ModeEnvVar`, `ModeKeychain`, `ModeLiteral`), sentinel errors, and a keychain-capability probe. The AI setup wizard presents a storage-mode selector defaulting to env-var mode; the config now records `{provider}.api.env: <VAR_NAME>` instead of the literal key when env-var mode is chosen. The chat client's credential resolution checks `{provider}.api.env` before the literal key, so env-var mode is honoured at runtime. The GitHub wizard refuses to write a literal token when `CI=true` and short-circuits when a `GITHUB_TOKEN`-style env-var is already configured. The Bitbucket dual-credential resolver (`pkg/vcs/bitbucket`) gained `bitbucket.{username,app_password}.env` env-var reference precedence. A new `doctor` check `credentials.no-literal` warns when literal credentials remain in the loaded config.

**Mitigation (Phase 2).** Added a pluggable [`credentials.Backend`](https://credentials.go.phpboyscout.uk) with a stub default and an opt-in `go/credentials/keychain` subpackage wrapping `github.com/zalando/go-keyring`. Downstream tools activate keychain support with a blank import from their `cmd/<tool>/main`; regulated or compliance-audited deployments omit the import and ship a binary with zero IPC-to-keychain code (verifiable via SBOM against the linked artefact). The resolver cascade now includes an `auth.keychain` / `{provider}.api.keychain` step for single-value secrets, and a shared `bitbucket.keychain` JSON-blob entry for Bitbucket's dual-credential pair: corrupt or incomplete blobs abort resolution rather than falling through to stale literals (R3). The `Backend` interface takes `context.Context` on every method so third-party implementations (Vault, AWS SSM, 1Password Connect) can honour caller deadlines and cancellation. See the [custom credential backend how-to](../how-to/custom-credential-backend.md). Originally proposed as a `-tags keychain` build-tag split; the blank-import pattern was adopted instead during implementation (cleaner separation from the release matrix, avoids two-variant release artefacts).

**Deferred to Phase 3.**
- **Phase 3**: `config migrate-credentials` command, GitHub OAuth+display-once flow, BDD coverage, migration guide, optional SSH-key keychain storage.

**SSH key passphrase (done, spec 0210).** A key the init wizard generates can have its passphrase stored in the OS keychain, by consent and defaulting to No, with config holding only a `<forge>.ssh.key.keychain` reference. The key file stays encrypted, an existing key's passphrase is never stored, and the passphrase has no env-var or literal mode.

**Tool author responsibility.** New user-supplied credentials should route through the same three-mode pattern: prefer env-var references, fall back to literal only outside CI, and register a new `doctor` pattern when introducing a new config key that may hold a secret.

Spec: [`0054-credential-storage-hardening`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0054-credential-storage-hardening).

---

## Audit: 2026-07-23 (framework core review)

### Remediated

#### M-2: Project-local `.<tool>.yaml` could downgrade security posture

**Severity:** Medium | **Status:** Remediated

The project-local `.<tool>.yaml` layer (a repo-root config file, at the time discovered by walking up from the working directory) was layered above the user's own config and fed directly into security-relevant resolution: self-update signature/checksum enforcement (`update.require_signature`, `update.require_checksum`, `update.policy`, `update.key_source`, `update.external_key_email`), telemetry consent (`telemetry.enabled`), and credential resolution (`*.auth.*`, `*.api.*`). Cloning a hostile repository that shipped `.<tool>.yaml` with `update: {require_signature: false}` silently weakened self-update verification for every command run inside that tree, and `telemetry.enabled: true` flipped consent the user never gave.

**Mitigation: allowlist + trust-acknowledgement hybrid.** Security-sensitive keys from a project-local layer are now **ignored** unless the directory is explicitly trusted, while non-security workflow keys (logging, output, feature toggles) always apply. Trust is direnv-style: a per-user store (`~/.<tool>/trusted-projects.yaml`, owner-only) records the absolute path and the SHA-256 of the exact trusted content, so editing a trusted file (or a fresh clone replacing it) revokes trust until the user re-runs `<tool> config trust`. An untrusted project-local file is also read-only, so writes route to the user's own config rather than the repository file. Ignored keys are logged at WARN naming the file and the keys, never silently dropped. An explicit `--config` still suppresses the project layer entirely (naming a file means "use this one").

**Tool author / user guidance.** Run `<tool> config trust` at a repository you author and control to enable its `.<tool>.yaml` security keys; `<tool> config trust --list` shows what is trusted and `--forget` revokes it. CI runs untrusted by default (safe), so a pipeline that legitimately relies on project-local security keys sets the values through the environment or flags. Trusting the file in a provisioning step works only where the tool's config directory is outside the checkout.

**Extended 2026-09-26: source pointers are never admitted.** Once a tool can read configuration from a remote source (spec 0204), the keys that say where that source is (`config.sources.*`) decide where every other key comes from. They are stripped from a project-local file whether or not it is trusted, and `config trust` does not re-admit them: trusting a repository with its own settings is a smaller act than trusting it to choose your secret store. A trusted file carrying them keeps every other key, stays writable, and logs a WARN naming the file.

**Extended 2026-12-23: addresses need trust too.** The protected set also covers which forge and AI provider the tool talks to and at what address, where telemetry is sent, and the names of the update verification assets. A project file that legitimately names a self-hosted forge needs `config trust`, which is the accepted cost. A bare value at a section holding protected keys is stripped, because it would replace the user's own section.

**Extended 2026-12-23: where a project file may come from.** The search stops at the git repository's root, and outside a repository only the working directory is looked at. A file owned by another user is ignored until it is trusted, and one in a temporary directory is never read. The accepted cost is a checkout under `/tmp`, or one owned by another user in a container, which needs `--config`.

**Extended 2026-11-17: a home directory inside a git checkout is repository content.** A CI job's home directory is often its working tree. The user config file and the trust store both live under the tool's config directory there, so the repository can supply either. When that directory has a `.git` file or directory in it or any directory above it, the user file is filtered as an untrusted project file is (and stays writable), the trust store is ignored, and `config trust` refuses to write one. Environment variables and flags are the way to set security-sensitive keys there. Someone who keeps their home directory as a git checkout on purpose gets the same filter, which is the accepted cost: the tool cannot tell their checkout from a CI job's.

**Extended 2026-11-18: the update pin too.** The update pin is a file in the same directory, and a shipped one would stop `update` moving the tool. In a config directory inside a git checkout the pin is ignored with a warning, and `update --pin` and `--rollback` refuse before installing. The `last_checked` markers are left alone. They throttle the update check, its reminder and the no-terminal policy warning, none of which installs anything or changes verification, and ignoring them would put a network probe on every command for a person whose home is a checkout.

Spec: [`0162-gtb-framework-followups`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0162-gtb-framework-followups) §2.1.1; [`0204-the-config-stack-a-project-declares-and-orders`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0204-the-config-stack-a-project-declares-and-orders) D5 for source pointers.

---

## Review: 2026-12-06 (release trust, phase 0)

### Accepted Risks

#### P0-14: Telemetry token compiled into gtb's release binaries

**Severity:** Low | **Status:** Accepted

gtb's own release binaries carry the Grafana Cloud token they send telemetry with, injected at build time from the `GTB_OTEL_AUTH` CI variable. Anyone holding a binary can read it out with a decompiler, so it is hidden rather than secret.

**Rationale.** The token writes only to a Grafana Cloud instance kept outside the estate, and it can be rotated. A public ingest endpoint with no credential was the alternative, and it was rejected. A new token is issued at each major version, and the previous major's token stays valid so binaries from the last major keep reporting while users upgrade. A token found to be misused is rotated at once.

**Tool author guidance.** This applies to gtb's own binary only. A tool built on gtb sets its own endpoint and headers in `props.Tool.Telemetry`, and decides for itself whether to compile a credential in.

Spec: [`0012-opt-in-telemetry`](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0012-opt-in-telemetry), GTB Binary Configuration, note of 2026-12-06.

---

### Remediated

#### P0-15: Release builds were not reproducible

**Severity:** Low | **Status:** Remediated, with two limits

gtb's release build stamped the build time into the binary and its archived files, so no two builds of one tag matched. It now uses the commit's date for `version.date` and the commit's timestamp for file times (`mod_timestamp`), alongside `-trimpath`, so two builds of the same tag with the same inputs give the same bytes.

**Limits.**

- **An outside rebuild of linux and windows binaries differs from the published one** by the telemetry token above, which comes from a CI variable nobody outside the release pipeline holds. Rebuilt with the same value, the binaries match.
- **darwin binaries are signed and notarised** after the build, which changes their bytes. A rebuild cannot match them byte for byte. Compare after stripping the signature, or check the linux and windows binaries instead.

---

## Adding New Entries

When a new security audit or review produces findings, add them to this document under a dated audit heading. Each entry should include:

1. **Finding identifier** (e.g., M-1, L-3) matching the audit report.
2. **Severity** (Critical, High, Medium, Low, Informational).
3. **Status** (Accepted, Mitigated, Remediated, Deferred).
4. **Description** of the behaviour.
5. **Rationale** for the decision.
6. **Guidance** for tool authors where applicable.
