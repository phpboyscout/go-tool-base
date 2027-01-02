# Code Generation Flows

This document maps the complete call graphs for all generation and regeneration commands, identifies where their codepaths intersect, and explains the architectural intent behind shared vs. command-specific logic.

---

## Combined Call Graph

The diagram below shows all four commands simultaneously. There are three shared subgraphs: **Shared root/cmd.go rendering** (intersection of `generate project` and `regenerate project`), **Shared skeleton template files** (intersection of `generate project` and `regenerate project`), and **Shared command pipeline** (intersection of `generate command` and `regenerate project`). `regenerate manifest` has an entirely independent pipeline.

```mermaid
flowchart TD
    %% ── Entrypoints ──────────────────────────────────────────────
    GP(["generate project"])
    GC(["generate command"])
    RP(["regenerate project"])
    RM(["regenerate manifest"])

    %% ── generate project (unique) ────────────────────────────────
    subgraph GENPRO ["generate project"]
        GP_VOP["SkeletonOptions.ValidateOrPrompt()\nrunWizard()"]
        GP_RUN["SkeletonOptions.Run()"]
        GenSkel["GenerateSkeleton()"]
        SkelGo["generateSkeletonGoFiles()\ncmd/main.go · version.go"]
        GP_LOADHASH["loadProjectFileHashes()\n.gtb/manifest.yaml → storedHashes"]
        SkelMani["writeSkeletonManifest(fileHashes)\n.gtb/manifest.yaml  (commands: [] · Hashes: {…})"]
    end

    %% ── generate command (unique) ────────────────────────────────
    subgraph GENCMD ["generate command"]
        GC_VOP["CommandOptions.ValidateOrPrompt()\nrunInteractivePrompt()"]
        GC_RUN["CommandOptions.Run()"]
        Gen["Generate()"]
        GC_PREP["verifyProject()\nprepareAndVerify()\nresolveGenerationFlags()\nprepareGenerationData()"]
        AI["processAIGeneration()\nverifyAndFixProject()\n(optional)"]
    end

    %% ── regenerate project (unique) ──────────────────────────────
    subgraph REGPRO ["regenerate project"]
        RP_RUN["ProjectOptions.Run()"]
        RepGen["RegenerateProject()"]
        RRC_PREP["regenerateRootCommand()\n└ buildSkeletonSubcommands()"]
        RCREC["regenerateCommandRecursive()\nsetupCommandConfig()\nprepareRegenerationData()\nresolveGenerationFlags()\nprepareGenerationData()"]
        REGEN_SKEL["regenerateSkeletonFiles()\n└ persistProjectHashes()\n.gtb/manifest.yaml ← Hashes: {…}"]
    end

    %% ── regenerate manifest (unique) ─────────────────────────────
    subgraph REGMANI ["regenerate manifest"]
        RM_RUN["ManifestOptions.Run()"]
        RepMani["RegenerateManifest()"]
        SCAN["scanCommands() · scanRecursive()\nextractCommandMetadata()\nextractProjectProperties()"]
        BTREE["buildCmdTree()"]
        UMANI_RM["updateManifest()\n(full rebuild from source)"]
    end

    %% ── Shared root rendering ─────────────────────────────────────
    subgraph ROOTSHARED ["◈  Shared root/cmd.go rendering"]
        BSRD["buildSkeletonRootData(manifest, subcommands)\n· Properties incl. Help\n· ReleaseSource\n· Features · Subcommands"]
        SKELROOT["templates.SkeletonRoot(SkeletonRootData)\n→ pkg/cmd/root/cmd.go"]
    end

    %% ── Shared skeleton template files ───────────────────────────
    subgraph SKELSHARED ["◈  Shared skeleton template files"]
        SKELTMPL["generateSkeletonTemplateFiles(storedHashes)\ngo.mod · config.yaml · CI assets"]
        RENDER["renderAndHashSkeletonTemplate()\n· checks stored hash before write\n· returns hash of written content"]
    end

    %% ── Shared command pipeline ───────────────────────────────────
    subgraph SHARED ["⬡  Shared command pipeline  (generate command + regenerate project)"]
        PERF["performGeneration()"]
        GCF["GenerateCommandFile()\n├ generateRegistrationFile() → cmd.go\n│  └ resolveCommandFileConflict()\n├ handleExecutionFile() → main.go\n│  └ ensureHookStubs() if exists\n└ handleInitializerFile() → init.go"]
        POST["postGenerate()\n↳ CommandPipeline.Run()"]
        PIPE["CommandPipeline steps\n1. generateAssetFiles()  (if WithAssets)\n2. registerSubcommand() + updateParentCmdHash()\n3. reRegisterChildCommands()\n4. updateManifest()\n5. handleDocumentationGeneration()"]
    end

    %% ── Edges ────────────────────────────────────────────────────
    GP --> GP_VOP --> GP_RUN --> GenSkel
    GenSkel --> SkelGo & GP_LOADHASH & SkelMani
    GP_LOADHASH --> SKELTMPL
    GenSkel -->|"SkeletonConfig\n(user input)"| BSRD

    GC --> GC_VOP --> GC_RUN --> Gen --> GC_PREP --> AI --> PERF

    RP --> RP_RUN --> RepGen --> RRC_PREP --> RCREC --> PERF
    RepGen --> REGEN_SKEL
    REGEN_SKEL --> SKELTMPL
    RRC_PREP -->|"Manifest\n(all fields)"| BSRD
    RCREC -->|"recurse for\neach subcommand"| RCREC

    RM --> RM_RUN --> RepMani --> SCAN --> BTREE --> UMANI_RM

    BSRD --> SKELROOT
    SKELTMPL --> RENDER

    PERF --> GCF --> POST --> PIPE

    %% ── Styles ───────────────────────────────────────────────────
    style SHARED fill:#dbeafe,stroke:#2563eb,color:#1e3a5f
    style ROOTSHARED fill:#e0f2fe,stroke:#0284c7,color:#0c4a6e
    style SKELSHARED fill:#ecfdf5,stroke:#059669,color:#064e3b
    style GENPRO fill:#f0fdf4,stroke:#16a34a,color:#14532d
    style GENCMD fill:#fefce8,stroke:#ca8a04,color:#713f12
    style REGPRO fill:#fff7ed,stroke:#ea580c,color:#7c2d12
    style REGMANI fill:#fdf4ff,stroke:#9333ea,color:#3b0764
    style GP fill:#f0fdf4,stroke:#16a34a,color:#14532d
    style GC fill:#fefce8,stroke:#ca8a04,color:#713f12
    style RP fill:#fff7ed,stroke:#ea580c,color:#7c2d12
    style RM fill:#fdf4ff,stroke:#9333ea,color:#3b0764
```

