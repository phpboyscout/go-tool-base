---
title: Generator Package
description: Deep dive into the code generation engine, AST manipulation, and scaffolding architecture.
date: 2026-02-16
tags: [components, internal, generator, ast, scaffolding]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Generator Package

The `cli/pkg/generator` package is the core engine responsible for all code generation, project scaffolding, and AST manipulation in `gtb`. This document provides a deep technical dive into the architecture for contributors.

## Project Creation Architecture (`skeleton.go`)

When a user runs `gtb generate skeleton`, the following flow executes to scaffold a new project.

```mermaid
sequenceDiagram
    participant CLI as CLI Entrypoint
    participant Gen as Generator (skeleton.go)
    participant FS as FileSystem
    participant Manifest as Manifest Writer
    participant Tmpl as Templates

    CLI->>Gen: GenerateSkeleton(config)
    Gen->>Gen: Validate Config (Org/Repo)

    rect rgb(240, 248, 255)
        Note right of Gen: 1. Generate Go Files
        Gen->>Tmpl: Render SkeletonMain (cmd/main.go)
        Gen->>Tmpl: Render SkeletonRoot (pkg/cmd/root/cmd.go)
        Gen->>FS: Write Go Source Files
    end

    rect rgb(255, 240, 245)
        Note right of Gen: 2. Generate Static Assets
        Gen->>Tmpl: Render go.mod
        Gen->>Tmpl: Render config.yaml
        Gen->>FS: Copy Embedded Assets (walkDir)
    end

    rect rgb(240, 255, 240)
        Note right of Gen: 3. Create Manifest
        Gen->>Manifest: Create Manifest Struct
        Manifest->>FS: Write .gtb/manifest.yaml
    end

    rect rgb(255, 250, 205)
        Note right of Gen: 4. Post-Generation Hooks
        Gen->>CLI: exec "go mod tidy"
        Gen->>CLI: exec "golangci-lint run" (--fix in a new folder only)
    end
```

### Key Implementation Details

-   **Jennifer & Templates**: We use a hybrid approach.
    -   `github.com/dave/jennifer` is used for generating complex Go files where imports need to be managed dynamically (though `skeleton.go` currently uses our own tempaltes).
    -   `text/template` is used for static boilerplate and config files.
-   **Asset Embed**: The `assets/skeleton`, `assets/skeleton-github`, and `assets/skeleton-gitlab` directories are all embedded into the binary using `//go:embed`. The common assets in `assets/skeleton` are always applied; forge-specific assets (`skeleton-github` or `skeleton-gitlab`) are selected by the forge backend (`--forge-backend`, recorded as `release_source.backend`); Gitea, Codeberg and Bitbucket have no CI skeleton yet. This allows the CLI to operate as a single static binary without needing external resource files.

### Generated Files Reference

The following files are copied verbatim (or rendered as templates) from the embedded assets during `generate skeleton`:

#### Core Configuration
-   `.gitignore`: Standard Go ignore patterns.
-   `.golangci.yaml`: Strict linting configuration.
-   `.mockery.yml`: Mock generation config.
-   `justfile`: Development task runner definitions (replaces the legacy `Taskfile.yml`).
-   `go.mod`: Go module definition (templated).

