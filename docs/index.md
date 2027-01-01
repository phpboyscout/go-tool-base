---
title: Go Tool Base (GTB)
description: GTB is a framework for building Go command-line tools and services. Built in are self-update that verifies checksums and release signatures, service lifecycle management and layered configuration.
date: 2026-02-16
tags: [overview, introduction]
authors: [Matt Cockayne <matt@phpboyscout.com>]
hide:
  - navigation
---

<div class="hero-container">
  <div class="hero-text" style="flex: 1; text-align: center; display: flex; flex-direction: column; align-items: center;">
    <div class="hero-logo-wrapper">
      <video class="hero-logo" autoplay loop muted playsinline poster="images/logo.svg">
        <source src="images/branding/mascot_animation_1.mp4" type="video/mp4">
        <img src="images/logo.svg" class="hero-logo" alt="Go Tool Base Logo Fallback" />
      </video>
    </div>
    <h1 class="hero-title">Go Tool Base</h1>
    <p class="hero-subtitle">The Intelligent Lifecycle Framework for Go Applications</p>
    <p class="hero-description" style="max-width: 800px; margin-left: auto; margin-right: auto;">
      Command-line tools, long-running bots and daemons, and binaries that serve their own UI all need more than basic flag parsing. GTB works as a "batteries-included" micro-framework, providing a standardized foundation for all three, with built-in agentic workflows, hardware-backed credentials vaults, OpenTelemetry observability, and zero-config service management.
    </p>
    <div class="install-box" style="margin-left: auto; margin-right: auto;">
      <span class="install-command">curl -sSL https://gtb.phpboyscout.uk/install.sh | bash</span>
      <button type="button" class="install-copy" title="Copy to clipboard" aria-label="Copy install command">📋</button>
    </div>
    <div class="hero-buttons">
      <a href="tutorials/build-your-first-cli/" class="btn btn-primary">Get Started</a>
      <a href="explanation/concepts/" class="btn btn-secondary">Learn Concepts</a>
    </div>
  </div>
</div>

<div class="hero-banner-diagram">
  <img src="images/arch_diagram.svg" class="hero-arch-diagram" alt="Go Tool Base System Architecture" />
</div>

## Why GTB?

Before diving into code, we highly recommend reading our positioning guides to understand if GTB is the right fit for your next project:

- **[What is GTB?](about/why-gtb.md)**: Core philosophy, "IS / IS NOT" framing, and the 8 key advantages.
- **[Framework Comparison](about/comparison.md)**: How GTB compares with Cobra, Viper and urfave/cli, and when to pick fang, kong or go-selfupdate instead.
- **[Coming from other Ecosystems?](about/coming-from-other-ecosystems.md)**: A translation guide for developers migrating from PHP (Laravel), Ruby (Rails), or Python (Django).

## Where the documentation lives

Four sections, each answering a different kind of question:

- **[Tutorials](tutorials/index.md)**: start from nothing and end with something that runs. Begin with [Build your first CLI](tutorials/build-your-first-cli.md).
- **[How-to guides](how-to/index.md)**: you know what you want to achieve; these are the steps.
- **[Reference](reference/index.md)**: every command, flag and [configuration key](reference/config/index.md), with defaults and failure modes.
- **[Explanation](explanation/index.md)**: why the framework is shaped this way.

## Overview

GTB is for three shapes of application, and a single binary can be all three:

- **Command-line tools** that run once and exit.
- **Long-running processes**, such as bots, workers and daemons, supervised for ordered start-up, health checks and graceful shutdown. A run without a terminal (systemd, a container, cron) starts without prompting anyone.
- **Binaries that serve their own local UI**, such as a browser studio or a desktop app's backend.

GTB accelerates development by providing a standardized Dependency Injection (`Props`) container pre-wired with essential features. It includes multi-source configuration, automatic version checking, structured logging, and an AI service layer: allowing you to focus entirely on your unique business logic.

## Key Features