---

## Entrypoints

| Command | Package | Cobra handler | Generator method |
|---|---|---|---|
| `generate project` | `cli/pkg/cmd/generate/project.go` | `SkeletonOptions.Run()` | `GenerateSkeleton()` |
| `generate command` | `cli/pkg/cmd/generate/command.go` | `CommandOptions.Run()` | `Generate()` |
| `regenerate project` | `cli/pkg/cmd/regenerate/project.go` | `ProjectOptions.Run()` | `RegenerateProject()` |
| `regenerate manifest` | `cli/pkg/cmd/regenerate/manifest.go` | `ManifestOptions.Run()` | `RegenerateManifest()` |

### Dry run

`--dry-run` is a persistent flag on `regenerate` and is honoured by **both**
subcommands:

- `regenerate project --dry-run` previews the file operations it would perform.
- `regenerate manifest --dry-run` rebuilds the manifest in memory and prints a
  unified diff of `.gtb/manifest.yaml` **without writing it** (`previewManifest`).

---

## Shared Intersections

There are two distinct shared codepaths: one for the root command file and one for individual command files.

### Root command: `buildSkeletonRootData`

Both `generate project` and `regenerate project` render `pkg/cmd/root/cmd.go` via the same Jennifer template (`templates.SkeletonRoot`). The data for that template is now built through a shared helper `buildSkeletonRootData` (`regenerate.go`) that maps all manifest fields (including help channel configuration) to a complete `SkeletonRootData`:

