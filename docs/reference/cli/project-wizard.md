---
title: "The project wizard, screen by screen"
description: "Every screen of the gtb generate project wizard: what it asks, when it appears, what to choose if you are unsure, and how to change the answer later."
tags: [reference, cli, wizard, generator]
---

# The project wizard, screen by screen

`gtb generate project` asks its questions one screen at a time. You only see the
screens your earlier answers need, so a plain tool gets about a dozen and a tool
with every feature gets many more.

If you're unsure, accept what a screen already shows. A few questions need a real
answer from you, such as the project name and repository, and the screen won't let
you past until it has one.
You can change almost everything later with [`gtb wizard`](wizard.md), which runs
the same screens over an existing project.

## Moving around

| Key | What it does |
|---|---|
| **enter** | Accept the answer and move on |
| **shift+tab** | Go back, including to an earlier screen |
| **space** | Tick or untick a row in a list |
| **ctrl+c** | Cancel. Nothing is generated |

Add `--accessible` to answer the same questions as plain line prompts, for a
screen reader or a limited terminal.

Nothing is written until the last screen, [Ready to generate](#ready-to-generate).

## Which screens you'll see

In the order they appear:

| Screen | Appears when |
|---|---|
| [New CLI Project](#new-cli-project) | Always |
| [Forge](#forge) | Hosted on a forge: Yes |
| [Module](#module) | Hosted on a forge: No |
| [Environment Variable Prefix](#environment-variable-prefix) | Always |
| [Configuration](#configuration) | Always |
| [Configuration: sources](#configuration-sources) | Always. Each source you add brings two screens |
| [Self-update](#self-update) | Self-Update is ticked |
| [Release location](#release-location) | The release channel is a static location |
| [Homebrew](#homebrew) | The project is on GitHub or GitLab |
| [Chat providers](#chat-providers) | Always |
| [AI tools](#ai-tools) | `claude-local` or `codex-local` is linked, and AI Features is ticked |
| [AI defaults](#ai-defaults) | AI Features is ticked |
| [AI endpoint](#ai-endpoint) | The default provider is `openai-compatible` or `azure-openai` |
| [AI cloud addressing](#ai-cloud-addressing) | The default provider is `gemini-vertex` or `bedrock` |
| [Telemetry](#telemetry) | Telemetry is ticked |
| [mcp options](#mcp-options) | MCP Server is ticked |
| [plugins options](#plugins-options) | plugins is ticked |
| [MCP](#mcp) | MCP Server is ticked |
| [Help channel](#help-channel) | The help channel is Slack or Teams |
| [Release Signing](#release-signing) | Self-Update is ticked |
| [Signing Configuration](#signing-configuration) | Release signing: Yes |
| [Signing enforcement](#signing-enforcement) | `gtb wizard` only, with signing on |
| [AI generation](#ai-generation) | Always |
| [Ready to generate](#ready-to-generate) | Always |
| [Plugin key](#plugin-key) | After you confirm, when plugins is ticked and `sigillum` is installed |

## New CLI Project

The basics, and the two answers that decide most of what follows: the features
and whether the project is hosted on a forge.

| Question | What it means |
|---|---|
| **Project Name** | The command your users type. It also names the binary, the config directory and `cmd/<name>`. Renaming later is manual, so take your time over this one. |
| **Description** | One line, shown in the tool's help. |
| **Destination Path** | The folder to generate into. Relative paths start where you ran gtb. |
| **Features** | What the tool can do out of the box. See the table below. |
| **Hosted on a forge?** | Yes if the code will live on GitHub, GitLab or similar. No for a private or throwaway tool with no repository. |
| **Help Channel** | Where error messages send people for help: nowhere, Slack or Microsoft Teams. |

### Features

| Feature | On by default | What your tool gets |
|---|---|---|
| Initialization | Yes | An `init` command that sets up the user's config file and credentials |
| Self-Update | Yes | An `update` command and a check for new releases |
| MCP Server | Yes | An `mcp` command that lets AI assistants run the commands you allow |
| Documentation | Yes | A `docs` command that browses the tool's documentation in the terminal |
| Doctor | Yes | A `doctor` command that checks the user's setup |
| Changelog | Yes | A `changelog` command |
| OS Keychain | Yes | Credentials can be stored in the operating system's keychain |
| AI Features | No | `docs ask` and AI setup in `init`. Needs at least one chat provider |
| Config Management | No | `config` commands to read and change settings |
| Telemetry | No | Opt-in usage reporting. Your users are asked first |
| Man Pages | No | Man page generation |
| plugins | No | Commands from signed plugin programs. This is a preview |

Each feature you tick can add screens. To keep the first run short, leave the
extras off and add them later with [`gtb enable`](enable-disable.md).

## Forge

Where the repository lives, and how the tool reaches it.

| Question | What it means |
|---|---|
| **Forge Backend** | GitHub, GitLab, Gitea, Codeberg or Bitbucket. GitHub and GitLab projects also get CI files. The others don't. |
| **Git Host** | Leave empty for the forge's public site. Set it for a self-hosted instance, and always for Gitea, which has no default. |
| **Repository** | `org/repo`, or `group/subgroup/repo` on GitLab. It doesn't have to exist yet. |
| **Private Repository** | Private if people need a token to download releases. |
| **Other forges to capture credentials for** | Tick a forge only if your tool will talk to it as well. Each one adds its own login step to `init`. It doesn't change where releases come from. |

## Module

The Go module path, for a project with no forge to work it out from. Leave it
empty to use the project name, which is fine for a tool nobody will import.

## Environment Variable Prefix

Lets people override settings with environment variables. With the prefix `MY_APP`,
`MY_APP_LOG_LEVEL` overrides `log.level`.

- **From the project name** is the default, and right for nearly every tool.
- **None** means environment variables never override settings.
- **Other** opens one more screen to type your own prefix: capital letters, digits
  and underscores, starting with a letter.

## Configuration

Which file formats your tool can read its settings from. YAML is always there, so
most tools can accept this screen unchanged.

| Question | What it means |
|---|---|
| **Config formats** | Extra formats to accept. `toml`, `json` and `hcl` can be read and written. `ini`, `xml`, `dotenv` and `properties` are read-only. Each one makes the binary bigger. |
| **The tool's own config file** | The format of the file `init` creates and `config set` edits. |
| **Config keys** | *Folded* treats `Log.Level` and `log.level` as the same key, which suits most tools. *Exact* keeps capitals, for keys that name something outside the tool, such as an account. |

More: [the tool's own format](../../explanation/components/config/index.md#the-tools-own-format).

## Configuration: sources

Somewhere beyond the user's own files that settings come from, such as a team's
Vault or an S3 bucket. **Most tools need none.** Choose *No more config sources* to
move on.

The kinds come in three groups:

- `file` and `keychain` are on the user's own machine. `keychain` is offered only
  when OS Keychain is ticked.
- `vault`, `consul`, and the `aws-`, `azure-` and `gcp-` kinds are services. They use
  the login the person already has.
- `etcd`, `sftp`, `billy`, `iofs` and `afero` are ones you connect in your own code.
  The wizard only reserves the place. See
  [override a config source](../../how-to/override-a-config-source.md).

Pick a kind and a second screen asks about it:

| Question | What it means |
|---|---|
| **Name** | What this source is called in `<tool> init config <name>`. Empty uses the kind. |
| **Required?** | *Yes* stops the tool starting until the source is set up and reachable. *No* carries on without it and warns. |
| **Writable?** | Whether `config set` may write to it. Leave it read-only if someone else looks after it. |
| **Precedence** | Which settings win. Below the user's files, the source supplies values people can override. Above them, it enforces them. |

You aren't asked for addresses here. Each user gives those by running
`<tool> init config <name>`, or you set defaults in
`pkg/cmd/root/assets/config.yaml`. The screen shows the keys to use.

More: [configure the config stack](../../how-to/configure-the-config-stack.md).

## Self-update

How your tool finds its own new versions.

| Question | What it means |
|---|---|
| **Release channel** | Your forge's releases, or a static location you publish to. A project with no forge can only use a static location. |
| **Self-update policy** | *Notify only* mentions a new version and carries on. *Prompt* asks. *Enforce* blocks every command until the tool is updated. |
| **Update check interval** | How often to look, such as `24h` or `168h`. Empty means `24h`. |

Notify only is the default, and the kindest to your users. Keep *Enforce* for tools
where an old version does harm.

More: [configure self-updating](../../how-to/configure-self-updating.md).

## Release location

The `https` address your releases are published under. The tool reads
`latest.json` there to find the current version. You need somewhere to publish
before this works. The [static release channel](../static-release-channel.md) page
gives the layout.

## Homebrew

**Homebrew tap** is the tap to publish to on each release, as `<owner>/<name>` on the same forge, so
people can install with `brew install --cask`. Leave it blank if you don't have one.

A private project can use a tap only with a static release location, because
Homebrew doesn't send credentials.

More: [publish to Homebrew](../../how-to/framework-cli/publish-to-homebrew.md).

## Chat providers

Which AI services your tool can talk to. **If it won't use AI, leave everything
unticked.** With AI Features ticked you need at least one.

| Provider | What it uses |
|---|---|
| `claude` | The Anthropic API. Needs an API key |
| `claude-local` | The `claude` command on the user's machine. No API key |
| `openai` | The OpenAI API. Needs an API key |
| `openai-compatible` | Any service with an OpenAI-style API, such as Ollama. Needs its address |
| `codex-local` | The `codex` command on the user's machine. No API key |
| `gemini` | The Google Gemini API. Needs an API key |
| `gemini-vertex` | Gemini through Google Cloud's Vertex AI, with the user's Google login |
| `agy-local` | The `agy` command on the user's machine. No API key, and it can't use tools |
| `bedrock` | AWS Bedrock, with the user's AWS login |
| `azure-openai` | Azure OpenAI. Needs a deployment address, and a key or Entra token |

Each one adds code to your binary, so tick only what you'll use. This screen is
separate from AI Features: you can link a provider for your own commands without
turning that on.

## AI tools

**Let claude-local and codex-local use tools?** That means tools your own program
offers them. *Yes* adds the MCP library to the binary. With *No*, those two providers refuse
any request that offers tools.

## AI defaults

What your tool uses until a user picks their own.

- **Default provider**: if you linked several, you have to choose one here.
- **Default model**: leave it blank to use the provider's own choice, which favours
  capability over cost.

## AI endpoint

**API endpoint** is the address of the service, starting `https://`, with no password in it.
`azure-openai` also needs an **API version**, which is a date such as `2024-10-21`.

## AI cloud addressing

**Cloud project** and **Region** are both optional. Left blank, `gemini-vertex` reads
`GOOGLE_CLOUD_PROJECT` and `GOOGLE_CLOUD_LOCATION`, and `bedrock` uses the region
from the user's AWS setup.

## Telemetry

**Telemetry endpoint** is where usage events go. **OpenTelemetry endpoint** is a
collector for traces and metrics. Both are optional and start `https://`. Users of your tool are still asked before
anything about them is sent.

## mcp options

**mcp mode** decides how AI assistants see your commands.

- `compact` is the default. The assistant gets three tools for finding and running
  commands, which keeps its context small however many commands you have.
- `direct` gives it one tool per command, which suits a tool with only a few.

## plugins options

Plugins are a preview.

| Question | What it means |
|---|---|
| **plugins key_source** | Where your tool gets the key that plugins are checked against. `embedded` is built into the binary, and is the default. `external` looks up the published copy. `both` needs the two to match. |
| **plugins verification** | Leave this `on`. `off` runs any plugin without checking who signed it. |

More: [plugins](../../explanation/components/plugins.md).

## MCP

**Commands on the MCP surface** are the ones AI assistants may run. Only ticked commands are offered. An unticked
command still works on the command line.

Built-in commands that only read things start ticked. Before you tick anything else,
ask whether you'd be happy for an assistant to run it. A new project has only
built-in commands to list. Your own appear when you run `gtb wizard` later.

More: [expose an MCP server](../../how-to/framework-cli/expose-mcp-server.md).

## Help channel

Titled *Slack Help Configuration* or *Microsoft Teams Help Configuration*. Your
error messages tell people to ask this channel and team for help. The channel is
required, and a Slack one looks like `#my-team-help`.

## Release Signing

**Enable release signing?** With *Yes*, your tool checks the signature on an update
before installing it.

**Say No unless you already have a signing key.** You can add signing later with
`gtb enable signing`. The
[sign every release](../../tutorials/sign-every-release.md) tutorial covers the
setup.

## Signing Configuration

| Question | What it means |
|---|---|
| **Release WKD email** | The email address on your release key, if you publish the key on your website ([WKD](../../how-to/publish-wkd.md)). Leave it empty if you don't. |
| **Key source** | Where the tool gets your release key. *Embedded* is built into the binary. *External* is the published copy. *Both* checks one against the other. |
| **Signing key id** | The AWS KMS key your release pipeline signs with. Leave it blank to set it up later. |
| **Require a verified checksum on every update?** | Safe to say *Yes* from the first release, because every release includes checksums. |

If you left the email empty, choose *Embedded only*.

## Signing enforcement

**Require a valid signature on every update?** Asked only by `gtb wizard`, when
signing is on. *Yes* makes your tool refuse any unsigned update.

**Don't say Yes until you've shipped a signed release.** Until then, every user's
update would fail.

## AI generation

**May gtb call a model when generating this project?** This lets gtb itself use an AI
model to write fuller documentation for the commands it generates. It spends your API credit. It has nothing to do with the
AI features of your tool.

The first option follows your own gtb setting, which is off unless you've changed it.

## Ready to generate

Every answer in one list. *Generate now* writes the project. *Cancel* writes
nothing. To change something, use **shift+tab** to go back.

`gtb wizard` calls this screen *Ready to apply*.

## Plugin key

Asked after you confirm, when your tool hosts plugins with verification on and
[`sigillum`](https://sigillum.phpboyscout.uk) is installed. Your tool checks every
plugin's signature against this key.

| Choice | When to use it |
|---|---|
| Mint from an existing AWS KMS key | You keep signing keys in AWS |
| Mint from an existing PEM private key | You already have a key file |
| Generate a local RSA key, then mint | You're trying plugins out |
| Skip | You'll add a key later. Until then the tool refuses every plugin |

A generated private key is written **unencrypted**, by default to
`~/.<name>-plugin-key.pem`. Move it somewhere safe and offline, and never commit it.
You need it to sign each plugin.

You're then asked for the **Plugin key email**, which goes on the key. The public half goes into
the project at `internal/trustkeys/plugins/plugin-key.asc`, so you don't need to run
`gtb enable plugins --public-key` afterwards.

If `sigillum` isn't installed, you aren't asked. gtb prints the commands to make a
key instead.

## Changing an answer later

- [`gtb wizard`](wizard.md) goes through the screens again with your answers filled in.
- [`gtb set`](set.md) changes one setting.
- [`gtb enable` and `gtb disable`](enable-disable.md) turn a feature on or off.

To skip the wizard in a script, give the answers as
[flags](generate.md#generate-project).
