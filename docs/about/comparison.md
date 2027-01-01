---
title: Framework Comparison
description: How Go Tool Base (GTB) compares with Cobra, Viper and urfave/cli, with versions and sources, and when to pick fang, kong or go-selfupdate instead.
date: 2027-01-01
tags: [comparison, overview, alternative]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Framework Comparison

GTB is a framework for a whole tool: commands, config, self-update, documentation and a project generator. The libraries below each do one part of that, and GTB itself uses [Cobra](https://github.com/spf13/cobra) for commands. Pick GTB when you want the parts already joined up. Pick a library when you need only one.

Checked on 1 January 2027 against these releases:

| Project | Version | What it says it does |
| :--- | :--- | :--- |
| `flag` | Go 1.27 | [package documentation](https://pkg.go.dev/flag) |
| Cobra | [v1.10.2](https://github.com/spf13/cobra/releases/tag/v1.10.2) | [README](https://github.com/spf13/cobra/blob/v1.10.2/README.md) |
| Viper | [v1.21.0](https://github.com/spf13/viper/releases/tag/v1.21.0) | [README](https://github.com/spf13/viper/blob/v1.21.0/README.md) |
| urfave/cli | [v3.17.1](https://github.com/urfave/cli/releases/tag/v3.17.1) | [README](https://github.com/urfave/cli/blob/v3.17.1/README.md) |
| cli-altsrc | [v3.1.0](https://github.com/urfave/cli-altsrc/releases/tag/v3.1.0) | [README](https://github.com/urfave/cli-altsrc/blob/v3.1.0/README.md) |
| GTB | [v0.59.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.59.1) | this site |

## The Feature Grid

"Add-on" means a separate module from the same project or its author. "Not included" means the README or package documentation linked above doesn't offer it. You can still write it yourself or add another library.

| Capability | `flag` | Cobra + Viper | urfave/cli | **GTB** |
| :--- | :--- | :--- | :--- | :--- |
| **Subcommands** | By hand, with a [`FlagSet`](https://pkg.go.dev/flag#FlagSet) for each | [Yes](https://github.com/spf13/cobra/blob/v1.10.2/README.md) | [Yes](https://github.com/urfave/cli/blob/v3.17.1/README.md) | [Yes, through Cobra](../how-to/nested-subcommands.md) |
| **Config files** | Not included | [Add-on: Viper](https://github.com/spf13/viper/blob/v1.21.0/README.md) reads JSON, TOML, YAML, HCL, INI, envfile and Java properties | [Add-on: cli-altsrc](https://github.com/urfave/cli-altsrc/blob/v3.1.0/README.md) reads flags from JSON, YAML and TOML ([example](https://cli.urfave.org/v3/examples/flags/value-sources/)) | [Yes](../how-to/configure-the-config-stack.md): YAML, and other formats you link |
| **Man pages** | Not included | [Yes](https://github.com/spf13/cobra/blob/v1.10.2/README.md) | [Add-on: cli-docs](https://github.com/urfave/cli-docs) | [Yes](../explanation/components/docs.md#man-page-generation) |
| **Self-update** | Not included | Not included | Not included | [`update`](../reference/cli/update.md) |
| **Check for a newer release** | Not included | Not included | Not included | [`version`](../reference/cli/version.md) |
| **Documentation browser** | Not included | Not included | Not included | [`docs`](../reference/cli/docs.md) |
| **Questions answered from the docs by AI** | Not included | Not included | Not included | [`docs ask`](../reference/cli/docs.md) |
| **MCP server** | Not included | Not included | Not included | [`mcp`](../reference/cli/mcp.md) |
| **Project generator** | Not included | [Add-on: cobra-cli](https://github.com/spf13/cobra-cli/blob/v1.3.0/README.md) creates an application and adds commands | Not included | [`gtb generate`](../reference/cli/generate.md) creates a project with config, tests and release pipelines, and can regenerate it |

---

## When to Pick Something Else

### Cobra, with or without Viper

Pick [Cobra](https://github.com/spf13/cobra) when you want command routing and would rather choose the rest yourself. Add [Viper](https://github.com/spf13/viper) for config files, environment variables and remote config.

GTB uses Cobra, so a Cobra command works in a GTB tool. For config it uses [go/config](https://config.go.phpboyscout.uk) instead of Viper. What GTB adds is the wiring between the parts, and its opinions about how they fit.

### urfave/cli

Pick [urfave/cli](https://cli.urfave.org) when you want commands, flags and shell completion with no dependencies beyond the standard library. Its flags can read environment variables and plain files. With [cli-altsrc](https://github.com/urfave/cli-altsrc) they can also read JSON, YAML and TOML.

### fang

Pick [fang](https://github.com/charmbracelet/fang/blob/v2.1.0/README.md) (v2.1.0) when you have a Cobra application and want it to look better. It adds styled help and errors, a `--version` flag, a man page command and shell completion. Its authors call it small and experimental. It has no config, self-update or generator.

### kong

Pick [kong](https://github.com/alecthomas/kong/blob/v1.17.0/README.md) (v1.17.0) when you would rather describe the command line as Go structs and tags than build it with calls. It loads defaults from JSON files, and [YAML, TOML and HCL](https://github.com/alecthomas/kong/blob/v1.17.0/README.md#configurationloader-paths---load-defaults-from-configuration-files) through add-ons. GTB can't use a kong command line, because it is built on Cobra.

### go-selfupdate

Pick [go-selfupdate](https://github.com/creativeprojects/go-selfupdate/blob/v1.7.2/README.md) (v1.7.2) when self-update is the only thing you need. It is a library you call from any Go program. It finds the latest release on GitHub, GitLab, Gitea or an HTTP server, checks a hash or signature, and puts the old binary back if the update fails.

GTB's [`update`](../reference/cli/update.md) comes as a finished command, with its own [signature checks and key rotation](../how-to/secure-releases.md).

### The standard library's `flag`

Pick [`flag`](https://pkg.go.dev/flag) for a small program with a few options. It needs no dependency. Subcommands, config files and environment variables are yours to write.

---

## The "Wrong Comparisons" (What GTB is NOT)

External developers frequently attempt to categorize GTB alongside standard HTTP or full-stack web frameworks. **These are incorrect comparisons that fundamentally misunderstand GTB's architecture.**

- ❌ **Gin, Echo, Fiber, Chi**: These are HTTP server routers. While a GTB application could optionally start a Gin server inside a command, GTB itself is not a web router.
- ❌ **Buffalo, Beego, Revel, Bud**: These are full-stack MVC/Web frameworks (like Rails or Laravel). They dictate HTTP handlers, frontend templating, and proprietary ORMs. 
- ❌ **PocketBase, Supabase**: These are embedded Backends-as-a-Service (BaaS).
- ❌ **Go-Blueprint, Sponge**: These tools scaffold web microservices specifically. GTB scaffolds general-purpose tools, primarily aimed at CLI interfaces.
- ❌ **Air, Realize**: These are live-reload build watchers. They orchestrate your `go build` loop during development. They are highly complementary to GTB scaffolding but do not compete with it.