```
generate project                              regenerate project
  generateSkeletonGoFiles()                     regenerateRootCommand()
    │                                             └─ buildSkeletonSubcommands()
    │  (SkeletonConfig — user input)              │
    └──────────────────────────────────────────►  buildSkeletonRootData(manifest, subcommands)
                                                     · Properties.Name / Description
                                                     · Properties.Features → Disabled/EnabledFeatures
                                                     · Properties.Help → HelpType / SlackChannel / …
                                                     · ReleaseSource → Provider / Org / Repo / Host
                                                     · subcommands ([] on first creation)
                                                  └─ templates.SkeletonRoot(data)
                                                     → pkg/cmd/root/cmd.go
```

Both paths call `templates.SkeletonRoot` with data from `buildSkeletonRootData`; the only difference is the upstream source: `SkeletonConfig` (user input at creation time) on the left, the persisted `Manifest` on the right.

| Field | `generate project` source | `regenerate project` source |
|---|---|---|
| `Name`, `Description` | `SkeletonConfig` | `Manifest.Properties` |
| `ReleaseProvider`, `Org`, `RepoName`, `Host`, `Private` | `SkeletonConfig` | `Manifest.ReleaseSource` |
| `DisabledFeatures`, `EnabledFeatures` | `SkeletonConfig.Features` | `Manifest.Properties.Features` |
| `HelpType`, `SlackChannel`, `SlackTeam`, `TeamsChannel`, `TeamsTeam` | `SkeletonConfig` | `Manifest.Properties.Help` |
| `Subcommands` | _(empty, no commands at creation)_ | Built from `Manifest.Commands` |

All fields are now correctly propagated through regeneration. Previously `regenerateRootCommand` omitted the five help fields, silently zeroing them on every `regenerate project` run.

---

### Command files: `performGeneration` → `CommandPipeline`

This is the second intersection. Every command that writes individual command files flows through this pair:

```
performGeneration(ctx, cmdDir, data)             [commands.go]
  └─ GenerateCommandFile(ctx, cmdDir, data)       [files.go]
       ├─ generateRegistrationFile()   → cmd.go   (Jennifer AST → Go source)
       │    └─ resolveCommandFileConflict()  → guards user-modified files
       ├─ handleExecutionFile()        → main.go  (create new OR inject stubs into existing)
       │    └─ ensureHookStubs()
       └─ handleInitializerFile()      → init.go  (create, or delete when WithInitializer is off and the file is still as gtb wrote it)

postGenerate(ctx, data, cmdDir)                   [commands.go]
  └─ CommandPipeline.Run()                         [pipeline.go]
       ├─ Step 1: generateAssetFiles()             → assets/  (fatal — only when WithAssets)
       ├─ Step 2: registerSubcommand()             → injects AddCommand into parent cmd.go
       │          updateParentCmdHash()            → refreshes parent's hash in manifest
       ├─ Step 3: reRegisterChildCommands()        → re-injects existing children after overwrite
       ├─ Step 4: updateManifest()                 → writes .gtb/manifest.yaml  (advisory)
       └─ Step 5: handleDocumentationGeneration()  → generates or updates docs  (advisory)
```

Steps 1 (asset files) is **fatal** (a failure stops the pipeline. Steps 2–5 are **advisory**) failures are logged as warnings and accumulated in `PipelineResult.Warnings` rather than aborting the run.

