---
title: "Configuration"
description: "go-tool-base's integration of the standalone go/config store: embedded-asset defaults, the project-local config layer, env-prefix propagation, flag binding, initialisers, and sensitive-value masking."
date: 2026-07-18
tags: [components, config, configuration, store]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Configuration

The configuration layer has been **extracted into the standalone
[`gitlab.com/phpboyscout/go/config`](https://gitlab.com/phpboyscout/go/config)
module**. Its full documentation, the `Store`/`View` model, layered sources and
precedence, typed sections (`UnmarshalSection` / `ObserveSection`), schema
validation, explicit hot-reload (`Watch`), transactional writes (`Apply`), flag
binding, and testing with the published `mocks` package. Now lives at:

> **[config.go.phpboyscout.uk](https://config.go.phpboyscout.uk)**

API reference: **[pkg.go.dev/gitlab.com/phpboyscout/go/config](https://pkg.go.dev/gitlab.com/phpboyscout/go/config)**.
See the [migration note](../../../reference/migration/v0.x-config-extracted.md) for the
import-path change.

go-tool-base imports the module directly (no adapter package). This page documents only
what **GTB layers on top**. The conventions and wiring that are framework concerns and
deliberately not in the module.

## How GTB wires the container

The root command builds the store during its pre-run and publishes it as
`props.Config`, so every command and initialiser receives the same instance:

```go
p := &props.Props{
    Config: cfg,   // *config.Store
    Logger: l,
    FS:     fs,
}

// Reads pin an immutable snapshot:
timeout := p.Config.View().GetString("app.timeout")
```

The store is the live object that owns reloads and writes; **reads go through
`props.Config.View()`**, which pins a consistent snapshot (a `*config.View`,
satisfying the module's `config.Reader`). Hot reload is explicit, the root
pre-run calls `Store.Watch`, so file changes propagate without any per-package
wiring, and writes go through the store's transactional `Apply`, which edits
the target file in place, preserving comments and writing only the named keys.

The layer declaration, highest precedence first: changed CLI flags; environment
variables under the tool's `EnvPrefix`; the project-local `.<tool>.yaml`; the
config files (`--config` paths if given, otherwise `~/.<tool>/config.yaml` then
`/etc/<tool>/config.yaml`); the tool's `ConfigPaths` embedded assets; and the
merged `assets/config.yaml` embedded defaults, which always apply. The per-user
config outranks the system `/etc` file, the Unix convention. The per-user file sits
under `HOME` when that names an existing directory, and under the home directory of the user's
account otherwise. A relative path never counts. With neither there is no per-user file: the tool
reads only the `/etc` one, and `config set` targets it, with a hint if that fails.

Everywhere on this page, `~/.<tool>` is `$XDG_CONFIG_HOME/<tool>` for a tool that
[keeps its directory there](../../../how-to/configure-the-config-stack.md#put-the-tools-directory-under-xdg_config_home).

That is the default. A tool can declare its own stack in
`props.Tool.Config.Layers`, lowest precedence first, by the names `defaults`,
`files`, `project`, `env` and `flags`, and the store appends the layers in
exactly that order: the declaration is the precedence. Leaving a name out
removes that layer. Three orders are refused, by `props.New` and again when the
store is built, because each would make a tool quietly unsafe rather than
merely unusual. `defaults` must be lowest, since nothing below the compiled-in
defaults could ever be read. `flags` must be highest, since a layer above it
would mean a flag the user passed did not take. And `project` must sit below
`env`, since the trust filter below assumes a repository's file cannot outrank
the environment. See
[spec 0204](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0204-the-config-stack-a-project-declares-and-orders)
D1.

### File formats are linked, and chosen by extension

A config file's format comes from its extension, whether the file is named by
`--config`, found on the default search paths or embedded as one of the tool's
`ConfigPaths`. YAML needs nothing: `.yaml`, `.yml`, no extension, and any
extension that belongs to no format are all read as YAML, as every file was
before formats could be linked. The seven other formats of the `go/config`
family are each a **link**: a tool reads them only when its `main`
blank-imports the format's package, so a tool that never reads HCL carries
none of HCL's dependencies.

| Extension | Link package (`pkg/config/formats/…`) | Writable |
|---|---|---|
| `.toml` | `toml` | yes |
| `.json` | `json` | yes |
| `.hcl` | `hcl` | yes |
| `.ini` | `ini` | no |
| `.xml` | `xml` | no |
| `.env` | `dotenv` | no |
| `.properties` | `properties` | no |

A file whose extension belongs to one of these formats, in a tool that does
not link it, is refused before anything is read. The refusal names the
extensions the tool does accept and the package that would read the file. A
read-only format is read like any other layer, and a write goes to the
highest-precedence writable one. Each link contributes its codec under
`setup.SlotConfigCodec`, and `setup.ConfigCodecFor` makes the choice. See
[spec 0204](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0204-the-config-stack-a-project-declares-and-orders)
D2.

A YAML file may hold more than one document, separated by `---`. go/config
reads each document as its own layer, later over earlier, so the value a reader
sees first is not always the one the tool uses. go-tool-base keeps that
behaviour and warns, once per load and naming the file, whenever a user,
project-local or `file` config source holds more than one document that sets
something. A trailing `---`, or a document holding only comments, does not
count. Remove the extra separators to quiet it.

Only config files that **exist** are declared as layers, a non-existent file
contributes nothing and must not become a phantom write target. The one
exception is the write destination: the highest-precedence path is always
available so `config set`/`unset`/`edit` have somewhere to land and can create
the file on first write. Writes therefore go to the per-user config (or the
project-local file when one is present), never to a system path the user cannot
write.

Two safeguards ride on every config-command write. The written file is
re-tightened to **`0600`**: the store deliberately *preserves* an existing
file's mode on write (it treats the mode as the owner's choice), but a GTB
config file routinely holds credentials, so the framework actively re-asserts
owner-only permissions. And when a write would place a **recognised credential
in a project-local `.<tool>.yaml`**. A file that may be committed to version
control: `config set` warns, and, in an interactive terminal, asks to confirm.
It never blocks the write (a project-local secret can be deliberate), but it
nudges toward env-var or keychain storage. See
[`config set`](../../../reference/cli/config.md) and
[Configure credentials](../../../how-to/configure-credentials.md).

`Props.Tool.EnvPrefix` is propagated into the store as the module's
`WithEnv` layer, so a tool's config keys resolve from `MYTOOL_*` rather than bare
names. See the module's
[env-prefix rationale](https://config.go.phpboyscout.uk/explanation/precedence-and-merge/#the-env-prefix-is-a-security-control).

### Project-local trust: security keys are ignored until you trust the file

The project-local `.<tool>.yaml` is convenient, but it arrives with a repository
you may not have written. A `git clone` can ship one. So its **security-sensitive
keys are ignored** unless you explicitly trust the file, while its ordinary
workflow keys (logging, output, feature toggles) always apply. The protected set
is the keys that govern self-update verification and posture
(`update.require_signature`, `update.require_checksum`,
`update.require_external_crosscheck`, `update.policy`, `update.check_interval`, `update.key_source`,
`update.external_key_email`, `update.rotation.enabled`, `ci`, and the checksum and
signature asset names), telemetry consent and where telemetry is sent, which
forge and AI provider the tool talks to and at what address (`vcs.provider`,
`gitlab.url.api`, `ai.provider`, `ai.base_url` and their siblings), every
credential subtree (`*.auth.*`, `*.api.*`, Bitbucket's username, app password and
keychain entry), and everything under `plugin_host` and `plugins`. The
[configuration reference](../../../reference/config/index.md) has the exact list. When any of
these is stripped from an untrusted file, the framework logs a WARN naming the
file and the ignored keys. Never a silent drop. A protected key matches whatever
case the file spells it in, at any depth, including inside a list item. The same
holds in a `KeyCase: exact` tool, where a differently spelt key is dropped with the
same warning and `config trust` restores it.

One subtree is stripped even from a **trusted** file: `config.sources`, which says
where configuration comes from (a Consul address, a Vault mount, a bucket).
Trusting a repository to set its own log level is a smaller act than trusting it
to choose your secret store, so `config trust` does not re-admit it, and the
framework logs a WARN when a trusted file carries it. A source's settings belong
in your own config file, the environment, or the tool's embedded defaults. See
[spec 0204](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0204-the-config-stack-a-project-declares-and-orders)
D5.

A tool can add its own keys to that never-admitted set with
`ConfigSpec.NotFromProject`, described [below](#keys-a-project-file-may-never-set).
`config trust` lists them when it trusts a file.

The one exception to the warning is `config trust` itself, which does not warn
about the keys it is about to admit. It still warns about a key trust never
admits, and about a project file other than the one it is trusting.

Trust is **direnv-style**. `<tool> config trust` records the file's absolute path
and the SHA-256 of its exact current content in a per-user store
(`~/.<tool>/trusted-projects.yaml`, owner-only, and ignored when it is inside a
git checkout).
Editing a trusted file (or a fresh clone swapping it out) changes the hash and
revokes trust until you run the command again. Use `config trust --list` to see
what is trusted and `config trust --forget` to revoke. Until a file is trusted it
is also **read-only**: `config set` in an untrusted repository routes the write to
your own config, not the repository file.

**A tool can keep a file trusted after its own write** with `setup.RenewProjectConfigTrust`. It takes the file's
absolute path and the SHA-256 of the content before and after the write, and returns whether trust was renewed:

```go
renewed, err := setup.RenewProjectConfigTrust(fs, tool, path, before, after)
```

- **It renews trust and never grants it.** The record moves to `after` only if `before` is the content trusted now. If
  someone else's edit was already in the file, trust stays withdrawn.
- **Hash the bytes, not the file.** `before` covers the bytes the new content was built from, and `after` the bytes
  written. Reading the file again to hash it would trust an edit made in between. `Store.ApplyWithReport` in go/config
  v0.25.0 and later reports both.
- **Use it when the user chose the change,** such as pressing save or signing in, or when the tool updates its own
  records, such as a refreshed token's expiry. Don't use it for a value that came from an agent or from the repository,
  because renewing trust makes that value take effect.
- **Warn about an error, and carry on.** Your write has already succeeded, so don't report the save as failed. The
  error means the trust store couldn't be read or written, so the file is no longer trusted.
- **Its limit:** the trust store has no lock. If another process runs `config trust --forget` at the same moment, the
  renewal can write the forgotten record back.

`config set` and `config unset` don't use it, so an edit made with either still withdraws trust.

**A home directory inside a git checkout** is treated as repository content, as a
CI job's home often is. Your own config file there (`~/.<tool>/config.<ext>`) goes
through the same filter as an untrusted project file, with a WARN naming the keys,
and it stays writable. The trust store there counts for nothing, and
`config trust` refuses to write one, because the repository could have shipped
it. Set security-sensitive keys through environment variables or flags instead.
The test is a `.git` file or directory in the config directory or any directory
above it.

An explicit `--config` suppresses the project-local layer entirely (naming a file
means "use this one"), so this trust gate only applies to the implicitly
discovered `.<tool>.yaml`. CI runs untrusted by default. A pipeline that
legitimately depends on project-local security keys should supply those values
through the environment or flags. A provisioning step that runs `config trust`
works only where the tool's config directory is outside the checkout.
See [`config trust`](../../../reference/cli/config.md) and the
[security-decisions record](../../../development/security-decisions.md#m-2-project-local-toolyaml-could-downgrade-security-posture).

## Embedded defaults: the `assets/config.yaml` convention

GTB discovers shipped assets at fixed paths inside each registered bundle's
`embed.FS` (directive: `//go:embed assets/*`):

- **`assets/config.yaml`**: the embedded-defaults layer. Merged across every
  registered bundle and always applied as the lowest-precedence layer, so a
  user file that omits a key resolves to the shipped default.
- **`assets/init/config.yaml`**: the init template: the human-facing document
  (comments included) that `init` writes to the user's config file.

The framework's own baseline bundle registers first (inside `props.NewAssets`),
the tool's bundle next, and feature bundles (registered via
`setup.RegisterAssets`) are applied for enabled features at root construction:
later bundles override earlier ones in the merged structured reads:

```go
//go:embed assets/*
var assets embed.FS

p := &props.Props{
    Assets: props.NewAssets(props.AssetMap{"root": &assets}),
    // ...
}
```

Defaults live **only** here. Never duplicated into `default:` struct tags, which the
module treats as hint text and never applies.

## The project-local config layer

At startup GTB also looks for a **project-local** file named `.<tool>.yaml` (e.g.
`.myapp.yaml`). Inside a git repository it looks in the working directory and each
directory above it, up to the repository's root. Outside one it looks only in the
working directory. When found it is merged **last among
the file sources**, so it deep-merges over and overrides the per-user
`~/.<tool>/config.yaml`:

```
~/.myapp/config.yaml          # global, per-user
/path/to/repo/.myapp.yaml     # project — overrides the global, committed with the repo
```

Two kinds of file are passed over, each with a WARN naming the file and the command
that would use it:

- **A file that belongs to another user.** It counts once you run `config trust` on it.
  Files owned by you or by root count (on Windows, by you, Administrators, SYSTEM or
  TrustedInstaller). In a container that runs as root over a checkout owned by another
  user, or under `sudo` in your own repository, the project file is therefore passed
  over: name it with `--config`, or trust it.
- **A file in a temporary directory:** the system's own, and `/tmp` and `/var/tmp`
  outside Windows. That includes a checkout there, and a file or directory that links to
  one. Trust does not change it. Name the file with `--config` to use it.

The file may be in any format the tool links: discovery looks for `.<tool>.yaml` and
`.<tool>` plus each linked format's extension, so a tool linking TOML also finds
`.myapp.toml`. The nearest directory holding a candidate wins. Two candidates in the
same directory, such as `.myapp.yaml` beside `.myapp.toml`, stop the command with both
paths named, because silently picking one is exactly how a repository could shadow
the file you believe is being read. Whatever the format, the trust filter below
strips the same keys: it decodes through the format's own codec first and filters
what came out, and its tests run the hostile-clone case once per format. See
[spec 0204](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0204-the-config-stack-a-project-declares-and-orders)
D16 and D17.

This keeps a project's non-secret settings in the repo that owns them. A tool opts out
simply by not having the file; it never errors when absent. Environment variables and
flags still override it: it sits in the *file* tier of the module's precedence chain.
An explicit `--config` **suppresses the layer entirely**: naming a config file means
"use this one", and a project-local file the caller did not name must not override
files they did. The filename derives from `Props.Tool.Name`.

## Binding CLI flags

GTB registers and binds flags on your behalf, so you rarely touch the module's
flag layer (`cliflags.With` / `cliflags.Bind`) directly:

```go
portFlags := pflag.NewFlagSet("server", pflag.ContinueOnError)
portFlags.Int("server-port", 8080, "server port")

rootCmd := root.NewCmdRootWithOptions(props,
    root.WithBoundFlags(map[string]*pflag.Flag{"server.port": portFlags.Lookup("server-port")}),
    // or, by convention (--server-port -> server.port):
    root.WithConventionBoundFlags(portFlags),
)
```

A subcommand's own local flags are bound by the same hyphen-to-dot convention when that
command runs. **Only flags the user actually changed are bound**, which is what keeps a
defaulted flag from masking file or env values. See the module's
[default-clobber warning](https://config.go.phpboyscout.uk/how-to/bind-cli-flags/).

The built-in `--debug` and `--ci` flags fold through the same path, so
`Config.View().GetBool("ci")` reflects `--ci`; `--debug` additionally retains its
immediate effect on the log level.

## Config sources

A tool can read configuration from somewhere other than files: a Consul prefix,
a Vault path, a bucket. Each such **source** is a named slot the tool declares in
`props.Tool.Config.Sources` and places in `props.Tool.Config.Layers` like any
other layer, so its position is its precedence. Where the slot connects is not
declared anywhere in the tool; it is runtime configuration under
`config.sources.<name>`, in the user's own file, the environment or the tool's
embedded defaults.

A **kind** (vault, consul, aws-s3, file, ...) is a link package: blank-importing
it registers a factory that builds the backend from a slot's settings, through
`setup.RegisterConfigSourceKind`. When a tool declares sources the store is built
in two passes. The first is a store of embedded defaults, the tool's own files,
the environment and flags, never the project-local file; each factory reads its
slot's settings from that view, so a repository cannot choose where
configuration comes from even in principle. The second pass is the full stack
with every source in its declared place.

- **A slot is configured with `<tool> init config <name>`**, which runs its
  kind's initialiser and writes `config.sources.<name>` to the user's own file.
- **A slot is required unless it says `required: false`.** A required slot that
  nobody configured, or whose backend cannot be built, stops the tool with the
  slot named; an optional one is left out with a warning. Commands that opt out
  of the config check (`doctor`, `config convert`) treat every slot as optional,
  since they are how a user finds the problem and fixes it, and `init` skips the
  bootstrap altogether.
- **A slot is read-only unless it says `writable: true`**, so `config set` never
  lands in a secret store by accident. The core's sensitive-leak guard still
  applies to anything a secret source holds.
- **An optional slot that cannot be watched drops out of watching alone**; a
  watch failure with sources in the stack is logged at warn, not debug.
- **An author override** (`setup.OverrideConfigSource(name, factory)` in the
  tool's `main`) replaces the factory for one slot, and is the only way to build
  etcd, sftp, billy, iofs and afero sources. An override for a slot the tool does
  not declare stops the tool, so a stale one cannot add a layer.
- **A backend a factory wraps forwards the key mode.** The store tells every
  backend its key mode once, before the first load, through
  `config.KeyCaseBinder`. go/config's own decorators (`config.Filtered`,
  `config.Constrained`) and the framework's source wrapper forward it, and a
  factory or override that returns a wrapper of its own must too, or a
  decorator inside it keeps folding in an exact tool. See
  [Key case](#key-case).
- **A client a factory builds is the store's to close.** A factory hands it over
  with `setup.CloseWithStore`; the store closes it when it is closed, or at once
  if a later source stops the build.

The kinds the framework ships, each a link package under
`pkg/config/sources/<kind>`, and the settings each reads from
`config.sources.<name>`:

| Kind | Reads | Settings |
|---|---|---|
| `file` | a fixed file beside the tool's own, in any linked format by extension | `path` |
| `keychain` | tokens in the OS keychain, under one service | `service`, `keys` (config path to keychain account), `timeout` |
| `vault` | a HashiCorp Vault KV v2 secret, or every secret under a prefix | `address`, `namespace`, `mount` (default `secret`), `path` or `prefix`, `poll_interval`, `auth.*` |
| `consul` | the keys under a Consul KV prefix | `address`, `datacenter`, `prefix`, `value_format`, `auth.*` |
| `aws-s3` | one config file held as an S3 object, in the format its key names | `bucket`, `key`, `key_prefix`, `path_style`, `region`, `profile`, `endpoint` |
| `aws-ssm` | every Systems Manager parameter under a path prefix | `prefix`, `value_format`, `poll_interval`, `region`, `profile`, `endpoint` |
| `aws-secrets` | one Secrets Manager secret whose value is a document, or every secret under a prefix | `name` or `prefix`, `value_format` (default `json` for one secret), `version_stage`, `poll_interval`, `region`, `profile`, `endpoint` |
| `azure-blob` | one config file held as a blob, in the format its name says | `service_url`, `container`, `blob`, `tenant_id`, `endpoint_credential` |
| `azure-keyvault` | one Key Vault secret whose value is a document, or every secret in the vault | `vault_url`, `name`, `name_prefix`, `value_format` (default `json` for one secret), `poll_interval`, `tenant_id` |
| `azure-appconfig` | the settings under a key prefix in an App Configuration store | `endpoint`, `prefix`, `label`, `sentinel_key`, `value_format`, `tenant_id`, `endpoint_credential` |
| `gcp-gcs` | one config file held as a Cloud Storage object, in the format its name says | `bucket`, `object`, `endpoint`, `endpoint_credential` |
| `gcp-secret` | one Secret Manager secret whose payload is a document, or a project's secrets | `project`, `location`, `secret`, `name_prefix`, `version`, `value_format` (default `json` for one secret), `poll_interval`, `endpoint`, `endpoint_credential` |
| `gcp-parameter` | one Parameter Manager parameter whose payload is a document, or every parameter under an ID prefix | `project`, `location` (default `global`), `parameter` or `prefix`, `value_format` (default `yaml` for one parameter), `poll_interval`, `endpoint`, `endpoint_credential` |

The AWS kinds share `region`, `profile` and `endpoint` (for LocalStack or
MinIO), applied over awsclient's ambient chain: SSO, shared profiles, instance
and pod identity, and the standard `AWS_*` variables. A single Secrets Manager
secret is decoded in its value format, so a JSON secret needs the `json` format
linked. The Azure kinds take their credential from azureclient's ambient
chain: environment, workload and managed identity, and the Azure CLI's login,
with an optional `tenant_id`. The GCP kinds take theirs from gcpclient's
Application Default Credentials (the metadata server, workload identity,
`GOOGLE_APPLICATION_CREDENTIALS`, gcloud's login); a project is always named,
because the credential says who you are, not whose data to read.

A GCP kind's `endpoint` changes the address it reads from. With an `https` address or a bare
host name under `googleapis.com`, nothing else is needed. With any other, say in
`endpoint_credential` which credential to use:

| `endpoint_credential` | Use it for |
|---|---|
| `none` | An emulator. No credential is looked up or sent. |
| `google` | A private host name that leads to Google. The Application Default Credentials are used, and an `http://` address is refused. |

Without it, the source is refused: a required source stops the tool, and an optional one is
left out with a warning. An `http://` address is an unencrypted connection, so it works only
with `none`, for all three kinds.

The address of an `azure-blob` source (`service_url`) or an `azure-appconfig` source (`endpoint`) follows the
same rule. With one of Azure's own `https` addresses nothing else is needed, in the public, US Government
and China clouds. With any other, say in `endpoint_credential` whether to send the Azure login there:

| `endpoint_credential` | Use it for |
|---|---|
| `none` | A server that needs no login. None is looked up or sent. |
| `azure` | A private host name or custom domain that leads to Azure. The ambient chain is used, and an `http://` address is refused. |

`azure-keyvault` has no such setting, because its client only asks for a login made out to the vault's own
domain.

Vault and Consul start from their providers' own conventions: vaultclient's
ambient chain (`VAULT_ADDR`, `VAULT_TOKEN`, `VAULT_NAMESPACE`) and Consul's
documented defaults (`CONSUL_HTTP_ADDR`, `CONSUL_HTTP_TOKEN`), with the slot's
settings overriding them. Their token may instead come through GTB's rungs,
the chain forges use: `auth.env` names a variable, `auth.keychain` a
`service/account` entry, and `auth.value` holds the token itself, which is
refused under CI. A Vault source is sensitive, so the core refuses to let a
key it defines be written into any layer that is not also sensitive, such as
the user's own file, wherever that sits in the stack: `config set` on such a
key is refused, naming the source. `value_format` makes a
Consul value that holds a document (`json`, `yaml`, ...) a subtree, in a format
the tool links.

Nothing renews a Vault token. The `vault` source takes its token once, when the
tool starts. A command finishes long before the token does, but a service can
outlive it. From then on Vault refuses every read, so `poll_interval` finds no
more changes. Only a restart with a new token recovers. For a
service, choose one of these:

- **A token that outlives the process.** Give it a TTL longer than the time
  between restarts.
- **Vault Agent.** Let the agent log in and renew, with its
  [API proxy](https://developer.hashicorp.com/vault/docs/agent-and-proxy/agent/apiproxy)
  adding its own token to each request. Set `VAULT_AGENT_ADDR`, and leave both
  the slot's `address` and its token unset.
- **Your own source kind.** Register one with `setup.RegisterConfigSourceKind`,
  around a client that you log in and renew.

An absent file contributes nothing, as the tool's own files do. A Kubernetes
ConfigMap or Secret mount is not a kind yet: it wants one layer per file, in an
order the author chooses, which is under investigation with go/config.
`keychain` is writable by default, the only kind that is, and needs the
`keychain` feature linked (`pkg/setup/keychain`); without it the source cannot
be built, so an optional keychain slot drops out and a required one stops the
tool. Before reading, it probes the keychain with a canary write, read and
delete under the reserved `credentials-keychain-probe` service, bounded by
`timeout` or, when that is unset, two seconds. A keychain that does not answer
in time (a wedged D-Bus session, a locked collection nobody unlocks) is treated
the same way: an optional slot drops out with a warning naming the probe, and a
required one stops the tool. The source resolves when the store is built, which
can prompt for an unlock, so a slot that expects a person to type a passphrase
should set `timeout` long enough for one.

See [spec 0204](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0204-the-config-stack-a-project-declares-and-orders)
D3 to D7, D11, D12 and D19.

## The tool's own format

A tool writes its own config file in one format, set by
`props.Tool.Config.Format`: `yaml` (the default), `toml`, `json` or `hcl`, the
four the family can edit, and the format must be linked. The file is named for
it, `config.<ext>`, through `props.Tool.ConfigFilename()`, both on the default
search paths and where `init` writes. `props.New` refuses a read-only format
here, since `init` writes the file and `config set` edits it.

Every init template fragment stays YAML, the tool's own included. `init` merges
the fragments across bundles as it always has, then writes the result through
the own format's codec (`setup.EncodeConfig`). The merge decodes and re-encodes,
so template comments never reached a user's file in any format; see
[spec 0204](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0204-the-config-stack-a-project-declares-and-orders)
revision R4. That applies to a fresh file. On an existing one, `init` leaves
the file as written and adds only the template keys it lacks, through the same
format-preserving edit `config set` uses, so a user's comments, order and
layout survive; `--clean` replaces it with the template instead. YAML the
framework writes is indented by two, as those edits are.
`config edit` and `config unset` decode the file they touch through
its own codec too, and `config edit` seeds a new JSON file with `{}` rather
than a comment JSON cannot hold.

Changing a tool's own format never converts anyone's file. A tool that finds
its config in the old format and none in the new one refuses to start, naming
both paths, rather than run on nothing or let auto-initialise write a fresh
file beside the old one. The hint is `<tool> config convert --from <old> --to
<new>` when the tool has the `config` command, and a manual conversion when it
does not; `doctor` reports the same as a failure. Commands that opt out of the
config check, `doctor` and `config convert` among them, still run, and an
explicit `--config` is never refused, because it names the file to read.
Automatic conversion was rejected: comments and formatting do not survive it,
and it would run where nobody is watching (spec 0204 D14).

## Key case

By default every key is folded to lower case as it enters the store, so
`Log.Level`, `LOG.LEVEL` and `log.level` are one key. That suits most tools: a
user who capitalises a key still gets the setting. A tool whose keys must keep
their case, because they name things outside it (an account ID, an environment
variable to export, a header), declares `props.Tool.Config.KeyCase: "exact"`,
which a generated project records as `properties.config.key_case: exact`
([how-to](../../../how-to/configure-the-config-stack.md#keep-keys-case-if-they-need-it)).
Every key is then kept as its source spells it.

The mode belongs to the whole tool, not to a layer, since one key read two
ways in two layers would have no defined precedence
([go/config spec 0015](https://gitlab.com/phpboyscout/go/config/-/wikis/specs/0015-key-case)
D1). Every store the framework builds for the tool takes it from one place,
`ConfigSpec.WithKeyCase`: the runtime store, the bootstrap store config sources
read their settings from, `init`'s editor, the candidate store `config unset`
and `config edit` validate in, and `pkg/props/test`'s default store. A key one
of them writes is the key every other reads.

In an exact tool:

- **`config get`, `set` and `unset` take the key as typed.**
  `config get Log.Level` does not find `log.level`, and `config set` on a new
  spelling adds a key.
- **The framework's own keys stay lower case.** `log.level`, `github.auth.env`
  and the rest are spelled that way, and `Log.Level` is a different key the
  framework never reads. `config validate` reports it as unknown, with a hint
  naming the key it most likely meant.
- **Environment variables match an existing key whatever its case.**
  `MYTOOL_LOG_LEVEL` sets `Log.Level` if a file spells it so, and sets
  `log.level` if nothing defines the key. A file holding two spellings makes
  the variable ambiguous, and the tool refuses it.
- **Masking and the project-file secret guard still match credential keys in
  any case.** `GitHub.Auth.Value` is not the key the framework reads a token
  from, but a value under it is still almost certainly a secret.
  `config migrate-credentials` is the exception: it moves the credentials the
  framework reads, so it looks only at their own lower-case keys.
- **Azure Key Vault compares secret names without regard to case.** Through an
  `azure-keyvault` source, a secret named `DB-Password` reads only as
  `DB-Password` in an exact tool, though the service answers to either
  spelling.

A folded tool also refuses a file whose keys collide when folded, rather than
loading one of them at random; see the
[migration note](../../../reference/migration/v0.x-config-keys-that-collide-in-case.md).
See [spec 0209](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0209-case-sensitive-config-keys).

## File-only keys

Every key the store resolves can be set from the environment, and in more
spellings than the key's own name. `MYTOOL_UPDATE_REQUIRE_SIGNATURE` sets
`update.require_signature`. In an exact tool, `MYTOOL_update_require_signature`
does too. And `MYTOOL_UPDATE=x` replaces the whole `update` section, in either
mode. A variable inherited from a shared CI environment can therefore loosen a
security setting the tool's config file holds, and refusing a list of variable
names cannot close every spelling.

A tool that needs some keys out of the environment layer's reach declares them
as go/config filter patterns, where `*` is one whole segment and a final `**`
is everything below. A pattern with `*` inside a segment, such as
`update.require_*`, or with a space in it is refused, because go/config would
match it literally and it would protect nothing:

```go
props.Tool{
    EnvPrefix: "MYTOOL",
    Config: props.ConfigSpec{
        FileOnly: []string{"update.**", "config.sources.**"},
    },
}
```

A generated project writes the list in `.gtb/manifest.yaml` as
`properties.config.file_only` and regenerates. `gtb set` and the wizard leave
it alone, so it changes only where someone reads it.

The root wraps the env backend in `config.Filtered` with those patterns, plus
every section above each one as an exact path. So `update.**` also denies
`update`, which stops `MYTOOL_UPDATE=x`, and `update.require_signature` denies
`update` but leaves `MYTOOL_UPDATE_CHANNEL` working. The filter matches the
key a variable maps to, after the env backend has resolved its spelling, so
every spelling is covered at once. Only the env layer is filtered. Config files,
embedded defaults, flags and config sources still set a file-only key. The
bootstrap pass that reads `config.sources.<name>` settings is filtered too, so
`config.sources.**` stops a variable pointing a source somewhere else.

The filter covers the env layer, which is every `MYTOOL_` variable. The
framework also reads three variables by name, outside the store, and each one
stands for a key: `TELEMETRY_ENABLED` for `telemetry.enabled`,
`TELEMETRY_LOCAL` for `telemetry.local_only` and `AI_PROVIDER` for
`ai.provider`. When that key is file-only, the variable is ignored too, and
warned about like a prefixed one: it neither switches telemetry on nor skips
the consent prompt, `init` does not write it into the config file, and it does
not pick a chat provider. Code that reads one of these variables goes through
`Props.LookupByNameEnv`, which applies the rule. A variable a library reads by
name for itself is outside it
([spec 0214 D11](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0214-a-tool-can-keep-config-keys-out-of-the-environment)).

A variable aimed at a file-only key does not stop the tool. The tool runs on
the file's value and warns once per command, naming each variable and never
its value. `Props.WithheldEnv` holds the names for the command's own store, and
`doctor`'s "File-only config keys" check lists the patterns and warns when a
variable was ignored on that run.

gtb declares nothing file-only itself. In a config directory inside a git
checkout, the environment and flags are the deliberate way to set the
security-sensitive keys, and a framework default would remove that way out.
See [spec 0214](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0214-a-tool-can-keep-config-keys-out-of-the-environment).

## Keys a project file may never set

A tool that keeps secrets in config needs a committed `.<tool>.yaml` never to
acquire one by editing. The framework's protected keys don't cover a tool's own
keys, and `config trust` admits them anyway. So a tool declares patterns, in
file-only's grammar, for keys no project-local file may set, trusted or not:

```go
props.Tool{
    Config: props.ConfigSpec{
        NotFromProject: []string{"accounts.**"},
    },
}
```

A generated project writes the list in `.gtb/manifest.yaml` as
`properties.config.not_from_project` and regenerates. As with `file_only`,
`gtb set` and the wizard leave it alone.

What it does:

- **On load**, the project file loses every covered key, with a WARN naming the
  file and the keys, whether or not it is trusted. A value other than a map at a
  section above a pattern is dropped too, so `accounts: none` cannot replace the
  user's `accounts` section. A key below a covered one is covered too, so
  `accounts.*` keeps out `accounts.github.token`. Keys match in any case, in
  either key mode.
- **The user's config, sources, flags and the environment** still set a covered
  key, the environment unless the key is also file-only.
- **On write**, `config set` sends a covered key to the user's config when it
  would otherwise land in a trusted project file, and says where it went. Any
  other write through the store into a trusted project file is refused with
  `props.ErrConfigNotFromProject`. A removal pinned to the project file is
  allowed, so a covered key can be cleaned out of it. A key typed into the file
  with `config edit` is dropped on the next load.
- **`doctor`'s "Project-denied config keys" check** lists the patterns and warns
  with the keys dropped on that run, which `Props.DroppedProjectKeys` holds.

A user config file in a config directory inside a git checkout is not a project
file, and keeps a covered key. See
[spec 0231](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0231-a-tool-can-keep-keys-out-of-project-files).

## Initialiser integration

[Tool initialisers](../setup/initialisers.md) work against two narrow surfaces:
`IsConfigured(cfg config.Reader)` checks existing state against a pinned view, and
`Configure(p, cfg setup.Editor)` writes new values through `cfg.Set(...)`, the
`setup.Editor` routes writes through the store's transactional `Apply`, so
template comments in the user's file survive the wizards.

## Sensitive-value masking

Masking lives in GTB's `config` **command** (`pkg/cmd/config/sensitive.go`), not in the
container: the module never inspects values for sensitivity. `config get` / `config
list` render secrets as `****<tail>` using three independent strategies:

1. **Declared literals**: every plaintext credential key the credential registry
   declares for the tool's enabled features (`github.auth.value`, `bitbucket.username`,
   `anthropic.api.key`, ...) is masked by name, exactly. The pointer keys beside them are
   not: `github.auth.env` holds the *name* of an environment variable and
   `github.auth.keychain` a service/account reference, and a listing that hides them
   cannot show where a credential comes from.
2. **Names that mean a secret**: one list (`internal/secretname`), shared with `doctor report`
   and the warning `config set` gives before writing a credential to a project file.
    - The last part of the key contains `token`, `password`, `passwd`, `pwd`, `passphrase`,
      `secret`, `api_key` or `auth`, or ends in `private_key` or `access_key`.
    - The last part is exactly `key`, `pass`, `bearer`, `credential` or `credentials`.
    - The key sits in a section whose name ends in a word from the first point, apart from
      `auth`. So `tokens.laptop` and `db.password.main` are masked.

   Names that only look alike stay readable: a key ending in `.env` or `.keychain`, which says
   where a secret is kept, `author`, amounts such as `token_count`, `max_tokens` and
   `secret_token_count`, and settings such as `gitlab.ssh.key.type`, `update.key_source` and
   `signing.key_id`.
3. **Value-content matching**: whatever the key, a known token pattern (e.g. `ghp_…`,
   `github_pat_…`), a `Bearer …` value, or text that names a secret of its own, such as
   `{token: …}` or `password=…`.

Each value inside a section or a list is masked by its own full key, so `config get github`
hides `github.auth.value` and shows `github.auth.env`. When the key you ask for, or a list, is
itself sensitive, everything under it is masked, pointers included.

Any other value goes through [`redact.String`](../redact.md), which hides a credential inside a
URL. It can also change an ordinary value that looks like one: `--key=/etc/k.pem` prints as
`--key=***`, and a 64-character SHA-256 as `<redacted-token>`. A script that needs the exact
value should use `config get <key> --unmask`.

Tool authors extend it via functional options:

```go
cmdconfig.NewCmdConfig(props,
    cmdconfig.WithKeyPattern("credential"),
    cmdconfig.WithValuePattern(regexp.MustCompile(`^sk-[A-Za-z0-9]{32}$`)),
)
```

## Naming the variable behind a key

A refusal about a configuration value should say where the value came from,
because a value from a stray `<PREFIX>_*` variable looks exactly like one from the
config file. `setup.EnvVariablesFor(snapshot, key)` returns the environment
variables that supplied a key, or any key beneath it, sorted and empty when the
environment supplied none. It answers for a whole block as well as a leaf, so a
tool that validates `announce` as a unit can still name the
`MYTOOL_ANNOUNCE_FLAGS` that broke it:

```go
snap := props.Config.View().Snapshot()
if names := setup.EnvVariablesFor(snap, "announce"); len(names) > 0 {
    return errors.WithHintf(err, "set by environment variable %s", strings.Join(names, ", "))
}
```

`config validate` uses it for every error and warning it prints (spec 0205).

A tool that reads one of its own `<PREFIX>_*` variables directly, with
`os.Getenv` rather than through the store, should declare it so `doctor` does not
report it as a stray key:

```go
func init() {
    setup.DeclareEnvVariable("MYTOOL_PLUGIN_DIR")
}
```

## Relationship with `init` and `config`

| Workflow | Command |
| :--- | :--- |
| First-run bootstrap | `init` |
| Re-configure a subsystem interactively | `init <subsystem>` (e.g. `init ai`) |
| Read / write / remove a single value | `config get` / `config set` / `config unset` |
| Find where config actually lives | `config path` (backed by the store's declared file layers) |
| Hand-edit the file safely (re-validated) | `config edit` |
| Inspect all resolved config | `config list` |
| Validate config against schema | `config validate` |

Both `InitCmd` and `ConfigCmd` should be disabled in containerised services where local
YAML config is not applicable.

## Related

- **Module docs:** [config.go.phpboyscout.uk](https://config.go.phpboyscout.uk)
- **How-to:** [Test code that uses configuration](../../../how-to/test-configuration.md),
  [Bind flags to config](../../../how-to/bind-flags-to-config.md),
  [React to config changes](../../../how-to/config-hot-reload.md),
  [Validate component config](../../../how-to/validate-component-config.md)
- **Assets:** [Embed custom assets](../../../how-to/embed-custom-assets.md)
