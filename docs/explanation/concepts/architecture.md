---
title: Architectural Overview
description: High-level architectural overview of the GTB framework and component relationships.
date: 2026-02-16
tags: [concepts, architecture, design]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Architectural Overview

This guide provides a high-level view of how the various components of GTB interact to create a cohesive CLI framework.

## Component Relationships

At the heart of every GTB application is the `Props` container, which orchestrates the primary services. The following diagram illustrates the relationships between these core components:

```mermaid
classDiagram
    class Props {
        +Tool Tool
        +Logger Logger
        +Config *config.Store
        +Assets Assets
        +FS afero.Fs
        +Version Version
        +ErrorHandler ErrorHandler
    }
    class Store {
        +View() *View
        +Apply(ctx, changes) Snapshot
        +Watch(ctx) stop
    }
    class View {
        <<Reader>>
        +Get(path) any
        +GetString(path) string
        +Origin(path) Source
    }
    class Assets {
        <<interface>>
        +Add(fs)
        +Merge(assets)
    }
    class ErrorHandler {
        +Fatal(err)
        +Error(err)
    }

    Props o-- Store : uses
    Props o-- Assets : uses
    Props o-- ErrorHandler : uses

    Store --> View : pins snapshots
    Props ..> Afero : uses
    Props ..> CharmLog : uses
```

## Core Workflows

### 1. Application Initialization

When a user runs the `init` command, the framework performs a multi-stage bootstrapping process:

```mermaid
sequenceDiagram
    participant User
    participant CLI as Root Command
    participant Init as Init Command
    participant Setup as Setup Package
    participant Assets as Embedded Assets
    participant Config as Config File

    User->>CLI: run "init"
    CLI->>Init: delegate to Init
    Init->>Setup: Initialise(props)
    Setup->>Assets: Load default config template
    Setup->>User: Prompt for GitHub Login (optional)
    Setup->>User: Prompt for SSH Key (optional)
    Setup->>Config: Write merged configuration
    Setup-->>Init: Return config location
    Init-->>User: Success Message
```

### 2. Dependency Injection Flow

Dependencies are injected from the entry point (`main.go`) through the `Props` struct:

1.  **Creation**: `Props` is instantiated with the basic environment (Logger, Version).
2.  **Configuration**: The `config` package loads settings into `Props.Config`.
3.  **Command Wiring**: Subcommands are created with a reference to `Props`, giving them immediate access to all services.
4.  **Execution**: Commands use `Props.ErrorHandler` to ensure consistent terminal output and exit codes.

### 3. Signal-aware Execution Lifecycle

`root.Execute` is the single execution entry point for every GTB tool, and it owns the process lifecycle from launch to exit:

1.  **Context derivation**: A cancellable context watching SIGINT, SIGTERM and SIGHUP is derived and passed to Cobra via `ExecuteContext`, so every command's `cmd.Context()` observes interruption.
2.  **Graceful cancellation**: The first signal cancels the context; commands unwind by honouring `ctx.Done()`. A second signal force-exits immediately (the `kubectl`/`docker` UX), after running the hooks commands registered on `Props.ForceQuit`. A command registers there what the exit would leave behind, as the plugin host registers its plugin's kill; a hook must return quickly.
3.  **Cleanup**: The buffered telemetry flush runs on every path (success, error, and cancellation) using a bounded background context so cancellation cannot abort the flush itself.
4.  **Exit codes**: Errors exit `1`, reported through the `ErrorHandler` (`errorhandling.WithExitCode`). A signal-ended run dies by its signal once drained, so a shell sees `128 + signum` (130/143) and a process manager a clean stop; a drain that fails exits with its error's code. Process termination lives in `root.Execute` alone.

While an interactive TUI prompt is active the terminal is in raw mode, so Ctrl-C is delivered as a keystroke that aborts the prompt: the outer signal context only reacts to real OS signals. See the [Root Command documentation](../../reference/cli/root.md#signal-handling-and-exit-codes) for details.

## Design Principles

*   **Explicit over Implicit**: We prefer passing `Props` over using `context.Context` for dependencies (see [Props documentation](../components/props.md) for the rationale).
*   **Interface Segregation**: Core services (Config, Assets, VCS) are defined by interfaces to enable clean mocking in unit tests.
*   **Consistent Error Handling**: All user-facing errors funnel through the `ErrorHandler` to maintain a unified look and feel.
*   **Registry over hard-coding**: The release provider system uses a string-keyed factory registry (now the standalone [`forge`](https://forge.go.phpboyscout.uk) module) so that consuming code (and downstream tools) never import platform packages directly. Each provider ships as its own module and registers itself at `init()`; the tool's `main` blank-imports the adapters it uses (gtb's own links every first-party forge in `cli/cmd/gtb/providers.go`), and a custom provider does the same before any update runs. Registering a source type twice is an error rather than a silent overwrite.