Step 5 places each page according to the project's `docs_layout` (a manifest-only property: `diataxis` for new projects, `flat` for legacy ones): commands under `docs/reference/cli/`, packages under `docs/explanation/components/`. The `module_published` property (set by `generate docs --public-api`) selects pkg.go.dev vs a local `go doc` hint for the package API reference. See [Documentation Layout (Diátaxis)](../explanation/concepts/documentation-layout.md).

**`generate command`** calls `performGeneration` once (for the single target command) then `postGenerate`.

A command's argument names (`--arg-name`, recorded as `arg_names`) are checked against its validator after the flags and the manifest are merged, before any file is written. So a re-run that shrinks `--args` below the recorded names is refused, and `--clear-arg-names` drops them. `regenerate project` and `generate add-flag` make the same check on the recorded names.

**`regenerate project`** calls `regenerateCommandRecursive` which calls `performGeneration` then `postGenerate` for every command in the manifest tree, depth-first.

**`regenerate manifest`** does **not** call `performGeneration` or `postGenerate`. It only scans source files and writes `manifest.yaml`.

**`generate project`** does **not** call `performGeneration` or `postGenerate`. It writes a full project skeleton and an empty manifest. Individual commands are added afterwards via `generate command`.

---

## Key Types

| Type | File | Purpose |
|---|---|---|
| `CommandPipeline` | `pipeline.go` | Owns the ordered post-generation steps shared by both `generate command` and `regenerate project`. Constructed with `newCommandPipeline(g, opts)` and executed via `Run()`. |
| `PipelineOptions` | `pipeline.go` | Controls which steps run: `SkipAssets`, `SkipDocumentation`, `SkipRegistration`. Zero value enables all steps. |
| `PipelineResult` | `pipeline.go` | Returned by `Run()`. Contains `Warnings []StepWarning`: a slice of non-fatal step failures the caller can inspect. |
| `ManifestCommandUpdate` | `manifest_update.go` | Struct passed to `updateCommandRecursive` carrying all fields for a manifest command entry. Replaces a 14-parameter function signature. |
| `CommandContext` | `context.go` | Value type holding the fully resolved config for a single command invocation. Used by `reRegisterChildCommands` to construct child generators without the bare-`Config` foot-gun. |

---

## Unique Code by Command

### `generate project`: only path

| Function | File | Purpose |
|---|---|---|
| `runWizard()` | `cli/pkg/cmd/generate/project.go` | Multi-stage huh form: project basics, git config, help config |
| `GenerateSkeleton()` | `skeleton.go` | Top-level orchestrator: loads stored hashes, writes Go files + template files, persists manifest with hashes |
| `generateSkeletonGoFiles()` | `skeleton.go` | Renders `main.go`, `version.go`, `root/cmd.go` via Jennifer |
| `loadProjectFileHashes()` | `skeleton.go` | Reads existing manifest and returns its top-level `Hashes` map (empty map on first run) |
| `writeSkeletonManifest(fileHashes)` | `skeleton.go` | Creates the initial `manifest.yaml` with empty `commands: []` and the written file hashes |
| `splitRepoPath()` | `skeleton.go` | Parses `org/repo` format from repo flag |
| `releaseProviderForHost()` | `skeleton.go` | Maps host string to GitHub or GitLab provider |
| `resolveGoVersion()` | `skeleton.go` | Detects Go toolchain version for `go.mod` |

### `generate command`: only path

| Function | File | Purpose |
|---|---|---|
| `runInteractivePrompt()` | `cli/pkg/cmd/generate/command.go` | Multi-stage huh wizard: main config, flag definitions, AI prompt |
| `checkProtection()` | `commands.go` | Refuses to generate over a command whose `cmd.go` a `.gtb/ignore` rule covers |
| `processAIGeneration()` / `handleAIGeneration()` | `commands.go` | Calls AI API to generate RunX implementation |
| `startAIGeneration()` / `resolveInput()` | `commands.go` | Resolves prompt source and executes AI request |
| `verifyAndFixProject()` | `commands.go` | Post-generation lint/test verification loop with AI fixes |

### `regenerate project`: only path

