---
title: Ship your first plugin
description: Give a gtb-generated tool a plugin key, build a plugin with the go/plugin SDK, sign it, trust it and run it as one of the tool's own commands.
date: 2026-12-22
tags: [tutorial, plugins, signing, sdk, generator]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Ship your first plugin

By the end of this, `mytool` runs a command it wasn't built with. You'll write
`greeter`, a separate program built on the go/plugin SDK. You'll sign it with a
key the tool carries, trust it once, and then run `mytool greeter greet Ada` as
if `greet` had always been there.

A plugin suits a command that's heavy, changes on its own schedule, or belongs to
someone else: the tool stays small, and nothing runs until you've said you trust
it. The [plugins explanation](../explanation/components/plugins.md) covers the
design.

Allow about twenty minutes.

!!! warning "Plugins are a preview"
    The plugin host ships in v0.59.0 as a preview. Until the review of its
    transport credentials passes, a tool that hosts plugins says so in
    `version` and in `doctor`. Everything below works; the label is about that
    review.

## Before you start

- **`mytool`**, the project from [Build your first CLI](build-your-first-cli.md).
  Its directory sits in a folder of its own, and every step starts from that
  folder unless it says otherwise.
- **gtb v0.59.0 or later.** Everything below was run against the v0.59.0
  release candidate.