<div class="features-grid">
  <div class="feature-card">
    <div class="feature-icon">🚀</div>
    <h3>CLI Code Scaffolding</h3>
    <p>Generate skeleton projects, manage commands, and scaffold flags in seconds with the GTB toolchain.</p>
  </div>
  <div class="feature-card">
    <div class="feature-icon">🤖</div>
    <h3>AI Chat Provider</h3>
    <p>Integrated support for Claude, Gemini, and OpenAI APIs to power autonomous ReAct-style loops against your code.</p>
  </div>
  <div class="feature-card">
    <div class="feature-icon">🔌</div>
    <h3>Model Context Protocol</h3>
    <p>Expose the CLI commands you choose as MCP tools for external AI agents, over stdio or HTTP.</p>
  </div>
  <div class="feature-card">
    <div class="feature-icon">📊</div>
    <h3>Telemetry & Logging</h3>
    <p>Built-in OpenTelemetry tracing spans and beautiful structured Charm log outputs for zero-config observability.</p>
  </div>
  <div class="feature-card">
    <div class="feature-icon">🔐</div>
    <h3>Credentials Vault</h3>
    <p>Native integration with macOS, Linux, and Windows keychains to enforce robust credential security.</p>
  </div>
  <div class="feature-card">
    <div class="feature-icon">📦</div>
    <h3>Secure Auto-Updates</h3>
    <p>Zero-config version syncing, GPG manifest verification, and self-update capabilities via GitHub/GitLab releases.</p>
  </div>
</div>



## Built-in Commands

A tool generated with GTB carries these commands by default, whichever shape it takes:

- **`init`** - Initialize tool configuration and setup
- **`version`** - Display version information and check for updates
- **`update`** - Update the tool to the latest version
- **`doctor`** - Diagnose configuration, credentials and the environment
- **`docs`** - Interactive documentation browser with AI capabilities
- **`mcp`** - Expose your tool's capabilities via the Model Context Protocol

## Quick Start

```go
package main

import (
    "embed"
    "os"

    "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/root"
    "gitlab.com/phpboyscout/go/errorhandling"
    "gitlab.com/phpboyscout/go-tool-base/pkg/logger"
    "gitlab.com/phpboyscout/go-tool-base/pkg/props"
    "gitlab.com/phpboyscout/go-tool-base/pkg/version"
    "github.com/spf13/afero"
)

//go:embed assets/*
var assets embed.FS

func main() {
    l := logger.NewCharm(os.Stderr, logger.WithTimestamp(true))

    p := &props.Props{
        Tool: props.Tool{
            Name:        "mytool",
            Summary:     "My awesome CLI tool",
            Description: "A tool that does amazing things",
            ReleaseSource: props.ReleaseSource{
                Type:  "github",
                Owner: "myorg",
                Repo:  "mytool",
            },
        },
        Logger:  l,
        Assets:  props.NewAssets(props.AssetMap{"root": &assets}),
        FS:      afero.NewOsFs(),
        Version: version.NewInfo("1.0.0", "", ""),
    }
    p.ErrorHandler = errorhandling.New(logger.ToSlog(l), p.Tool.Help)

    rootCmd := root.NewCmdRoot(p)
    root.Execute(rootCmd, p)
}
```

## CLI in Action

See how Go Tool Base builds and executes interactive lifecycle commands in real-time:

<div class="video-container">
  <video controls autoplay loop muted playsinline class="landing-video">
    <source src="tapes/basic-demo.mp4" type="video/mp4">
  </video>
</div>

<div class="cta-banner">
  <h2>Ready to Build?</h2>
  <p>Whether you want to scaffold a new project in seconds or grow a command-line tool into a long-running service, Go Tool Base gives you the developer-focused lifecycle infrastructure out-of-the-box.</p>
  <div class="cta-buttons">
    <a href="getting-started/" class="btn btn-primary">Get Started Now →</a>
    <a href="how-to/" class="btn btn-secondary">Explore 50+ How-to Guides</a>
  </div>
</div>

## Further reading

The blog carries a curated route through this subject: **[Building a command-line tool in Go](https://phpboyscout.uk/topics/building-a-cli-in-go/)** collects
everything written about it, ordered so you can start at the beginning rather
than newest-first.

!!! tip "Ask phpbotscout"

    ![phpbotscout](https://phpboyscout.uk/images/projects/logo-phpbotscout.png){ width="84" align=left style="border-radius:10px;margin-right:1rem" }

    He answers questions about the projects over on the Discord, citing the docs
    where they already cover it, and offering to raise an issue where they don't.
    Bring a bug, an idea, or a questionable engineering decision.

    [Join the Discord](https://discord.gg/mQzGbmGyzZ){ .md-button .md-button--primary }