| Function | File | Purpose |
|---|---|---|
| `RegenerateProject()` | `regenerate.go` | Reads manifest, regenerates root + all commands + skeleton template files |
| `regenerateRootCommand()` | `regenerate.go` | Re-renders `pkg/cmd/root/cmd.go` via `buildSkeletonRootData` + `SkeletonRoot` |
| `buildSkeletonRootData()` | `regenerate.go` | Maps all manifest fields (incl. `Properties.Help`) to `SkeletonRootData`: the authoritative manifest → root data builder |
| `buildSkeletonSubcommands()` | `regenerate.go` | Builds `[]SkeletonSubcommand` from manifest commands for root template |
| `regenerateCommandRecursive()` | `regenerate.go` | Depth-first traversal calling `performGeneration` + `postGenerate` per command |
| `setupCommandConfig()` | `regenerate.go` | Populates generator config from a manifest command entry |
| `prepareRegenerationData()` | `regenerate.go` | Builds `CommandData` from manifest (flags, options, metadata) |
| `regenerateSkeletonFiles()` | `regenerate.go` | Reconstructs skeleton template data from manifest, calls `generateSkeletonTemplateFiles`, merges hashes |
| `persistProjectHashes()` | `regenerate.go` | Reads current manifest, sets `Hashes` field, writes it back to disk |

### `regenerate manifest`: only path

| Function | File | Purpose |
|---|---|---|
| `RegenerateManifest()` | `manifest_scan.go` | Scans `pkg/cmd` and rebuilds `manifest.yaml` from source files |
| `scanCommands()` / `scanRecursive()` | `manifest_scan.go` | Walks directory tree discovering command packages |
| `extractCommandMetadata()` | `ast_extract.go` | AST-parses each `cmd.go` to recover name, flags, aliases, etc. |
| `extractProjectProperties()` | `ast_extract.go` | AST-parses `root/cmd.go` to recover tool name, description, release config |
| `linkParentChild()` / `buildCmdTree()` | `manifest_scan.go` | Reconstructs the command hierarchy from flat scan results |

---

## Shared Functions Reference

These functions are called by more than one command path.

| Function | File | Called by |
|---|---|---|
| `verifyProject()` | `generator.go` | generate command, regenerate project |
| `resolveGenerationFlags()` | `commands.go` | generate command, regenerate project |
| `parseFlags()` | `commands.go` | generate command, regenerate project |
| `loadFlagsFromManifest()` | `manifest_query.go` | generate command, regenerate project |
| `syncConfigWithCommand()` | `manifest_query.go` | generate command, regenerate project |
| `prepareGenerationData()` | `commands.go` | generate command, regenerate project |
| `categorizeFlags()` | `commands.go` | generate command, regenerate project |
| `convertFlagsToTemplate()` | `commands.go` | generate command, regenerate project |
| `resolveAncestralFlags()` | `commands.go` | generate command, regenerate project |
| `shouldOmitRun()` | `files.go` | generate command, regenerate project |
| `performGeneration()` | `commands.go` | generate command, regenerate project |
| `GenerateCommandFile()` | `files.go` | generate command, regenerate project |
| `generateRegistrationFile()` | `files.go` | generate command, regenerate project |
| `resolveCommandFileConflict()` → `resolveConflict()` | `hash.go` / `conflict.go` | generate command, regenerate project |
| `handleExecutionFile()` | `files.go` | generate command, regenerate project |
| `ensureHookStubs()` | `stubs.go` | generate command, regenerate project |
| `handleInitializerFile()` | `files.go` | generate command, regenerate project |
| `postGenerate()` / `CommandPipeline.Run()` | `commands.go` / `pipeline.go` | generate command, regenerate project |
| `registerSubcommand()` | `ast.go` | generate command, regenerate project |
| `updateParentCmdHash()` | `manifest_update.go` | generate command, regenerate project |
| `reRegisterChildCommands()` | `pipeline.go` | generate command, regenerate project |
| `updateManifest()` | `manifest_update.go` | generate command, regenerate project |
| `handleDocumentationGeneration()` | `commands.go` | generate command, regenerate project |
| `loadManifest()` | `manifest.go` | generate command, regenerate project, regenerate manifest |
| `findManifestCommand()` | `manifest_query.go` | generate command, regenerate project, regenerate manifest |
| `getCommandPath()` | `ast.go` | generate command, regenerate project |
| `getParentPathParts()` | `ast.go` | generate command, regenerate project, regenerate manifest |
| `getModuleName()` | `generator.go` | generate command, regenerate project, regenerate manifest |
| `calculateHash()` | `hash.go` | generate command, regenerate project, regenerate manifest |
| `buildSkeletonSubcommands()` | `regenerate.go` | regenerate project, (generate project via SkeletonRoot) |
| `generateSkeletonTemplateFiles()` | `skeleton.go` | generate project, regenerate project |
| `renderAndHashSkeletonTemplate()` | `skeleton.go` | generate project, regenerate project |