- **[sigillum](https://sigillum.phpboyscout.uk)** on your `PATH`. gtb doesn't
  make or use signing keys itself; sigillum does.
- **Go**, at the version `mytool/go.mod` asks for.
- **Linux or macOS.** Windows works too, but the commands below are written for
  a Unix shell.

## Make a plugin key

The tool only runs plugins signed by a key it was built with. Make one:

```bash
sigillum keys generate --algorithm rsa \
  --name "mytool plugins" --email plugins@example.org \
  --output plugin-key.asc
```

```text
INFO  Generated OpenPGP keypair algorithm=rsa public_output=plugin-key.asc private_output=plugin-key.pem ...
WARN  Move the private-half file to offline storage now. private_output=plugin-key.pem
```

You now have two files. `plugin-key.asc` is the public half, which goes into
the tool. `plugin-key.pem` is the private half, which signs plugins.

Two things to know at this step:

- **Use RSA.** sigillum's `local` backend signs OpenPGP signatures with RSA keys
  only, so an Ed25519 key would fail at the signing step.
- **Keep `plugin-key.pem` out of any repository.** Anyone holding it can sign a
  plugin your tool will accept. For a real release key, keep it in a KMS rather
  than a file: [Put the signing key in KMS](put-the-signing-key-in-kms.md) shows
  how, and `sigillum keys mint` makes a plugin key the same way.

## Give the tool the plugin host

The host is a feature you turn on. Do that and embed the public key in one go:

```bash
cd mytool
gtb enable plugins --public-key ../plugin-key.asc
```

```text
INFO  Regenerating root command...
INFO  Running go mod tidy...
INFO  Running golangci-lint run...
WARN  Plugins are a preview: the plugin transport's credentials are still under review.
INFO  Embedded internal/trustkeys/plugins/plugin-key.asc
```

That writes `cmd/mytool/plugins.go`, which links the host into the binary, and
copies the key into `internal/trustkeys/plugins/`. It also updates the root command,
`go.mod`, `go.sum` and `.gtb/manifest.yaml`. Commit everything `git status` shows.

Rebuild and look at the new command:

```bash
just build
./bin/mytool plugin --help
```

```text
Manage the tool's plugins

Usage:
  mytool plugin [command]

Aliases:
  plugin, plugins

Available Commands:
  trust       Trust a plugin's current build
```

## Write the plugin

A plugin is its own Go module. Make one beside `mytool`:

```bash
cd ..
mkdir mytool-greeter && cd mytool-greeter
go mod init github.com/myorg/mytool-greeter
go get gitlab.com/phpboyscout/go/plugin@v0.3.0
```

Put this in `main.go`:

```go
// Command mytool-greeter is a plugin for mytool that greets someone.
package main

import (
	"context"
	"fmt"
	"strings"

	"gitlab.com/phpboyscout/go/plugin"
)

func main() {
	plugin.Main(&plugin.Plugin{
		Name:    "greeter",
		Host:    "mytool",
		Version: "0.1.0",
		Commands: []*plugin.Command{{
			Name:  "greet",
			Short: "Greet someone by name",
			Args:  plugin.Args{Min: 1, Max: 1},
			Flags: []plugin.Flag{{Name: "shout", Type: plugin.Bool, Usage: "greet in capitals"}},
			Run:   greet,
		}},
	})
}

func greet(_ context.Context, inv *plugin.Invocation) error {
	msg := "Hello, " + inv.Args[0] + "!"

	if shout, _ := inv.Bool("shout"); shout {
		msg = strings.ToUpper(msg)
	}

	_, err := fmt.Fprintln(inv.Stdout(), msg)

	return err
}
```

`plugin.Main` does all the talking to the host. You declare the commands, their
arguments and flags, and the host builds real `mytool` commands from them,
`--help` included. `Run` gets the parsed arguments and flags on the
`Invocation`, and writes through it rather than to `os.Stdout`.

## Install the plugin

The tool looks for plugins in `~/.mytool/plugins`, named `mytool-<plugin>`.
Build straight into it:

```bash
mkdir -p ~/.mytool/plugins
chmod go-w ~/.mytool ~/.mytool/plugins
go build -o ~/.mytool/plugins/mytool-greeter .
chmod go-w ~/.mytool/plugins/mytool-greeter
```

The `chmod` lines matter. The host refuses a plugin that anyone but you (or
root) could change, and that covers every directory above it, your home
included. With a umask that leaves new files group-writable, which some
systems use by default, you'd otherwise see this:

```text
ERROR /home/you/.mytool/plugins can be written by other users: the plugin cannot be run from where it is hints="Remove group and other write permission, for example with chmod go-w."
```

The error names the file or directory to fix, and `mytool doctor` reports the
same thing.

## Sign it

```bash
sigillum sign --backend local --key-id ../plugin-key.pem \
  --public-key ../plugin-key.asc ~/.mytool/plugins/mytool-greeter
```

```text
INFO  Signed file backend=local ... output=/home/you/.mytool/plugins/mytool-greeter.sig ... fingerprint=117948C1D68556A30B5B461A5DE872F2484FC8BC
```

The signature lands beside the plugin as `mytool-greeter.sig`. Your
fingerprint will differ.

## Trust it

Back in `mytool`, the plugin already shows up as a command:

```bash
cd ../mytool
./bin/mytool greeter greet Ada
```

```text
ERROR greeter: trust it with `plugin trust greeter`: the plugin is not trusted
```

Finding a plugin isn't the same as running it. Trust it:

```bash
./bin/mytool plugin trust greeter
```

```text
trusted greeter sha256:e6f13504b0c66b195b0dd03ebab2ac604793407e29950fc6bba5ced04ed83356
  signed by 117948C1D68556A30B5B461A5DE872F2484FC8BC
  commands: greet
  its commands run in the folder you are in, and files there can affect them
```

`plugin trust` checked the signature against the key built into the tool,
started the plugin once to ask what it offers, and recorded its digest in
`~/.mytool/plugins.yaml`. It also prints any secret the plugin may ask for, and any config outside its
own section that it reads, so
read that part before you trust a plugin someone else wrote. `greeter` asks
for nothing.

## Run it

```bash
./bin/mytool greeter greet Ada
./bin/mytool greeter greet Ada --shout
```

```text
Hello, Ada!
HELLO, ADA!
```

It's a command like any other, help included:

```bash
./bin/mytool greeter greet --help
```

```text
Greet someone by name

Usage:
  mytool greeter greet [flags]

Flags:
      --shout   greet in capitals
```

And `doctor` reports on it:

```bash
./bin/mytool doctor
```

```text
  [!!] Plugin host: plugins are a preview feature: the plugin transport's credentials are still under review
  [OK] Plugin verification: plugins are checked against the keys the tool was built with
  [OK] Plugin trust files: readable
  [OK] Plugins: 1 plugin(s) trusted
  [OK] Plugin revocation: this tool has no revocation authority, so it reads no plugin revocation list
```

Those are the plugin lines; doctor prints its other checks around them.

## Where this leaves you

Your tool carries a plugin key, finds plugins in `~/.mytool/plugins`, and runs
only the builds you've trusted. Rebuild `greeter` and the tool refuses it until
you sign it and trust it again, which is how an upgrade works.

## What to read next

- [Ship a plugin](../how-to/ship-a-plugin.md): releasing a plugin, upgrading
  it, asking for config and secrets, and what your users see when a new build
  asks for more.
- [plugin reference](../reference/cli/plugin.md): every `plugin trust` flag,
  including trusting a plugin for every user.
- [Plugins explanation](../explanation/components/plugins.md): how the host
  finds, verifies and runs a plugin.
- [The go/plugin SDK](https://plugin.go.phpboyscout.uk):
  commands, flags, config and secrets from the plugin's side.
