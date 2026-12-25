---
title: Migration Guides
description: Step-by-step guides for upgrading between GTB versions.
---

# Migration Guides

Each guide covers the breaking changes introduced in a specific release and
provides before/after code examples with a clear migration path.

## Available guides

| From | To | Guide |
|---|---|---|
| v0.4 | v0.5 | [Command composition redesign](v0.4-to-v0.5.md) |
| v0.5 | v0.6 | [Web-service components and shared TLS](v0.5-to-v0.6.md) |
| v0.16 | v0.17 | [Repo provider-aware auth](v0.16-repo-provider-auth.md) |
| v0.16 | v0.17 | [Hot-reload observer contract](v0.16-hot-reload-observer.md) |
| v0.16 | v0.17 | [Controls supervisor & lifecycle hardening](v0.16-controls-supervisor.md) |
| v0.16 | v0.17 | [Browser allowlist is immutable](v0.16-browser-allowed-schemes.md) |
| v0.17 | v0.18 | [Opt-in ForcedUpdate policy](v0.17-update-policy.md) |
| v0.19 | v0.20 | [`--wrap-subcommands` removed](v0.19-wrap-subcommands-removed.md) |
| v0.19 | v0.20 | [Deprecated `setup` middleware helpers removed](v0.20-deprecated-middleware-helpers-removed.md) |
| v0.21 | v0.22 | [`Containable.ConfigFiles()` added](v0.21-config-files-accessor.md) |
| v0.24 | v0.25 | [HCL/Terraform asset support removed](v0.25-assets-hcl-removed.md) |
| v0.25 | v0.26 | [Deprecated gRPC config keys & update test seams removed](v0.26-deprecation-removals.md) |
| v0.27 | v0.28 | [Signing & verification extracted to standalone modules](v0.28-signing-modules-extracted.md) |
| v0.x | v0.x | [Typed config section adapters](v0.x-config-section-adapters.md) |
| v0.x | v0.x | [Configuration moves to the go/config Store (Viper removed)](v0.x-config-store.md) |
| v0.x | v0.x | [Chat settings constructors](v0.x-chat-settings.md) |
| v0.x | v0.x | [Telemetry observability settings](v0.x-telemetry-observability-settings.md) |
| v0.x | v0.x | [Logger slog-first boundary](v0.x-logger-slog-first.md) |
| v0.x | v0.x | [Telemetry value types moved to `pkg/telemetrytypes`](v0.x-telemetry-props-decoupling.md) |
| v0.x | v0.x | [Annotation-based update-check exemption & auxiliary fast path](v0.x-update-check-annotations.md) |
| v0.x | v0.x | [Server bind address & loopback metrics default](v0.x-server-bind-address.md) |
| v0.x | v0.x | [Props provider interfaces pruned; `props.New` constructor](v0.x-props-interface-prune.md) |
| v0.x | v1.0 | [Migrating to v1.0](v0.x-to-v1.0.md) |
| v0.x | v0.x | [`errorhandling.Fatal` exits non-zero on usage/special errors](v0.x-errorhandling-fatal-exit-code.md) |
| v0.x | v0.x | [`props.FeatureCmd` renamed to `props.FeatureID`](v0.x-featurecmd-to-featureid.md) |
| v0.x | v0.x | [Generated GitHub projects build pull requests in a job of their own](v0.x-generated-github-release-workflow.md) |
| v0.x | v0.x | [Forge credential precedence moved into GTB](v0.x-forge-credential-precedence.md) |
| v0.x | v0.x | [`ReleaseSource.Params` removed; provider settings move to configuration](v0.x-release-source-params-removed.md) |
| v0.x | v0.x | [Chat providers and forge adapters registered by the tool's `main`; gtb CLI moves to `cli/`](v0.x-adapters-registered-by-main.md) |
| v0.x | v0.x | [`Props.Version` and `Props.Assets` are concrete types](v0.x-props-concrete-types.md) |
| v0.x | v0.x | [The forge backend implies the forge](v0.x-forge-backend-implies-the-forge.md) |
| v0.x | v0.x | [Chat defaults in the manifest; the fallback chain is the module's](v0.x-chat-defaults-in-the-manifest.md) |
| v0.x | v0.x | [Author settings as one surface](v0.x-author-settings.md) |
| v0.x | v0.x | [`Props.IO`, and the setup wizards' test seams](v0.x-props-io.md) |
| v0.x | v0.x | [Accessible prompts skip hidden pages, and running out of answers fails](v0.x-accessible-prompts.md) |
| v0.x | v0.x | [Generated projects release on colophon](v0.x-generated-projects-release-on-colophon.md) |
| v0.x | v0.x | [A signal-ended run dies by its signal](v0.x-signal-ended-runs-die-by-their-signal.md) |
| v0.x | v0.x | [An unattended run starts without a person](v0.x-unattended-runs-start-without-a-person.md) |
| v0.x | v0.x | [The pre-run check leaves a package-managed install alone](v0.x-packaged-installs-are-left-alone.md) |
| v0.x | v0.x | [`chat.ProviderNames` removed](v0.x-chat-provider-names-removed.md) |
| v0.x | v0.x | [Config keys that differ only in case are refused](v0.x-config-keys-that-collide-in-case.md) |
| v0.x | v0.x | [features as a value, and a root that owns its registries](v0.x-features-as-a-value.md) |
| v0.x | v0.x | [the scaffold's go.mod is edited in place](v0.x-gomod-seeded-in-place.md) |
| v0.x | v0.x | [MCP publishes progressively, on the estate's own module](v0.x-mcp-progressive-discovery.md) |
| v0.x | v0.x | [The mcp feature is a link, and a tool without it ships without go/mcp](v0.x-mcp-link-kind.md) |
| v0.x | v0.x | [A feature carries its own options, and the MCP mode is one](v0.x-feature-options.md) |
| v0.x | v0.x | [A tool can withhold any command from MCP, and `BindingOptions` takes `Props`](v0.x-mcp-withhold-list.md) |
| v0.x | v0.x | [A command is on the MCP surface only when it is enabled](v0.x-mcp-exposure-is-opt-in.md) |
| v0.x | v0.x | [The static release channel replaces the withdrawn direct channel](v0.x-static-release-channel.md) |
| v0.x | v0.x | [The config stack a tool declares is its precedence](v0.x-config-stack.md) |
| v0.x | v0.x | [A generated GitLab project releases with its assets attached](v0.x-generated-gitlab-releases-carry-their-assets.md) |
| v0.x | v0.x | [A generated GitLab project carries its rotation manifest](v0.x-generated-gitlab-releases-carry-the-rotation-manifest.md) |
| v0.x | v0.x | [gtb no longer sets up a release-rotation key](v0.x-release-rotation-is-not-scaffolded.md) |
| v0.x | v0.x | [Telemetry files stay in the tool's own config folder](v0.x-telemetry-data-folder.md) |
| v0.x | v0.x | [A folder rule in .gtb/ignore covers the folder's files](v0.x-ignore-folder-rules.md) |
| v0.x | v0.x | [`ConfigureSSHKey` returns an `SSHKeySelection`](v0.x-ssh-key-selection.md) |
| v0.x | v0.x | [OTLP settings carry an Exporter](v0.x-otlp-settings-carry-an-exporter.md) |
| v0.x | v0.x | [Rollback and pin: `update` asks before an attended downgrade](v0.x-update-rollback-and-pin.md) |
| v0.x | v0.x | [`config set` hides the secret it was given](v0.x-config-set-hides-secrets.md) |
| v0.x | v0.x | [`update` checks the version the binary was built as](v0.x-update-checks-the-binarys-version.md) |
| v0.x | v0.x | [`gtb sign` and `gtb keys` moved to sigillum](v0.x-sign-and-keys-moved-to-sigillum.md) |
| v0.x | v0.x | [The signing defaults move onto the tool's signing config](v0.x-signing-defaults-on-the-tool.md) |
| v0.x | v0.x | [The generator follows `.gtb/ignore` for every file, and `protected` becomes a rule](v0.x-generator-follows-gtb-ignore.md) |
| v0.x | v0.x | [A name on the root is taken once](v0.x-root-command-names-are-taken-once.md) |
| v0.x | v0.x | [`setup.ConfigDir` takes the tool, and replaces `GetDefaultConfigDir`](v0.x-config-dir-takes-the-tool.md) |
| v0.x | v0.x | [`enable mcp`, `disable mcp` and `annotate` fail when a `cmd.go` was kept](v0.x-kept-command-files-fail.md) |
| v0.x | v0.x | [A project file needs trust to choose a forge or AI provider](v0.x-project-file-addresses-need-trust.md) |
| v0.x | v0.x | [Where a project file is looked for](v0.x-project-file-search.md) |
| v1.x | v1.12 | [Secure credential storage](v1.12-credential-storage.md) |
| v1.x | v1.x | [Context-aware credentials Backend](v1.x-credentials-context.md) |

## Writing a new guide

Use the `_template.md` file in this directory as a starting point:

1. Copy it to `docs/reference/migration/vX.Y-to-vX.Z.md`.
2. Replace all placeholder text.
3. Group changes by package.
4. Include before/after code blocks and a prose migration path for each change.
5. Remove the template warning admonition at the top.