---

## Manifest Lifecycle

```
generate project
  ├─ writeSkeletonManifest()    → creates manifest.yaml (commands: [] · Hashes: {file → sha256, …})
  └─ loadProjectFileHashes()    → reads existing Hashes before writing (detects customisations on re-run)

generate command
  └─ updateManifest()           → adds/updates a single command entry

regenerate project
  ├─ updateManifest() × N       → updates every command entry (via postGenerate in recursion)
  └─ persistProjectHashes()     → updates Manifest.Hashes with hashes of re-written skeleton files

regenerate manifest
  └─ RegenerateManifest()       → rebuilds commands list from source, preserves properties/release_source/hashes
```

The manifest is the single source of truth for `regenerate project`. It reads nothing from the filesystem except the manifest itself. `regenerate manifest` does the inverse: it reads the filesystem and reconstructs the manifest, making it a recovery tool when the manifest drifts from the code.

---

## Package Structure

The `cli/pkg/generator` package is split into focused files:

| File | Responsibility |
|---|---|
| `commands.go` | `Generate()`, preparation steps, AI generation, `postGenerate` wrapper |
| `pipeline.go` | `CommandPipeline`, `PipelineOptions`, `PipelineResult`, `reRegisterChildCommands` |
| `context.go` | `CommandContext` value type, `buildCommandContext`, `ToConfig` |
| `files.go` | `GenerateCommandFile`, `generateRegistrationFile`, `handleExecutionFile`, `handleInitializerFile`, `generateAssetFiles` |
| `stubs.go` | `ensureHookStubs`, `ensureImport` |
| `hash.go` | `calculateHash`, `resolveCommandFileConflict`, `promptOverwrite` |
| `project_files.go` | `projectFiles`: `render`, `renderTracked`, `wire`, `supply`, `cleanUp`, `cleanUpFramework`, the one place a project file is written or deleted (spec 0234). An `owner` says whose a file is: `ownedByHash`, `frameworkFile`, `starterFile`, `sharedLines`. The other files that write (the manifest, `.gtb/ignore`, the template cache, the dry run's copy) are counted in `internal/repopolicy/generator_writes_test.go`, and every program the generator starts is listed in `generator_programs_test.go` beside it |
| `read_only_fs.go` | `readOnlyFS`, the filesystem the generator itself holds: it reads, and refuses a write with `ErrOutsideGate`. `writable()` is what the gate and the named writers use. A test that prepares files through a generator writes with `g.writable()` |
| `conflict.go` | `resolveConflict` (the shared decision), `conflictDecision`, `conflictLog`, `reportConflicts`, `isNonInteractive`, `recordChildCheck` |
| `regenerate.go` | `RegenerateProject`, `regenerateCommandRecursive`, `regenerateRootCommand`, `buildSkeletonRootData`, `buildSkeletonSubcommands`, `regenerateSkeletonFiles`, `persistProjectHashes` |
| `removal.go`, `removal_plan.go`, `last_commit.go` | `Remove`, `planRemoval` (everything a removal would delete, checked before any write), `inLastCommit` |
| `manifest.go` | `Manifest` types, `loadManifest`, `MarshalYAML` implementations |
| `manifest_update.go` | `updateManifest`, `updateCommandRecursive`, `ManifestCommandUpdate`, `updateParentCmdHash` |
| `manifest_query.go` | `findManifestCommand`, `findCommandAt`, `loadFlagsFromManifest`, `syncConfigWithCommand` |
| `manifest_scan.go` | `RegenerateManifest`, `scanCommands`, `scanRecursive`, `buildCmdTree` |
| `ast.go` | AST manipulation: `registerSubcommand`, `deregisterSubcommand` |
| `ast_extract.go` | AST reading: `extractCommandMetadata`, `extractProjectProperties` |
| `skeleton.go` | `GenerateSkeleton`, `generateSkeletonGoFiles`, `generateSkeletonTemplateFiles`, `renderAndHashSkeletonTemplate`, `loadProjectFileHashes`, `writeSkeletonManifest` |
| `generator.go` | `Generator` struct, `New`, `verifyProject`, shared utilities |

---

## Key Design Observations

**There are two shared intersections, not one.** The `SkeletonRoot` template is shared between `generate project` and `regenerate project` for rendering `root/cmd.go`. The `CommandPipeline` is shared between `generate command` and `regenerate project` for rendering individual command files. These are independent intersections serving different concerns.

**`CommandPipeline` is the command-file convergence point.** Both `generate command` and `regenerate project` reach the same `performGeneration` → `CommandPipeline.Run()` sequence for every command they write. Any bug fixed or feature added in the pipeline automatically applies to both. `postGenerate` is now a thin wrapper that constructs and runs a pipeline with default options.

**Pipeline steps are explicitly ordered and independently skippable.** `PipelineOptions` allows callers to disable asset generation, documentation, or parent registration independently. This makes the pipeline usable in contexts (e.g., testing, `regenerate project`) where some steps are unwanted without branching inside shared functions.

**`reRegisterChildCommands` uses `buildCommandContext` for correctness.** Child generators are now constructed from a fully resolved `CommandContext` rather than a bare `&Config{Name, Path, Parent}`. This ensures any future `Config` field that affects registration is automatically carried through to child re-registration.

**`ManifestCommandUpdate` eliminates a 14-parameter function signature.** `updateCommandRecursive` previously took 14 positional parameters. New manifest fields now extend the struct rather than cascade through every call site.

**`buildSkeletonRootData` makes the root rendering intersection explicit.** `regenerateRootCommand` now calls `buildSkeletonRootData(manifest, subcommands)`: the single authoritative function that maps every manifest field to `SkeletonRootData`, including the five `ManifestHelp` fields (`HelpType`, `SlackChannel`, `SlackTeam`, `TeamsChannel`, `TeamsTeam`) that were previously silently dropped on every regeneration. Adding a new project-level setting to the manifest now requires updating only this one function.

**Project skeleton files are now hash-tracked and protected.** `Manifest.Hashes` (top-level `map[string]string`, keyed by relative file path) records the SHA256 of every file written by `generateSkeletonTemplateFiles`. Before overwriting any existing file, `renderAndHashSkeletonTemplate` compares the current content hash against the stored value. A mismatch means the user has customised the file: the generator prompts before overwriting and skips non-interactively. Both `generate project` (via `writeSkeletonManifest`) and `regenerate project` (via `persistProjectHashes`) update `Manifest.Hashes` after each run, so customisation state is tracked across invocations.

**One conflict resolver serves both write paths.** `resolveConflict` (`conflict.go`) is the single decision for every generated file. The skeleton walk and the per-command `cmd.go`/`init.go`/`main_test.go` alike. It returns `write`, `keep` or `ignored` plus the hash the manifest should record, and it **never returns an error**: a declined file is a skip, so the run continues to every remaining command. Before this there were two handlers, and only the skeleton one loaded `.gtb/ignore`, hinted a matchable path, or let a skip continue: the command path signalled "keep" by returning an error that unwound the whole regeneration at the first conflict (issue #13).

Precedence inside the resolver: `.gtb/ignore` first (outranking both `--force` and `--overwrite allow`), then the stored-hash comparison, then the policy prompt. A kept file retains its *stored* hash so it conflicts again next run. An **ignored** file keeps its stored hash too, and this is the part that changed in spec 0188 D9: it used to be refreshed from disk, which adopted the developer's edit as the new baseline, so `ignore add` → regenerate → `ignore remove` → regenerate destroyed the edit with no conflict and no prompt. `reportConflicts` prints one end-of-run summary naming what was kept, with the `gtb ignore add <path>` remedy, and counting what a rule already covered. Keeping is exit 0.

**A rule blocks rendering, not wiring.** `IsIgnored` answers only the render question: may the generator rewrite this file from source, and every existing call site keeps that meaning. The localised writers (`registerSubcommand`, `deregisterSubcommand`, `reRegisterChildCommands`, `ensureHookStubs`, `handleExecutionFile`) instead ask `IsSealed` through the gate (`projectFiles.sealed`, `projectFiles.wire`), because the cost of refusing *them* lands on the program: an unregistered subcommand still compiles and is simply absent from the built CLI, and a missing hook stub leaves `cmd.go` calling a function `main.go` never defines. `RuleState` (`managed`/`ignored`/`sealed`) is the resolved tier, parsed from a `.gitattributes`-style trailing attribute, and trailing tokens are only attributes when *every* one is known, so a pattern containing a space still parses as one pattern (spec 0188).

**The conflict prompt is TTY-guarded.** `promptOverwrite` (`hash.go`) resolves a conflict by policy: `--overwrite=allow`/`deny` short-circuit, and the default `ask` degrades to *skip* whenever the run is non-interactive. `(*Generator).isNonInteractive` treats `GTB_NON_INTERACTIVE=true`, `CI=true`, the resolved `ci` config key (which the `--ci` flag feeds, agreeing with `pkg/cmd/root.isCIEnvironment`, which the standalone function did not), a non-terminal stdin (`Props.IO.Interactive()`), or an unopenable controlling terminal (`/dev/tty` on unix, `CONIN$` on Windows, probed in `tty_unix.go`/`tty_windows.go`) as non-interactive. This is checked **before** any `huh` call, so a headless/CI run no longer emits the per-file `Prompt failed … open /dev/tty` warning or blocks on a prompt (issue #6.2). This mirrors the `pkg/cmd/root` pre-run prompt TTY guard.

**The generated CLI commands index is conflict-aware.** `generateCommandsIndex` no longer writes `docs/reference/cli/index.md` (or the flat `docs/commands/index.md`) unconditionally. It consults `.gtb/ignore` first, then splices the freshly rendered command table into the `gtb:commands:start`/`:end` markers via `sectionIndex.merge`, preserving any surrounding hand-added prose. A marker counts only on a line of its own outside a code fence, and the end marker only after the start. A purely-generated legacy index (no markers, no prose) is migrated to the marker form; a diverged index (markers removed, prose present) is preserved untouched with a warning. The scaffolded index ships with an empty marker pair (issue #6). The packages index goes through the same code with `gtb:packages` markers (`docs_index.go`).

**`generate project` is otherwise separate.** Beyond the shared skeleton template and `SkeletonRoot` template it shares with `regenerate project`, it writes files that are never touched by the per-command pipeline (`cmd/main.go`, CI assets) and creates an empty manifest. It does not participate in the per-command generation pipeline at all.

**`regenerate manifest` is a recovery tool.** It is the only command that does not write Go source files. It only reads them. It does not share either the `SkeletonRoot` template or the `CommandPipeline` sequence.
