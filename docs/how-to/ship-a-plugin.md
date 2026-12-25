---
title: Ship a plugin
description: Build, sign and deliver a plugin for a gtb tool, ship upgrades, and ask the host for secrets and config, with what your users see at each step.
date: 2026-12-22
tags: [how-to, plugins, signing, sdk, release]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Ship a plugin

To ship a plugin, build `<tool>-<name>` for each platform, sign every binary
with a plugin key the tool embeds, and deliver the binary with its `.sig`.
Your users put both in the tool's plugin directory and run
`<tool> plugin trust <name>`. Each upgrade repeats the build, the signature and
the trust.

This guide assumes a plugin written with the
[go/plugin SDK](https://plugin.go.phpboyscout.uk) and a tool
with the plugin host enabled. [Ship your first plugin](../tutorials/ship-your-first-plugin.md)
builds both from nothing.

## Name it

A plugin named `deploy` for the tool `mytool` is the executable
`mytool-deploy`, or `mytool-deploy.exe` on Windows. The name must match
`^[a-z][a-z0-9-]{0,62}$`, and `plugin.Main` takes the same name as its `Name`.

It can't share a name with one of the tool's own commands or aliases. A plugin
whose name is taken is skipped with a warning, and `doctor` fails naming it.
`plugin`, `plugins`, `help`
and `completion` are always taken.

## Build for each platform

The plugin is an ordinary Go program, so cross-compile it as one:

```bash
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 \
    go build -o "dist/${target%/*}_${target#*/}/mytool-deploy$([ ${target%/*} = windows ] && echo .exe)" .
done
```

GoReleaser does the same job if you already use it: set the binary name to
`mytool-deploy` and add a signing step for each binary.

## Sign every binary

The host checks each plugin's detached OpenPGP signature against the plugin
keys built into the tool. Sign each binary with
[sigillum](https://sigillum.phpboyscout.uk):

```bash
sigillum sign --backend aws-kms --key-id alias/mytool-plugins \
  --public-key plugin-key.asc dist/linux_amd64/mytool-deploy
```

That writes `mytool-deploy.sig` beside the binary. The signature belongs to
those exact bytes, so sign after any step that changes them, such as
stripping or notarising.

For a key kept in a file, use `--backend local --key-id plugin-key.pem`. The
`local` backend signs only with RSA keys.

The key has to be one the tool already embeds. A plugin signed by a key the
tool doesn't hold is refused at `plugin trust`. To add a key, run
`gtb enable plugins --public-key <file>` in the tool's project and release the
tool. Running it again adds a key rather than replacing one, so give a rotated
key a new file name: a file with the same name and different content is
refused. A partner's key, endorsed by yours, goes in with `--partner <file>`
and `--endorsement <sig>` instead.

## Deliver it

Ship each binary with its `.sig`, for example in one archive per platform.
Your users put both files in the tool's plugin directory: `plugins/` under the
tool's config directory, which is `~/.mytool/plugins` unless the tool uses the
XDG layout.

To keep the binary elsewhere, such as where a package manager installs it,
put an entry file `mytool-deploy.path` in the plugin directory holding one
absolute path to the binary. The `.sig` then sits beside the binary, not
beside the entry file.

The binary, the entry file and every directory above either must be owned by
the user or root and writable by nobody else. The one exception is a
root-owned sticky directory such as `/tmp`, which is allowed above the plugin's
directory but not as it. Tell your users to run
`chmod go-w` on the files if their umask leaves them group-writable, because
otherwise the host refuses the plugin and names the file to fix.

## What your users run

```bash
mytool plugin trust deploy
```

```text
trusted deploy sha256:98485cbfd2a91fe5f3d03970f5d51094060996da548e71384eee847a37404e9e
  signed by 117948C1D68556A30B5B461A5DE872F2484FC8BC
  commands: show
  may read config github.url.api
  may ask for secret plugins.deploy.token
  its commands run in the folder you are in, and files there can affect them
```

It lists every secret the plugin may ask for, and every config path it may read
outside its own `plugins.deploy` section. The trust is recorded by the time
your users read this, so someone who doesn't like what they see runs
`mytool plugin trust deploy --forget`. Otherwise `mytool deploy <command>` runs it. An administrator can trust it
for every user on a machine with `plugin trust deploy --system --as <user>`;
the [plugin reference](../reference/cli/plugin.md) covers the flags.

## Ship an upgrade

Build, sign and deliver the new version as before. Until each user trusts the
new build, the tool refuses it, and what they see tells them why:

- **The binary is replaced but the old `.sig` is still there:**

    ```text
    ERROR deploy: the plugin's signature does not verify: openpgp: invalid signature: RSA verification failure: signature verification failed
    ```

    Ship the `.sig` with every build.

- **The new build is signed but not trusted yet:**

    ```text
    ERROR deploy: trust this build with `plugin trust deploy`: the plugin has changed since it was trusted
    ```

Trusting it again shows anything the new build asks for that the last one
didn't, marked `(new)`, and lists anything it no longer asks for:

```text
  may ask for secret plugins.deploy.token (new)
```

So a new build can't widen what it reads without the user seeing it. Say in
your release notes when a build asks for more, and why.

## Read and write files

Your commands run in the folder the user ran the tool from, so open a relative
path as you would in any command. `mytool deploy render ./site.yaml` finds the
user's file. A relative path in config is read from the same folder.

Write output only where the user told you to, through a flag, an argument or a
setting you declare:

```go
{
	Name:  "render",
	Args:  plugin.Args{Min: 1, Max: 1},
	Flags: []plugin.Flag{{Name: "out", Type: plugin.String}},
	Run: func(ctx context.Context, inv *plugin.Invocation) error {
		out, _ := inv.String("out")
		// read inv.Args[0], write to out
	},
},
```

For scratch files use `os.MkdirTemp("", ...)`. It gives you a private directory
that is deleted when the run ends, and so is `HOME`.

The user may be in a repository they don't know. Turn off any lookup a library
makes for settings in the current folder, such as a `.env` file. On Windows, load
libraries by their full path. A command that runs for a long time there stops the
user deleting or renaming the folder, so change to another one if you don't need it.

## Ask for a secret

List the secret in `Secrets`, under your plugin's own `plugins.<name>.`
section, and ask for it when a command needs it:

```go
const tokenKey = "plugins.deploy.token"

plugin.Main(&plugin.Plugin{
	Name:    "deploy",
	Host:    "mytool",
	Secrets: []string{tokenKey},
	// ...
})

func run(ctx context.Context, inv *plugin.Invocation) error {
	token, err := inv.Secret(ctx, tokenKey)
	// ...
}
```

Your users point the key at the secret the same way gtb handles its own
credentials, by an environment variable, a keychain entry or a literal value:

```yaml
plugins:
  deploy:
    token:
      env: DEPLOY_TOKEN
```

The host resolves the secret on every ask, so a rotated credential is picked
up without a restart. A secret outside `plugins.<name>.` is refused, and so is
one the trust record doesn't approve.

## Read config

Declare a protobuf message for your settings, for example in
`deploypb/deploy.proto`:

```proto
syntax = "proto3";

package deploy;

option go_package = "example.com/mytool-deploy/deploypb";

message Config {
  string region = 1;
  repeated string targets = 2;
  Forge forge = 3;
}

message Forge {
  ForgeURL url = 1;
}

message ForgeURL {
  string api = 1;
}
```

Generate the Go type with `protoc` and
[protoc-gen-go](https://pkg.go.dev/google.golang.org/protobuf/cmd/protoc-gen-go):

```bash
protoc --go_out=. --go_opt=paths=source_relative deploypb/deploy.proto
```

Set the message as the plugin's `Config`:

```go
Config: &deploypb.Config{},
```

The host fills it from the `plugins.<name>` section, field by field:

```yaml
plugins:
  deploy:
    region: eu-west-2
    targets: [web, worker]
```

A command decodes it with `inv.Config`:

```go
var cfg deploypb.Config
if err := inv.Config(&cfg); err != nil {
	return err
}
```

To read the tool's own config, such as a forge's URL, name the key and the
field it fills in `ConfigKeys`:

```go
ConfigKeys: []plugin.ConfigKey{{Key: "github", Field: "forge"}},
```

Only the fields your message declares cross. `Forge` declares `url`, which
declares `api`, so the host reads `github.url.api` and leaves the token in the
same section behind. The message has to follow the shape of the config: a field
that names a section must be a message, and a `string url` here would be
refused on every run, because `github.url` is a section.

Lists and maps of messages are read the same way, entry by entry.
`plugin trust` shows the user every path you read outside your own section:

```text
  may read config github.url.api
```

A key that names a host credential, such as `github.auth.value`, is refused.
A credential reaches a plugin only as a secret it asks for. The
[plugins explanation](../explanation/components/plugins.md#running-a-plugin)
lists every rule.

## If a key leaks, or a build is bad

The tool's author revokes it with a list signed by `sigillum revoke`, and the tool
refuses it from then on. Revoke the key if it leaked. Revoke only the build if one
release is bad, and your other builds keep running. The commands are in
[Revoking a key, a build or a version](../explanation/components/plugins.md#revoking-a-key-a-build-or-a-version).

## Related

- [plugin reference](../reference/cli/plugin.md)
- [Plugins explanation](../explanation/components/plugins.md)
- [The go/plugin SDK docs](https://plugin.go.phpboyscout.uk), and its [API on pkg.go.dev](https://pkg.go.dev/gitlab.com/phpboyscout/go/plugin)
  and [its repository](https://gitlab.com/phpboyscout/go/plugin)