#### CI/CD & Automation: GitHub (`.github/`)
-   `CODEOWNERS`: Default ownership rules.
-   `renovate.json5`: Dependency update configuration.
-   `workflows/lint.yaml`: CI linting checks.
-   `workflows/test.yaml`: CI unit tests with race detection.
-   `workflows/goreleaser.yaml`: Release automation (builds + attaches binaries on tag).
-   `workflows/release.yaml`: Releases through [colophon](https://colophon.phpboyscout.uk): a release pull request on every push to `main`, tagged and released when it merges. Needs a `COLOPHON_TOKEN` secret, and installs colophon at the generator's `ColophonVersion`.
-   `workflows/docs.yaml`: Builds the docs with zensical and publishes them to GitHub Pages. Set **Settings > Pages > Source** to **GitHub Actions** first.

#### CI/CD & Automation: GitLab (`.gitlab/`, `.gitlab-ci.yml`)
-   `.gitlab/CODEOWNERS`: Default ownership rules.
-   `renovate.json5`: Dependency update configuration. Extends the public
    `gitlab>phpboyscout/cicd` preset so the custom manager auto-bumps the
    `gitlab.com/phpboyscout/cicd/*@vX.Y.Z` component pins in `.gitlab-ci.yml`.
-   `.gitlab-ci.yml`: A component pipeline assembled from the
    [`phpboyscout/cicd`](https://gitlab.com/phpboyscout/cicd) CI/CD components
    (`go-lint`, `go-test`, `go-security`, `goreleaser`, `zensical-pages`,
    `colophon`), with a source-gated `workflow:` (MR → gates; tag → release;
    default branch → colophon). Renovate runs from the group-wide bot, not a
    job here. This replaces the older hand-written
    `.gitlab/ci/{test,lint,release,pages}.yml` local-job files.
    -   **Component versions** are pinned by the `CICDComponentVersion`
        generator constant (`cli/pkg/generator/generator.go`), kept in
        *lockstep* with the framework's own root `.gitlab-ci.yml` and bumped
        downstream by Renovate.
    -   **Component source** defaults to `gitlab.com/phpboyscout/cicd` and is
        overridable via the `--ci-component-source` flag (persisted to the
        manifest's `properties.ci.component_source`) so a mirrored or
        self-hosted downstream can repoint every include, colophon's among
        them.
    -   **Prerequisites** (documented in the rendered file's header): a
        `COLOPHON_TOKEN` access token (`api` and `write_repository` scopes; not
        `CI_JOB_TOKEN`, whose tags start no pipeline), fast-forward merges, and
        pipelines-must-succeed.
    -   **Releases carry their assets from the start** (spec
        [0219](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0219-a-generated-gitlab-project-releases-with-its-assets-already-attached)).
        The colophon include sets `assets: true` and an `asset_base`, and
        `.goreleaser.yaml` disables its release step. goreleaser uploads first:
        to the project's generic package registry under the tool's name on the
        forge channel, or to the store through `blobs:` on the static channel.
        colophon then creates the release on the tag pipeline once every link
        resolves. The upload target and `asset_base` come from one generator
        method, so they cannot drift apart. A GitHub project keeps goreleaser
        attaching files to the release colophon created at merge, until
        colophon can attach files there.
-   `.colophon.yaml` (both forges): a commented starter for colophon's release
    overrides, such as `hold` and `announce`.

#### Homebrew cask (with `homebrew.tap` set)
A project that names a tap
([spec 0212](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0212-a-generated-tool-can-publish-to-a-homebrew-tap))
gets a `homebrew_casks` entry and a `notarize:` block in `.goreleaser.yaml`,
gated on `APPLE_DEV_CERT`, and the build gains an `id` for that block to name.
How the cask reaches the tap depends on the forge:

-   **GitLab:** GoReleaser only renders the cask (`skip_upload: true`).
    `.gitlab-ci.yml` includes cicd's `homebrew-tap` component, with the tool's
    name and the tap as inputs, and it pushes the cask with the CI job token.
    The `goreleaser` component keeps the rendered cask as an artefact on its
    own. gtb's own release uses the same component. A project generated before
    this carried a `homebrew-tap` job and `scripts/push-homebrew-cask.sh`, and
    regenerate removes the script while it is unedited.
-   **GitHub:** GoReleaser pushes the cask itself with `HOMEBREW_TAP_TOKEN`,
    which the goreleaser workflow passes from a secret. A prerelease tag leaves
    the cask alone (`skip_upload: auto`).

The cask downloads from the static channel's store on that channel, and from
the forge release otherwise. A private project off the static channel is
refused, because Homebrew sends no credentials.

#### Documentation (`docs/`)
-   `zensical.toml`: Documentation site configuration (Zensical/MkDocs-Material).
-   `docs/index.md`: Placeholder landing page.

## Command Generation Architecture

The command generation process is significantly more complex as it involves modifying existing code (AST manipulation) ensuring we don't break user logic. The post-generation steps are encapsulated in `CommandPipeline` (`pipeline.go`).

### Pure and working groups

A command with children is one of two things, and the generator emits differently
for each (`pure_group.go`, spec 0190):

| | Definition | Emitted `cmd.go` | `main.go` |
|---|---|---|---|
| **Pure** | has children, and its `Run<Name>` is absent or is an untouched generated stub | `RunE: setup.GroupRunE` | not created, unless a hook needs it |
| **Working** | has children *and* a hand-written run body | `RunE` calls `Run<Name>` | as before |

The classification reads the run function's **body**, not whether `main.go`
exists. Deciding on file presence is what made a built binary's exit code depend on
`.gtb/ignore`: the same command exited `0` or `2` according to whether a seal had
stopped `main.go` being created (issue #22). A body is the developer stating
intent; a file's presence is an accident of the ignore file.

`isUntouchedStub` accepts **either** sentinel, because which one a stub carries
depends on what the command was when it was scaffolded rather than what it is now.
A command created as a leaf keeps `ErrNotImplemented` after gaining children, and
both bodies are equally untouched.

Two things the generator deliberately does **not** do:

- **Rewrite `main.go` on the leaf-to-group transition.** The file is the
  developer's. The now-uncalled stub stays exactly as it is, and is a live seam:
  give it a body and the next run classifies the group as working.
- **Recognise a "printer-shaped" body.** A parent whose body only prints its own
  verb list is semantically pure and classified working, because telling that apart
  from real work is guesswork about intent. Such groups are *offered* the change in
  the run summary instead. See
  [regeneration](../../concepts/regeneration.md#what-a-regeneration-may-and-may-not-change).

```mermaid
flowchart TD
    Start([Generate Command]) --> Verify{Verify Project}
    Verify -- Fail --> Error
    Verify -- Pass --> Prep[Prepare & Verify Config]

    Prep --> Protected{cmd.go covered by .gtb/ignore?}
    Protected -- Yes --> Stop([Abort])
    Protected -- No --> ResolveFlags[Resolve Flags]

    ResolveFlags --> AI{AI Requested?}
    AI -- Yes --> RunAI[Run Autonomous Agent]
    AI -- No --> Render[Render Templates]

    RunAI --> VerifyAI{AI Success?}
    VerifyAI -- No --> Fallback[Use Placeholder Logic]
    VerifyAI -- Yes --> Render

    Render --> FileSys[Write files to pkg/cmd/...]
    FileSys --> Pipeline[CommandPipeline.Run]

    subgraph PipelineSteps["CommandPipeline (pipeline.go)"]
        direction TB
        P1[1. Copy Assets] --> P2[2. Register in Parent]
        P2 --> P3[3. Re-register Children]
        P3 --> P4[4. Persist Manifest]
        P4 --> P5[5. Generate Documentation]
    end

    Pipeline -.-> PipelineSteps
    Pipeline --> End([Success])

    subgraph ASTInjection["AST Injection (ast.go)"]
    FindParent[Find Parent NewCmd* Func]
    ParseAST[Parse File to AST]
    InjectCall[Inject AddCommand Call]
    InjectImport[Add Import if Missing]
    WriteAST[Write File Back]

    FindParent --> ParseAST --> InjectCall --> InjectImport --> WriteAST
    end

    P2 -.-> ASTInjection
    P3 -.-> ASTInjection
```

## Detailed Responsibilities

1.  **Project Scaffolding**: Creating new directory structures for tools (`skeleton.go`).
2.  **Command Generation**: creating boilerplate (`cmd.go`) and implementation (`main.go`) files for new commands (`commands.go`).
3.  **Post-generation Pipeline**: Sequencing the five ordered post-generation steps (assets, parent registration, child re-registration, manifest persistence, documentation) via `CommandPipeline` (`pipeline.go`).
4.  **AST Manipulation**: Safely modifying existing Go source files to register commands, add flags, and inject imports (`ast.go`).
5.  **Manifest Management**: Reading, writing, and synchronizing the `.gtb/manifest.yaml` file; `ManifestCommandUpdate` provides a structured API for manifest mutations (`manifest_update.go`, `manifest_io.go`, `manifest_hash.go`).
6.  **Project Regeneration**: Rebuilding all boilerplate from the manifest, including child command re-registration and full propagation of help-channel configuration (`regenerate.go`).
7.  **AI Integration**: Orchestrating the conversion of natural language or scripts into Go code (`ai.go`).

## Key Components

### 1. The Generator Struct

The `Generator` struct is the main entry point for all generation operations. It holds the configuration context and dependencies.


> [!NOTE]
> See [pkg.go.dev/gitlab.com/phpboyscout/go-tool-base/pkg/internal](https://pkg.go.dev/gitlab.com/phpboyscout/go-tool-base/pkg/internal) for the full API definition.


Common entry points:

- `Generate(ctx)`: Orchestrates the generation of a new command.
- `Remove(ctx)`: Handles command removal and cleanup.
- `RegenerateProject(ctx)`: Rebuilds the entire CLI boilerplate from the manifest.

### 2. CommandPipeline (`pipeline.go`)

`CommandPipeline` owns the five ordered steps that run after every `cmd.go` is written. It is constructed via `newCommandPipeline(g, PipelineOptions{})` and its behaviour can be tuned with `PipelineOptions`:


> [!NOTE]
> See [pkg.go.dev/gitlab.com/phpboyscout/go-tool-base/pkg/internal](https://pkg.go.dev/gitlab.com/phpboyscout/go-tool-base/pkg/internal) for the full API definition.


Steps:

| # | Step | What it does |
|---|------|-------------|
| 1 | Copy Assets | Copies any embedded static assets for the command. |
| 2 | Register in Parent | Calls `AddCommandToParent` to inject `cmd.AddCommand(...)` into the parent's `cmd.go`. |
| 3 | Re-register Children | Reads the manifest to find existing child commands and re-injects their `AddCommand` calls. This preserves child registrations when a parent command is overwritten. |
| 4 | Persist Manifest | Calls `updateManifest` with a `ManifestCommandUpdate` to write hashes and metadata. |
| 5 | Generate Docs | Writes the doc page if it is missing: model-written when the run asked for a model (see below), boilerplate otherwise. |

Non-fatal step failures are returned as `StepWarning` values inside `PipelineResult` rather than aborting the pipeline.

### 3. CommandContext (`context.go`)

`CommandContext` is a value type that captures the fully-resolved name, parent path, and import path for a command. `buildCommandContext` is the sole factory:

```go
ctx := buildCommandContext(g, childName, parentDir)
childCfg := ctx.ToConfig()
```

`reRegisterChildCommands` (step 3 above) uses `buildCommandContext` to construct a child generator with the correct package and import path before calling `AddCommandToParent`.

### 4. AST Manipulation (`ast.go`)

One of the most complex parts of the generator is safely editing existing Go code. We use the standard library `go/ast` (and `dave/dst` for better comment preservation) to parse, modify, and print Go code.

**The Injection Challenge:**
When adding a subcommand (e.g., `server start`), we must:

1.  Locate `pkg/cmd/server/cmd.go`.
2.  Find the `NewCmdServer` function.
3.  Find the variable declaration for the `cobra.Command`.
4.  Inject `cmd.AddCommand(start.NewCmdStart(props))` before the return statement.
5.  Add the import `.../pkg/cmd/server/start` to the file imports.

**Key Functions:**

- `AddCommandToParent`: Orchestrates the injection flow.
- `AddFlagToCommand`: Injects a flag definition (e.g., `cmd.Flags().StringVar...`) into a specific command's `NewCmd*` function.
- `AddImport`: Adds necessary imports only if they are missing, handling alias resolution.

**Design Principle:**
We strictly separate **Boilerplate** (generated, overwritable) from **Implementation** (user-owned).

- `cmd.go`: Fully owned by the generator. Can be blown away and recreated.
- `main.go`: Owned by the user. The generator only creates it if missing (or forced), and never modifies logic inside it (except via AI augmentation).

### 5. Manifest Management

The `manifest.yaml` serves as the "Source of Truth" for the project structure. It maps the hierarchical relationships of commands that might be scattered across the filesystem.

**Structure:**
```yaml
commands:
  - name: server
    description: Start the server
    commands:
      - name: start
        description: Start the service
        flags:
          - name: port
            type: int
```

The generator ensures that filesystem changes (creating a folder) are always reflected in the manifest, and vice-versa (removing from manifest removes the folder).

**Argument names.** A command's `arg_names` label the slots its `args` validator gives it, from the first. They are rendered into the command's `Use` line:

| `args` | No names | With `arg_names` |
|---|---|---|
| `ExactArgs(1)` | `<arg>` | `[key]` in the list gives `<key>` |
| `ExactArgs(2)` | `<arg1> <arg2>` | `[src]` gives `<src> <arg2>` |
| `MaximumNArgs(1)` | `[arg]` | `[key]` gives `[key]` |
| `RangeArgs(1, 3)` | `<arg> [arg2] [arg3]` | `[src, dst]` gives `<src> [dst] [arg3]` |
| `ArbitraryArgs` | `[args...]` | `[file]` gives `[file...]` |
| `MinimumNArgs(1)` | `<arg> [more...]` | `[src, file]` gives `<src> [file...]` |

`NoArgs` and `OnlyValidArgs` take no names. A group with no run logic of its own shows no arguments, and keeps its recorded names for when it gains some.

`regenerate manifest` reads the names back from the `Use` line, but only from a line gtb could have written for that validator. From anything else (a hand-written usage, or the bare command name) it keeps the names the manifest already had, and never guesses.

Manifest mutations use the `ManifestCommandUpdate` struct (`manifest_update.go`) rather than positional parameters, making call sites self-documenting:


> [!NOTE]
> See [pkg.go.dev/gitlab.com/phpboyscout/go-tool-base/pkg/internal](https://pkg.go.dev/gitlab.com/phpboyscout/go-tool-base/pkg/internal) for the full API definition.


Manifest file I/O lives in `manifest_io.go`; hash calculation in `manifest_hash.go`.

### 6. Regeneration (`regenerate.go`)

`RegenerateProject` reads the manifest and rebuilds all boilerplate. The root command is handled by `regenerateRootCommand`, which delegates field mapping to `buildSkeletonRootData`:

```go
func buildSkeletonRootData(m Manifest, subcommands []templates.SkeletonSubcommand) templates.SkeletonRootData
```

This function is the single source of truth for mapping manifest fields (including the full `ManifestHelp` struct (help type, Slack channel/team, Teams channel/team)) to `SkeletonRootData`. Keeping this mapping in one place prevents settings from being silently dropped when the root command is regenerated.

The entry point, the version package and the generate directives
(`cmd/<name>/main.go`, `internal/version/version.go`, `pkg/cmd/root/generate.go`)
are rewritten by `syncSkeletonGoFiles`, a step of the shared
`syncDerivedFromManifest` that every manifest writer runs (spec 0197 D7), under
the same `.gtb/ignore` check as the root (`projectFiles`). They carry no
hash and were once written only at generation, so a project scaffolded by an
older gtb kept an entry point the current root no longer compiled against
([#84](https://gitlab.com/phpboyscout/go-tool-base/-/issues/84)).

Every settings commit (`gtb set`, `gtb unset`, the `gtb wizard` revisit and the
MCP withhold list) adds one step after that sync, `syncSkeletonFromManifest`
(`settings_skeleton.go`). It renders the embedded skeleton in memory twice,
from the manifest as it was and as it now is, and writes or removes only the files whose two renders differ. A file whose
content no longer matches its recorded hash is left with a warning, and the
hashes of what it writes go into the manifest before it is saved
([spec 0218](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0218-gtb-set-brings-every-file-a-setting-feeds-up-to-date)).

Each non-root command is handled by `regenerateCommandRecursive`, which calls through `performGeneration` → `postGenerate` → `CommandPipeline.Run` with `SkipRegistration: true` (children re-register themselves in step 3 of the pipeline).

The per-command `mcp_enabled` decision round-trips through both directions: `regenerate project` (manifest → code) renders `setup.IncludeInMCP` for `mcp_enabled: true` and nothing otherwise, and `regenerate manifest` (code → manifest) recovers it via `detectMCPMarker` during AST extraction. `mcp_enabled: false` is manifest-only, so a manifest rebuilt from scratch reads it back as absent, which also means off. The extractor still reads a deprecated `setup.ExcludeFromMCP` as `false`. The project-wide `properties.mcp.enable` and `properties.mcp.withhold` lists round-trip the same way: `regenerate project` renders them into the root's `props.MCPConfig` literal, and `regenerate manifest` reads them back. See the [MCP reference on choosing what an agent can run](../../../reference/cli/mcp.md#choosing-what-an-agent-can-run) and the [opt-in spec](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0232-mcp-exposure-is-opt-in).

### 7. Templating (`templates/`)

We use Go's `text/template` engine to render code. Templates are stored as string constants (or embedded files) to ensure the binary is self-contained.

- `command.go.tmpl`: The registration boilerplate.
- `main.go.tmpl`: The implementation stub.
- `main_test.go.tmpl`: Unit test scaffolding.

#### The Feature Catalogue (`templates/feature_catalogue.go`)

`templates.Catalogue()` is the ordered table of every scaffoldable feature,
**derived from the feature registry and the feature descriptions** rather than
written out (spec 0199 D6, spec 0227 D5): a snapshot of `features.Default()`
joined by ID with `templates.Descriptions`, narrowed to the kinds a generated
project may select (`builtin`, `forge`, `link`). Each row is the framework's own
`props.FeatureDescriptor`, so the three facts the generator needs cannot drift
from the package that declares the feature:

- **`ID`**: the config/manifest string (e.g. `ai`);
- **`ConstName`** and **`ConstPackage`**: the exported Go identifier as it
    appears in generated source and the package that declares it (`AiCmd` in
    `pkg/props`, `GitlabFeature` in `pkg/setup/forge`). `mcp` yields `McpCmd`,
    so the name is carried rather than computed;
- **`Default`**: the framework default-enabled state, the same field
    `props.SetFeatures` resolves from.

Both directions of feature handling read this one derivation: the
`props.SetFeatures(...)` renderer emits toggles from it, and the manifest scanner
(`extractFeaturesFromSetFeatures`) reads toggles back through it. The catalogue
is complete because the templates package blank-imports every forge and holds
a description of each link it offers; a downstream tool's own registrations are
a different kind and are not GTB's to scaffold. The table was hand-written, and guarded against the
registry by a test that proved two tables agreed, until the registry stopped
sealing on read; a snapshot can be taken at any time, so the second table went.

`keychain` and `mcp` are in the catalogue as **link kinds** (`props.KindLink`,
declared by `pkg/setup/keychain` and `pkg/mcp`; spec 0199 OQ3, spec 0202): a
feature whose only effect is a blank import. The generator writes every such
*framework link* the same way (`templates.FrameworkLinks`, `SkeletonLink`): the
artefact is `cmd/<name>/<id>.go`, a `main`-package file whose only statement is
the blank import of the package the descriptor names. The manifest's entry, or
the link's default when there is none, decides whether the file exists; the
shared sync writes or removes it; the renderer and the scanner skip link kinds;
and the from-scratch recovery reads the file, recording a delta entry when its
presence disagrees with the default. The two links differ in that default: the
keychain declares none (its entry is what turns it on, and generation selects
it as a policy), while `mcp` defaults on, so a manifest that says nothing links
it and `mcp: false` is the delta.

The generator offers `mcp` and `keychain` **without linking them** (spec 0227
D3). Each has a description package, `pkg/mcp/feature` and
`pkg/setup/keychain/feature`, which holds the descriptor and a
`scaffold.Feature` and imports nothing beyond `pkg/props` and `pkg/scaffold`.
The link package registers that same descriptor value, and
`TestDescriptions_EqualWhatTheLinksRegister` holds the two together. Where the
registry and a description both hold an ID, the description's row is the one
the catalogue keeps. `gtb` itself still carries both features, because it uses
them, but it links them from `cli/cmd/gtb` and not through the generator;
`TestTheGeneratorDoesNotLinkTheFeaturesItOffers` guards that.

A `scaffold.Feature` (`pkg/scaffold`) is the data a feature hands the generator:
its descriptor, the options an author may choose, each with a closed set of
choices, and a `Spec` for given option values. A `Spec` names the root commands
the feature adds, the files it owns, the constants the generated root declares
and the `props.Tool` fields it sets. `scaffold.CheckValues` refuses an option
or a value the feature does not take, and `Spec.Validate` refuses a spec the
generator could not write: a constant that is not an identifier, a field value
with other than one source, or a file outside the project.

The generator renders the spec of each enabled described feature (spec 0227
D5, D7):

- **Constants** are declared at the top of `pkg/cmd/root/cmd.go`. They are
    constants rather than variables, so `-ldflags -X` cannot change them. An
    external command's import alias steps clear of them, as it does of the
    root's other names.
- **Tool fields** become `props.Tool` struct literals. A literal several
    sources write is merged per sub-field, so a feature's `MCP.Mode` and the
    generator's own `MCP.Withhold` share one `props.MCPConfig`.
- **Files** are written at generation. On regeneration they are written while
    the feature is enabled and removed, with any directory they leave empty,
    when it is not. A `.gtb/ignore` rule keeps a file either way.
- **Commands** join the built-ins' names in the guard that refuses a project
    command a feature would shadow, so `gtb generate command mcp` is refused
    while mcp is enabled, and the hint names the feature to disable.

Two features may not claim one constant, file, command or sub-field, and a
feature may not claim a built-in's command: the generator refuses the project
with `ErrSpecConflict` before writing anything.

A feature's **options** are stored on its entry in `properties.features`, under
`options`, and only where they differ from the option's default (spec 0227 D6).
An entry that carries options is kept whatever its state, and the toggles carry
them across, so disabling a feature keeps its options for when it is enabled
again. `ValidateManifest` refuses an option for a feature that takes none, an
option the feature does not take, and a value outside its choices. The spec is
rendered at the stored values over the defaults. `--feature-option` on generate
and `gtb set features.<feature>.<option>` are the two ways in
(`feature_options.go`).
The wizard gives each feature that takes options a page of its own, built from
its description and shown while the feature is selected, and records only an
answer that differs from the default. A `--feature-option` given with the
wizard is the page's starting value, so the answer on the page wins.

A from-scratch `regenerate manifest` **recovers** the options from the root
(`feature_options_recover.go`). For each enabled feature it renders every
non-default choice and keeps the one whose additions over the default rendering
(constants and `props.Tool` sub-field values) the root states in full. A
disabled feature's options are not in the code, so they are not recoverable
and the rebuilt manifest omits them. The MCP publication mode is the first
option: `MCP: props.MCPConfig{Mode: props.MCPDirect}` recovers as the `mcp`
feature's `mode: direct`. A manifest that still sets the old
`properties.mcp.mode` is refused on read with `ErrMCPModeMoved` (spec 0227 D8).

A link can also be **opt-in** (`OptIn: true`, spec 0227 D4). It still declares
`Default: true`, so a tool that carries its file has it on at run time, but the
generator treats it as off when the manifest is silent and never preselects it.
`FeatureDescriptor.GeneratedByDefault` is the generator's reading of the default,
`Default && !OptIn`. Every generator reader uses it: preselection, the default a
manifest entry is compared with, and the from-scratch recovery.

The same pattern carries the chat providers and forge adapters
(`adapters.go`, spec 0194): `cmd/<name>/chat.go` blank-imports the modules for
the manifest's `chat.providers`, gated on the `ai` feature, and
`cmd/<name>/forge.go` the adapters for the enabled forge features. Both are
derived, never authored: `chatModulesFor` and `forgeModules` read the framework's
own tables (`chat.ProviderModule`, `forge.ModuleFor`), and
`syncAdapterFiles` rewrites both on every regenerate. A manifest with no
`chat:` block and `ai` enabled is a project older than the block; the sync
records `DefaultChatProviders()` into it first, so the tool keeps every
provider it had.

Each file also carries an `init` that declares what it links as link-kind
features, one per name rather than one per module
([#81](https://gitlab.com/phpboyscout/go-tool-base/-/issues/81)):

```go
func init() {
    props.DeclareLinks(props.ChatLinkPrefix, "claude", "codex-local")
}
```

The import is what puts the SDK in the binary; the declaration is what tells
the running tool the author's choice within it. A module registers every
provider it carries (`chat-anthropic` registers `claude` and `claude-local`),
so without the declaration `doctor` could only report the widest reading,
five providers for a tool whose author chose two. With it, `chat.LinkedProviders`
and `forge.Unlinked` answer from the feature set: a name declared but not
registered is reported as a build mistake, and a name registered but not
declared is not one of the tool's providers. A tool declaring no links at all
(a hand-wired one, or `gtb` itself, which links everything) is still read from
the toolkit registries alone.

On a from-scratch manifest rebuild `recoverChatProviders` reads the
`DeclareLinks` call out of `chat.go` and recovers the exact choice. A file
older than the declaration has only its imports, so recovery falls back to
every provider the imported modules register.

### 7a. The scaffold's `go.mod` (`gomod_seed.go`, `gomod/`)

`go.mod` is edited in place, never rendered from a template
([spec 0200](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0200-the-generator-owns-the-scaffolds-go-mod-requirements)).
After every generated Go file is on disk, `seedGoMod` scans the tree's imports
and, through `gomod.Seed` (`x/mod/modfile`), adds a `require` line for each
module the running `gtb` knows a version for: the framework at the manifest's
`version.gtb`, an estate toolkit module (`gitlab.com/phpboyscout/go/<name>`)
or any other module named in `gtb`'s own build info, which is the version
`gtb` was built and tested against. A line that is already there is left at
whatever version it holds; a line for a forge or chat adapter whose import
has gone (`disable gitlab`) is dropped; a module nothing knows a version for
is left for tidy. The development `replace` under `GTB_FRAMEWORK_REPLACE` is
one more edit, recognised on the way out by the comment it carries.

`go mod tidy` stays the owner of the result. Where Go is on `PATH` it runs as
before and fills what only the toolchain can, the indirect lines and `go.sum`;
the seeded lines are what it would keep, so a tidied scaffold regenerated and
tidied again is byte-identical. Where Go is absent, the seed is what makes
the emitted `go.mod` valid: before this a regenerate re-rendered the file from
a template with no `require` block, and `--no-verify` left a module with no
dependencies declared. Why tidy is shelled out to rather than reimplemented is
recorded in the spec: `golang.org/x/mod` ships no loader or MVS by design, and
the one project that simulated MVS for real `go.mod` files gave it up for
`go list -m`.

`gomod.Floors` is the compatibility baseline a `gtb` version declares: a
present line below its floor is raised on regenerate and the run says so. It
is empty today and is edited in the change that bumps the dependency it
protects.

The seed's departure from "a present line is left alone" is the modules the
generator owns. The framework itself is the first floor: the regenerated code
is written against the running gtb's version, so a `go-tool-base` line below
it is raised (a v0.42.0 project regenerated by a newer gtb otherwise failed
typecheck on the framework symbols the new templates use until the author ran
`go get` by hand). `gomod.LockstepFloors` then marks each forge and chat
adapter, keychain and signing link the running gtb knows a version for as a
floor, so a line below it is raised on regenerate (spec 0200 D9). The adapters implement the
framework's interfaces and move with it; a v0.42.0 project's `forge-gitlab`
pin otherwise failed to compile against the framework it had just been
regenerated for ([#87](https://gitlab.com/phpboyscout/go-tool-base/-/issues/87)).
The seed also drops the pre-phase-4 `tool` directives (`legacyTools`, #86).

### 8. Custom Template Overlays (`templatesource*.go`)

Beyond the embedded skeleton, operators can layer **custom template overlays** from a local folder or a git repo. The generator walks every file in a source and renders it through `text/template` to the **identical relative path**: a new path adds a file; a path that also exists in the skeleton is overwritten (user wins). The two reserved root meta files (`README.md` and `gtb-template.yaml`) are excluded from rendering.

| File | Responsibility |
|------|----------------|
| `templatesource.go` | The descriptor (`gtb-template.yaml`), the versioned metadata-only `TemplateContractData`, the restricted `overlayFuncMap`, write-path containment (`containedOutputPath`), the protected-path denylist (`isProtectedOverlayPath`), the alias→paths suppression map, and `renderOverlay` |
| `templatesource_fetch.go` | Resolving a source to a readable tree: local folder direct, git via the XDG `@<sha>` cache; offline cold-cache-for-override errors clearly |
| `templatesource_clone_real.go` | The production git clone, wired on `pkg/vcs/repo` (provider-aware auth, inert fetch) and injected via `EnableRealTemplateClone` |
| `templatesource_apply.go` | Layering sources in manifest order (last-writer-wins), per-source hashes, local-drift warning, stranded-suppressed cleanup |
| `templatesource_validate.go` | `ValidateTemplateSource` (type/location/ref/SHA), wired into `ValidateManifest` |
| `templatesource_spec.go` | Parsing the CLI `<src>@<ref>` spec and inferring local vs git |
| `templatesource_manage.go` | The `gtb template add/update/remove/list` manifest-edit + regenerate operations (with add rollback on a rejected overlay) |

The consumer manifest's `properties.templates:` block is **provenance + pinning only**: `{name, type, location, ref, resolved, fingerprint, hashes}` per source. Suppression behaviour (`replaces:`) lives with the template set in its `gtb-template.yaml`, not in the consumer manifest. A git source records the resolved commit SHA for byte-stable `regenerate`; a local source records a content fingerprint and `regenerate` warns on drift.

The overlay deliberately steps outside the escape-at-known-sites model. See the threat model in [Template Security](../../../development/template-security.md#custom-template-overlays-a-different-threat-model) and the how-to [Author and Apply Custom Template Overlays](../../../how-to/custom-templates.md).

## When gtb calls a model

gtb spends no money unless someone asked it to
([spec 0211](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0211-ai-generation-is-an-explicit-choice),
[#137](https://gitlab.com/phpboyscout/go-tool-base/-/work_items/137)). Each
generator decides once per run, in this order, and the first rung that answers
wins:

1. `--no-ai`: no model.
2. `--ai`, `--prompt`, `--script`, or `regenerate --update-docs`: a model.
3. `generator.ai` in the project's manifest, when set: the project's recorded
   choice, written by the project wizard or `gtb set generator.ai`.
4. `generator.ai: true` in the person's own config (`~/.gtb/config.yaml`), or
   `GTB_GENERATOR_AI=true` in their environment. Not read under `--ci` or `CI=true`, so a pipeline never pays on
   someone's personal default. The manifest is the project's committed choice
   and is read there.
5. Otherwise no model.

`ai.provider` is not on the list. Naming a provider is not consent to spend on
it; it, `--provider` and `--model` only pick the model once one
is wanted. A run that passes `--provider` without asking logs a warning naming
`--ai`.

`regenerate` keeps the rule from
[#35](https://gitlab.com/phpboyscout/go-tool-base/-/issues/35): it is a
deterministic rewrite, so only the run's own `--ai` or `--update-docs` lets it
near a model.

## Development Workflows

### Adding a New Flag Type

1.  Update `cli/pkg/generator/manifest.go` to support the new type in the `ManifestFlag` struct.
2.  Update `cli/pkg/generator/manifest_update.go` if the new type affects the `ManifestCommandUpdate` struct or `updateCommandRecursive` logic.
3.  Update `cli/pkg/generator/templates/command.go` to map the type to the corresponding Cobra method (e.g., `Flags().DurationVar`).
4.  Update `cli/pkg/generator/ast.go` if the flag needs to be injectable into existing ASTs (complex types might need special handling).

### Debugging AST Issues

If the generator fails to modify a file correctly:

1.  Enable debug logging: `go run main.go --debug ...`
2.  Inspect the `ast.go` logic. The most common issues are:
    -   Target function not found (naming mismatch).
    -   Import aliases interfering with type resolution.
    -   Syntax errors in the source file preventing parsing.

## Testing

The generator relies heavily on **integration tests** that simulate a real filesystem using `afero.MemMapFs`.

The `pipeline_test.go` file provides two shared helpers:

- `setupTestProject(t, path)`: scaffolds a minimal in-memory project via `GenerateSkeleton` with a mocked `runCommand` and a `config.NewFilesContainer` so AI config resolution does not panic.
- `generateCmd(t, p, path, name, parent)`: pre-creates a doc stub at the correct nested path (e.g. `docs/commands/start/stop/index.md`) before calling `Generate`. This prevents `handleDocumentationGeneration` from making live AI API calls that would hang tests.

```go
func TestGenerateCommand(t *testing.T) {
    t.Setenv("GTB_NON_INTERACTIVE", "true")

    path := "/work"
    p := setupTestProject(t, path)

    generateCmd(t, p, path, "mycmd", "root")

    exists, _ := afero.Exists(p.FS, filepath.Join(path, "pkg/cmd/mycmd/cmd.go"))
    assert.True(t, exists)
}
```

---

## Ignore File (`.gtb/ignore`)

The generator supports a `.gtb/ignore` file in the project's `.gtb/` directory (alongside `manifest.yaml`). Files matching ignore patterns are skipped during generation and regeneration. The generator will not write them or prompt to overwrite. However, their current on-disk content is still hashed and recorded in the manifest for tracking.

### Format

The ignore file uses gitignore-like syntax:

```
# Comments start with #
# Blank lines are ignored

# Ignore specific files
justfile
Dockerfile

# Ignore by extension (matches any directory)
*.yml

# Ignore entire directories
.github/**

# Re-include a specific file (negation)
!.github/workflows/release.yml

# Path-anchored patterns
.github/workflows/test.yml
```

### Pattern Types

| Pattern | Matches | Example |
|---------|---------|---------|
| `justfile` | Exact filename (any directory) | `justfile`, `sub/justfile` |
| `*.yml` | Extension glob (any directory) | `foo.yml`, `.github/workflows/test.yml` |
| `.github/**` | Everything under directory | `.github/CODEOWNERS`, `.github/workflows/release.yml` |
| `.github/workflows/release.yml` | Exact path (anchored) | Only `.github/workflows/release.yml` |
| `!pattern` | Negation: re-includes a previously excluded file | `!.github/CODEOWNERS` |

### Behaviour

- Patterns are evaluated top-to-bottom; later patterns override earlier ones
- Negation (`!`) re-includes a file excluded by an earlier pattern
- Missing `.gtb/ignore` file is valid: no files are ignored (fully backwards compatible)
- The Force flag does **not** override ignore rules: ignored files stay ignored
- Ignored files that exist on disk have their hash recorded in the manifest
- Ignored files that don't exist on disk are skipped silently (no hash recorded)

### Use Cases

- **Customised CI workflows**: Ignore `.github/**` after replacing workflows with your own
- **Custom build files**: Ignore `justfile` or `Makefile` after heavy customisation
- **Selective protection**: Ignore `.github/**` but keep `!.github/workflows/release.yml` managed by the generator

---

### Key Test Files

| File | Purpose |
|---|---|
| `pipeline_test.go` | `CommandPipeline` behaviour, child re-registration, `SkipRegistration`, manifest hash consistency |
| `regenerate_test.go` | End-to-end `RegenerateProject` including help config preservation |
| `recursive_test.go` | `ManifestCommandUpdate` round-trips via `updateCommandRecursive` |
| `ast_test.go` | AST injection correctness |
