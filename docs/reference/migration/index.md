---
title: Migration Guides
description: Step-by-step guides for upgrading between GTB versions.
---

# Migration Guides

Each guide covers the breaking changes introduced in a specific release and
provides before/after code examples with a clear migration path.

## Available guides

**Release** is the first release with the change, newest first. Upgrading from an
older version means reading every guide above it, from the bottom up. The v0.1.0
guides keep a v1 in their file name from an earlier numbering.

[Migrating to v1.0](v0.x-to-v1.0.md) covers the move off the v0 line.

### Start here for v0.59.0

Every tool: [MCP exposure](v0.x-mcp-exposure-is-opt-in.md),
[which settings a project file may choose](v0.x-project-file-addresses-need-trust.md),
[where a project file is looked for](v0.x-project-file-search.md) and
[where telemetry files are kept](v0.x-telemetry-data-folder.md).

A project gtb generated also needs [feature options](v0.x-feature-options.md)
and [`.gtb/ignore`](v0.x-generator-follows-gtb-ignore.md), and a GitHub one needs
[its new workflow](v0.x-generated-github-release-workflow.md). Commit first, run
`gtb regenerate project`, then read the diff.

### Every guide

| Release | Guide |
|---|---|
| v0.61.0 | [A mistake in start-up code is an error, not a panic](v0.x-startup-mistakes-are-errors.md) |
| v0.60.0 | [An Azure source's own address needs `endpoint_credential`](v0.x-azure-endpoint-credential.md) |
| v0.60.0 | [A GCP source's own `endpoint` needs `endpoint_credential`](v0.x-gcp-endpoint-credential.md) |
| v0.60.0 | [Each watcher of the config backend has its own channel](v0.x-config-backend-watch-closes.md) |
| v0.59.0 | [`config set` hides the secret it was given](v0.x-config-set-hides-secrets.md) |
| v0.59.0 | [Telemetry files stay in the tool's own config folder](v0.x-telemetry-data-folder.md) |
| v0.59.0 | [gtb no longer sets up a release-rotation key](v0.x-release-rotation-is-not-scaffolded.md) |
| v0.59.0 | [A folder rule in .gtb/ignore covers the folder's files](v0.x-ignore-folder-rules.md) |
| v0.59.0 | [Generated GitHub projects build pull requests in a job of their own](v0.x-generated-github-release-workflow.md) |
| v0.59.0 | [Where a project file is looked for](v0.x-project-file-search.md) |
| v0.59.0 | [A project file needs trust to choose a forge or AI provider](v0.x-project-file-addresses-need-trust.md) |
| v0.59.0 | [The generator follows `.gtb/ignore` for every file, and `protected` becomes a rule](v0.x-generator-follows-gtb-ignore.md) |
| v0.59.0 | [A command is on the MCP surface only when it is enabled](v0.x-mcp-exposure-is-opt-in.md) |
| v0.59.0 | [A generated GitLab project carries its rotation manifest](v0.x-generated-gitlab-releases-carry-the-rotation-manifest.md) |
| v0.59.0 | [A feature carries its own options, and the MCP mode is one](v0.x-feature-options.md) |
| v0.56.0 | [The signing defaults move onto the tool's signing config](v0.x-signing-defaults-on-the-tool.md) |
| v0.55.0 | [`enable mcp`, `disable mcp` and `annotate` fail when a `cmd.go` was kept](v0.x-kept-command-files-fail.md) |
| v0.55.0 | [The pre-run check leaves a package-managed install alone](v0.x-packaged-installs-are-left-alone.md) |
| v0.55.0 | [`setup.ConfigDir` takes the tool, and replaces `GetDefaultConfigDir`](v0.x-config-dir-takes-the-tool.md) |
| v0.54.0 | [`update` checks the version the binary was built as](v0.x-update-checks-the-binarys-version.md) |
| v0.54.0 | [A name on the root is taken once](v0.x-root-command-names-are-taken-once.md) |
| v0.52.0 | [`gtb sign` and `gtb keys` moved to sigillum](v0.x-sign-and-keys-moved-to-sigillum.md) |
| v0.52.0 | [A generated GitLab project releases with its assets attached](v0.x-generated-gitlab-releases-carry-their-assets.md) |
| v0.51.0 | [A tool can withhold any command from MCP, and `BindingOptions` takes `Props`](v0.x-mcp-withhold-list.md) |
| v0.51.0 | [OTLP settings carry an Exporter](v0.x-otlp-settings-carry-an-exporter.md) |
| v0.49.0 | [Rollback and pin: `update` asks before an attended downgrade](v0.x-update-rollback-and-pin.md) |
| v0.48.0 | [`ConfigureSSHKey` returns an `SSHKeySelection`](v0.x-ssh-key-selection.md) |
| v0.47.0 | [Config keys that differ only in case are refused](v0.x-config-keys-that-collide-in-case.md) |
| v0.46.1 | [`chat.ProviderNames` removed](v0.x-chat-provider-names-removed.md) |
| v0.46.0 | [An unattended run starts without a person](v0.x-unattended-runs-start-without-a-person.md) |
| v0.46.0 | [A signal-ended run dies by its signal](v0.x-signal-ended-runs-die-by-their-signal.md) |
| v0.46.0 | [Generated projects release on colophon](v0.x-generated-projects-release-on-colophon.md) |
| v0.46.0 | [Accessible prompts skip hidden pages, and running out of answers fails](v0.x-accessible-prompts.md) |
| v0.46.0 | [The config stack a tool declares is its precedence](v0.x-config-stack.md) |
| v0.45.0 | [The static release channel replaces the withdrawn direct channel](v0.x-static-release-channel.md) |
| v0.43.0 | [The mcp feature is a link, and a tool without it ships without go/mcp](v0.x-mcp-link-kind.md) |
| v0.43.0 | [MCP publishes progressively, on the estate's own module](v0.x-mcp-progressive-discovery.md) |
| v0.43.0 | [the scaffold's go.mod is edited in place](v0.x-gomod-seeded-in-place.md) |
| v0.43.0 | [`Props.IO`, and the setup wizards' test seams](v0.x-props-io.md) |
| v0.43.0 | [features as a value, and a root that owns its registries](v0.x-features-as-a-value.md) |
| v0.43.0 | [Author settings as one surface](v0.x-author-settings.md) |
| v0.43.0 | [`Props.Version` and `Props.Assets` are concrete types](v0.x-props-concrete-types.md) |
| v0.43.0 | [The forge backend implies the forge](v0.x-forge-backend-implies-the-forge.md) |
| v0.43.0 | [Chat defaults in the manifest; the fallback chain is the module's](v0.x-chat-defaults-in-the-manifest.md) |
| v0.41.0 | [Chat providers and forge adapters registered by the tool's `main`; gtb CLI moves to `cli/`](v0.x-adapters-registered-by-main.md) |
| v0.40.0 | [`ReleaseSource.Params` removed; provider settings move to configuration](v0.x-release-source-params-removed.md) |
| v0.39.0 | [A command group with no run logic prints its usage](v0.x-command-group-behaviour.md) |
| v0.36.0 | [Forge credential precedence moved into GTB](v0.x-forge-credential-precedence.md) |
| v0.36.0 | [`props.FeatureCmd` renamed to `props.FeatureID`](v0.x-featurecmd-to-featureid.md) |
| v0.35.0 | [go/controls handles signals only when asked to](v0.x-controls-signal-ownership.md) |
| v0.34.0 | [Server bind address & loopback metrics default](v0.x-server-bind-address.md) |
| v0.34.0 | [Props provider interfaces pruned; `props.New` constructor](v0.x-props-interface-prune.md) |
| v0.34.0 | [`errorhandling.Fatal` exits non-zero on usage/special errors](v0.x-errorhandling-fatal-exit-code.md) |
| v0.33.0 | [Annotation-based update-check exemption & auxiliary fast path](v0.x-update-check-annotations.md) |
| v0.33.0 | [`setup.Initialiser.Configure` takes a context](v0.x-initialiser-context.md) |
| v0.32.0 | [The OpenAPI docs handler moves to go/transport-openapi](v0.x-openapi-extracted.md) |
| v0.32.0 | [`pkg/workspace` moves to go/workspace](v0.x-workspace-extracted.md) |
| v0.32.0 | [`pkg/output` moves to go/output, with a new API](v0.x-output-extracted.md) |
| v0.32.0 | [Configuration moves to the go/config Store (Viper removed)](v0.x-config-store.md) |
| v0.32.0 | [`pkg/changelog` moves to go/changelog](v0.x-changelog-extracted.md) |
| v0.32.0 | [The release providers move to go/forge and a module per forge](v0.x-forge-extracted.md) |
| v0.32.0 | [Git repository operations move to go/repo](v0.x-repo-extracted.md) |
| v0.32.0 | [`pkg/errorhandling` moves to go/errorhandling](v0.x-errorhandling-extracted.md) |
| v0.32.0 | [`pkg/credentials` moves to go/credentials](v0.x-credentials-extracted.md) |
| v0.32.0 | [`pkg/config` moves to go/config](v0.x-config-extracted.md) |
| v0.32.0 | [The HTTP, gRPC and gateway servers move to go/transport](v0.x-transport-extracted.md) |
| v0.32.0 | [The secure HTTP client moves to go/httpclient](v0.x-httpclient-extracted.md) |
| v0.32.0 | [The gRPC client moves to go/grpcclient](v0.x-grpcclient-extracted.md) |
| v0.32.0 | [The re-exports left behind by the extractions are removed](v0.x-facades-removed.md) |
| v0.32.0 | [The transport middleware moves to go/transit](v0.x-transit-extracted.md) |
| v0.32.0 | [The TLS core moves to go/tls](v0.x-tls-extracted.md) |
| v0.32.0 | [The OpenTelemetry packages move to go/observability](v0.x-observability-extracted.md) |
| v0.32.0 | [`pkg/authn` moves to go/authn](v0.x-authn-extracted.md) |
| v0.31.1 | [`pkg/regexutil` moves to go/regexutil](v0.x-regexutil-extracted.md) |
| v0.31.1 | [`pkg/redact` moves to go/redact](v0.x-redact-extracted.md) |
| v0.31.1 | [`pkg/controls` moves to go/controls](v0.x-controls-extracted.md) |
| v0.31.1 | [`pkg/chat` moves to go/chat and its provider modules](v0.x-chat-extracted.md) |
| v0.31.1 | [`pkg/browser` moves to go/browser](v0.x-browser-extracted.md) |
| v0.31.1 | [Signing modules move to `gitlab.com/phpboyscout/go/`](v0.x-signing-modules-relocated.md) |
| v0.30.0 | [Telemetry value types moved to `pkg/telemetrytypes`](v0.x-telemetry-props-decoupling.md) |
| v0.30.0 | [Telemetry observability settings](v0.x-telemetry-observability-settings.md) |
| v0.30.0 | [Logger slog-first boundary](v0.x-logger-slog-first.md) |
| v0.30.0 | [Typed config section adapters](v0.x-config-section-adapters.md) |
| v0.30.0 | [Chat settings constructors](v0.x-chat-settings.md) |
| v0.28.0 | [Signing & verification extracted to standalone modules](v0.28-signing-modules-extracted.md) |
| v0.26.0 | [Deprecated gRPC config keys & update test seams removed](v0.26-deprecation-removals.md) |
| v0.25.0 | [HCL/Terraform asset support removed](v0.25-assets-hcl-removed.md) |
| v0.22.0 | [`Containable.ConfigFiles()` added](v0.21-config-files-accessor.md) |
| v0.20.0 | [Deprecated `setup` middleware helpers removed](v0.20-deprecated-middleware-helpers-removed.md) |
| v0.20.0 | [`--wrap-subcommands` removed](v0.19-wrap-subcommands-removed.md) |
| v0.18.0 | [Opt-in ForcedUpdate policy](v0.17-update-policy.md) |
| v0.17.0 | [Repo provider-aware auth](v0.16-repo-provider-auth.md) |
| v0.17.0 | [Hot-reload observer contract](v0.16-hot-reload-observer.md) |
| v0.17.0 | [Controls supervisor & lifecycle hardening](v0.16-controls-supervisor.md) |
| v0.17.0 | [Browser allowlist is immutable](v0.16-browser-allowed-schemes.md) |
| v0.6.0 | [Web-service components and shared TLS](v0.5-to-v0.6.md) |
| v0.5.0 | [Command composition redesign](v0.4-to-v0.5.md) |
| v0.1.0 | [Context-aware credentials Backend](v1.x-credentials-context.md) |
| v0.1.0 | [Secure credential storage](v1.12-credential-storage.md) |

## Writing a new guide

Use the `_template.md` file in this directory as a starting point:

1. Copy it to `docs/reference/migration/vX.Y-to-vX.Z.md`.
2. Replace all placeholder text.
3. Group changes by package.
4. Include before/after code blocks and a prose migration path for each change.
5. Add a row to the table on this page, under the release that will carry it.
6. Remove the template warning admonition at the top.
