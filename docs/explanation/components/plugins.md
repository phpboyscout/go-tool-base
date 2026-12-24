---
title: Plugins
description: How a gtb tool finds, verifies, trusts and runs plugin executables, and revokes the keys that sign them.
---

# Plugins

`pkg/pluginhost` lets a tool ship heavyweight commands as separate executables,
called plugins. The tool lists each plugin as a command and runs it only once it
is trusted. Trusting a plugin checks its signature against a plugin key built
into the tool, then records its digest. A new build, a stranger's signature or a
revoked key is refused, and the error names the fix.

The design is [spec 0223](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0223-a-tool-can-ship-heavyweight-commands-as-a-plugin).
A plugin is written with the
[go/plugin SDK](https://plugin.go.phpboyscout.uk), which
needs nothing from gtb. To build one from nothing, follow
[Ship your first plugin](../../tutorials/ship-your-first-plugin.md). To release
and upgrade one, see [Ship a plugin](../../how-to/ship-a-plugin.md), and for
`plugin trust` itself, the [plugin reference](../../reference/cli/plugin.md).

!!! warning "Plugins are a preview"
    The plugin transport's credentials are still under review (spec 0223 D22).
    Until that review passes, a tool that hosts plugins says so in `version`
    and with a doctor warning, and gtb labels the feature "preview" wherever it
    offers it.

!!! note "What a plugin run does not do yet"
    Progress is logged at debug level rather than drawn.

## Linking the host

The host is a link: a blank import from the tool's `main` gives the tool plugins,
and a binary without it has no `plugin` command.

A generated tool gets it by choosing the `plugins` feature, which is off unless
asked for: `gtb generate --features ...,plugins`, or
[`gtb enable plugins`](../../reference/cli/enable-disable.md#plugins) on an
existing project. Either writes `cmd/<tool>/plugins.go`, the trust-keys
package's `internal/trustkeys/plugins.go` with its `plugins/` directory, and two
constants in the root that fix verification and the key source.
`gtb generate --plugin-key` and `gtb enable plugins --public-key` embed the
plugin key there, and a re-run of `enable` adds a rotated key or a partner.
Without one, an interactive `generate` with `sigillum` on the `PATH` offers to
make the key, and a host left keyless is warned about at generate and refuses
its plugin commands at run time.

```go
import _ "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
```

The import declares the `plugins` feature (`props.PluginsCmd`) and contributes:

- the `plugin` command (alias `plugins`), with `plugin trust`;
- a top-level command for each plugin found;
- doctor's plugin checks.

None of these commands is published over MCP, whatever the tool's MCP lists
say, so an MCP client can neither run nor trust a plugin.

The host's security settings live on `props.Tool.Plugins` and are fixed when
the tool is built. No config key, flag or environment variable changes them.

| Field | Meaning |
| :--- | :--- |
| `Keys` | The armored public plugin key, or keys. A tool with none refuses every plugin, says so in `version` and fails doctor, unless it was built with verification off. Its own commands are unaffected. |
| `Partners` | Partner keys, each with an endorsement: a detached signature by the plugin key over the partner key's fingerprint. A partner without a valid endorsement is ignored, and doctor fails. |
| `KeySource` | `embedded` (the default), `external` or `both`. With `external` or `both`, `plugin trust` also requires the plugin key published over WKD to be the key that signed. |
| `KeyEmail` | The plugin key's WKD address. Leave it empty, as a generated tool does, and the host reads it from the keys: every plugin key must carry exactly one shared email in its user IDs, or `external` and `both` fail. |
| `Unverified` | Run plugins without checking who signed them. Such a build warns on every plugin run, fails doctor and says so in `version`. |
| `RevocationList`, `RevocationListSignature` | A plugin revocation list built into the tool. |
| `RevocationListURL` | Where `plugin trust` and the update check fetch the current revocation list. |

## Where plugins are found

Plugins live in the tool's plugin directory, `plugins/` under the tool's config
directory (`~/.<tool>/plugins` by default). A plugin named `heavy` for the tool
`mytool` is either:

- the executable `mytool-heavy` (`mytool-heavy.exe` on Windows), or
- an entry file `mytool-heavy.path` holding one absolute path to the executable
  elsewhere.

Its signature, `<executable>.sig`, sits beside the executable, not beside the
entry file. A name must match `^[a-z][a-z0-9-]{0,62}$`; other files are ignored.

The plugin, its entry file and every directory above either must be owned by
you or root and writable by nobody else. A root-owned sticky directory such as
`/tmp` is allowed further up, but not as the plugin directory itself or as the
directory holding an entry file's executable. On Windows, Administrators, SYSTEM and TrustedInstaller count as root.

Links are resolved before these checks, and the host then reads the file the
checks ran on, not the link. A link in a directory others can write therefore
cannot be repointed to other bytes after the check. This holds with
verification off too, where nothing else would notice.

A plugin whose name is already taken by a command, or an alias, is skipped with
a warning, and doctor fails naming it. `plugin`, `plugins`, `help`
and `completion` are always taken.

## Trusting a plugin

```text
mytool plugin trust heavy                        trust it for you
mytool plugin trust heavy --system --as alice    trust it for every user (as root)
mytool plugin trust --list                       list trusted plugins
mytool plugin trust heavy --forget               stop trusting it
```

`plugin trust` checks the plugin's signature, then launches it once to ask what
it offers. It records the digest, the fingerprint of the key that signed it, the
plugin's commands, and the config paths and secrets it asks for, in
`plugins.yaml` in the tool's config directory, and prints what it approved
(D35, D45). It refuses a plugin whose definition breaks the plugin library's
rules, which are the same ones a plugin author's tests check. Examples are a flag
declared twice, a flag a parent command already passes down, a shorthand already
taken, a config key that fills no field, and a config field that would carry a
secret. It also refuses a plugin with a flag the tool takes for itself, by name or
shorthand, and names the flag. Every run checks the same rules again (D80). So a
plugin you trusted with a tool built from source before v0.59.0 can be refused
now, until its author fixes it. Trusting a new build marks each config path or
secret it asks for that the last build did not with `(new)`, and lists what it no
longer asks for,
so a new build cannot widen its reach unnoticed. When the proxy the plugin is
sent carries a password, it says so: the plugin, and any process it starts,
hold that password (D66).

A record in `/etc/<tool>/plugins.yaml` trusts a plugin for every user.
`plugin trust <name> --system --as <user>` writes one, run as root. It checks
the signature as root, then launches the plugin to describe itself as `<user>`,
with that user's uid, gid and groups and a run directory that user owns, so
root never runs the plugin. `--as` is required, and refuses root: name the
unprivileged user who will run it.
It shows what it would record (the digest, signer, commands, and the config paths
and secrets the plugin asks for) and writes the system file only once you agree.
With no terminal attached it refuses unless you pass `--yes` (D55). The run
directory is made under the system's temporary directory, which `<user>` needs
to be able to reach.

`plugin trust <name> --system --forget` removes a system record and runs
nothing, so it takes no `--as`. Both need root, and both are refused on Windows
and on a build with verification off. The system file is
readable by everyone (mode 0644), since every user's plugins depend on it, and
your own is readable only by you (0600). The host creates `/etc/<tool>` at
0755 whatever root's umask; if you create it yourself, every user needs search
permission on it, or every plugin is refused for them.

Replacing a plugin with a new build is how it is upgraded: run `plugin trust`
again. Until then the new build is refused, because its digest no longer
matches.

When a plugin runs, the host reads it once, checks the signature of the bytes it
read, then looks for a record whose digest matches: yours first, then the
system's. It makes no network call. If either trust file cannot be read, every
plugin is refused and the other file is never used in its place.

## Revoking a key, a build or a version

A signed plugin revocation list withdraws trust from three things:

| Revoked | What happens |
|---|---|
| A plugin key | Every plugin signed by it is refused. The refusal names the key and the date. |
| One build of a plugin | That build is refused, and the refusal gives its digest and the date. Other builds signed by the same key still run. |
| A version of the tool | A plugin whose author built in [the check](https://plugin.go.phpboyscout.uk/how-to/refuse-a-revoked-host/) refuses to run on that version. The host passes it every signed list it holds. |

The list is signed by the tool's plugin revocation authority, one minisign key set in
`props.Tool.Plugins.RevocationAuthority`, and names the tool it is for. It only
revokes. It never adds a key, because only a new build of the tool adds a plugin
signer.

Make the authority key with [sigillum](https://sigillum.phpboyscout.uk), and keep its
private half offline:
[before you ship your first plugin](https://sigillum.phpboyscout.uk/how-to/revoke-a-plugin/#before-you-ship-your-first-plugin)
has the steps. The same tool signs the lists, with `sigillum revoke`, which needs sigillum
v0.9.0 or later.

The host reads a list from three places:

- the one built into the tool;
- one beside the plugin's executable, `<executable>.revocations.json` with its
  `.minisig`;
- the keys site, fetched from `RevocationListURL` by `plugin trust` and by the
  update check, whenever it probes for a new version.

The host fetches from the keys site only when the tool has a revocation authority
to verify the list, and only from an `https` URL with no user information, no
placeholder host such as `example.com`, no control character and at most 2,048
bytes. Otherwise it logs a warning and fetches nothing. The update check's
probe skips pinned, package-managed and unattended runs, development builds and
tools built without the `update` command. It runs at most once per check interval,
24 hours by default, so the fetch does too. A fetch that fails is tried again at
the next check. The fetch doesn't need the updater, so it still runs when the
updater can't start.

A tool generated by gtb sets the key, embeds its list and names its keys site with
`gtb enable plugins --revocation-authority`, `--revocation-list` and
`--revocation-url`, which need release signing (see
[`enable plugins`](../../reference/cli/enable-disable.md#plugins)). To revoke
something:

1. Sign a new list with [`sigillum revoke`](https://sigillum.phpboyscout.uk/how-to/revoke-a-plugin/),
   on a machine that can read the authority's private key. `--previous` is the list
   your tool embeds now, with its `.minisig` beside it, so the new list keeps every
   earlier revoke:

    ```bash
    sigillum revoke --tool mytool --previous ./revocations.json \
        --key-file old-plugin-key.asc \
        --backend local --key-id <authority private key> --output-dir ./out
    ```

    `--key-file` is the public key file of the plugin key to revoke. For a build,
    pass `--build-file <executable>` once per platform, and for a version of the tool,
    `--host-version <version>`. A tool's first list takes `--first` in place of
    `--previous`. sigillum shows the changes and asks you to type the tool's name
    before it signs.

2. Embed it with `gtb enable plugins --revocation-list ./out/revocations.json`, and
   release the tool. Every host from that release starts with the revoke, offline.
3. Upload the list and its `.minisig` to the keys site, if the tool has one. That
   reaches hosts between releases.

The host adds what every valid list revokes to `plugin-revocations-<key ID>.json` in the
tool's config directory, where the key ID is the one in the authority's `.pub` file, and applies it to every run after, offline. A list's age
and epoch never stop it counting. **A revoke can't be taken back:** the way out of one
made by mistake is a new key, a new build or a new version. The record keeps it for
every later run, apart from the cases below.

- **A list that is badly signed, damaged or for another tool** is logged and ignored.
- **If the record cannot be read,** no plugin runs, and the error names the file.
  Deleting it forgets every revoke until a list brings it back.
- **If the record cannot be saved,** the host warns, and the revokes still apply to
  that run.
- **When the config directory is inside a git checkout,** the host keeps no record. A
  revoke fetched from the keys site then lasts for that run only.

**After you change the revocation authority,** the new build starts an empty record for
the new key, and holds only what the new key's lists revoke. So the first list you sign
with the new key must carry everything the old one's did. `gtb enable plugins` refuses a
new key without such a list. A copy built with the old key ignores the new key's lists
and keeps its own record, until it updates.

Revoking the only plugin key is allowed: every plugin is then refused until a new
build of the tool ships a new key. The tool itself keeps working.

**A tool built with verification off reads no list.** It checks no signer, so a build
you have revoked still runs in it.

**After you rename a tool,** issue a list under the new name. The renamed tool ignores
a list that names the old one, and starts an empty record.

`plugin trust` prints how many revokes it learned, when it learned any. `doctor`
reports how many keys, builds and versions are revoked.

## Running a plugin

`<tool> <plugin> <command> [args]` checks the plugin as above, starts it, runs the
command and exits with the plugin's exit code. Each run starts its own plugin
process, which ends with it (spec 0223 D36).

**Reading the arguments.** The host reads the words after the plugin's name
with cobra, against the command tree the running plugin describes, as the
tool reads its own commands. A flag's value must parse as the flag's type and,
where the plugin lists allowed values, be one of them. A required flag must be
given, and the arguments must fall within the bounds the command declares, so
a command that declares none takes none. Anything else is a usage error, exit
code 2, before the plugin is asked to run. Each value is passed on as written,
once per time the flag is given.

**Help and completion.** `<tool> <plugin> --help`, `<tool> help <plugin>`, and
`--help` or `-h` after any of its commands, print from the command tree recorded
when the plugin was trusted. Where that tree gives a command a `-h` or `--help`
flag of its own, declared there or inherited, it is the plugin's flag and goes
to the plugin, as cobra treats one. The other still asks for help. With
verification off and nothing recorded, the tree the plugin describes decides it.
Shell completion offers the same commands and flags, a persistent flag included
beneath the command that declares it. Neither launches the plugin. A plugin
never trusted has no recorded tree, so its help names the `plugin trust` command
to run and completion offers nothing beneath its name. A tool built with
verification off launches the plugin for its help when nothing is recorded (D31,
D50). The tree changes only when the plugin is trusted again, so it describes
the build that was trusted. With verification off that can be older than the
build that runs. With verification on, a changed plugin is refused when run, but
its help and completion still show the trusted build's commands until it is
trusted again.

The tool's own global flags, such as `--config` and `--debug`, stay with the
tool wherever they appear on the line, for completion as for a run. So a plugin
flag that shares one of their names or shorthands is refused, when the plugin is
trusted and at each run (D80). Everything after `--` goes to the plugin untouched.

**What the plugin starts from.** The host runs a private copy of the bytes it
verified, so a file swapped after the check is never run: a sealed memory file
on Linux, and a file in a directory only the host's user can open elsewhere
(D48). On Windows the host gives that directory an access list naming the user
alone, because a file mode does nothing there (D24), and holds the copy open
so nothing can change, rename or delete it while the plugin runs. The host
reads the whole binary to do this, so it refuses one larger than 1 GiB. The plugin
gets an environment the host builds, never its own: `PATH`, `LANG`, `TZ`, and
`HOME` and `TMPDIR` set to that private directory, so a cloud SDK in the plugin
finds none of the user's ambient credentials (D64). On Windows it is `PATH`,
`SystemRoot`, `ComSpec`, and `TEMP`, `TMP` and `USERPROFILE` set to the
directory. On Linux the host also stops the plugin reading the host's
environment from `/proc`.

**Where it runs.** A command runs in the folder the user ran the tool from, so a
relative path means what it means to any other command (D77). It starts there even
when the folder has been deleted or can't be read, and only the plugin's own use of a
relative path then fails. The host passes paths as typed. It doesn't check them, make
them absolute or collect files from the private directory, which is deleted when the
run ends. `plugin trust` describes a plugin in the private directory instead.

Files in that folder can affect a plugin you trust. A library it uses may read a
`.env` or a tool's settings file there, so `plugin trust` says where the commands
run. On Windows the host also keeps that folder out of the lookup when the plugin
starts a program by name.

**How the host reaches it.** The host tries a unix socket in that directory,
then loopback TCP, then the plugin's stdin and stdout, and logs which it used at
debug level. A trust record can pin one with `transport: unix`, `tcp` or `stdio`
in `plugins.yaml`. A pinned transport that fails is an error, never a fallback
(D7, D13, D44). Whichever transport is used, the two sides complete an encrypted
handshake keyed by a token the host writes to the plugin's stdin, and the
plugin accepts no second connection (D11).

A tool built with verification off checks no signature, so it refuses a plugin
that still carries the mark a download leaves (macOS's quarantine attribute, or
Windows' mark of the web from the internet or restricted zone), and says how to
clear it. The private copy would lose the mark, so nothing else would check
it (D47).

**What the host tells it.** The host's first message gives the plugin the host's
version, the fingerprints of the release keys the host was built with, and the
proxy and certificate settings from the host's environment (`HTTPS_PROXY`,
`HTTP_PROXY`, `NO_PROXY`, `SSL_CERT_FILE`, `SSL_CERT_DIR`). A plugin may refuse
a host it does not support, and the run then fails with the plugin's reason
(D66).

**Secrets.** A plugin has no secret except what it asks the host for, and only
for keys it listed under its own `plugins.<name>.` subtree. The host resolves
each ask fresh, so a rotated credential is picked up, through the same three
rungs gtb uses for forge credentials: `<key>.env` names a variable,
`<key>.keychain` names a `service/account` keychain entry, and `<key>.value` is
the secret itself (D63).

The plugin's trust record must also approve the key, in its
`approved_secrets` list in `plugins.yaml`. `plugin trust` approves what the
plugin lists when it is trusted, so a new build that asks for more gets it only
once it is trusted again. A plugin never trusted has no record, so it gets no
secret even on a tool built with verification off (D35, D42).

```yaml
plugins:
  deploy:
    token:
      env: DEPLOY_TOKEN
```

**Config.** A plugin that takes config declares its own protobuf message, and
the host builds it field by field: for each field the message declares, it
reads `plugins.<name>.<field>` from config, under the field's proto name or its
JSON name. Nothing else in the section is read, so a secret there never
reaches the payload. It crosses only when the plugin asks (D73).

Keys follow the tool's config. By default config lowercases every key, so any
capitalisation works, and the keys of a map field arrive lowercased. A tool
that keeps key case (`props.KeyCaseExact`) takes each name spelt exactly,
inside lists and maps of messages too. A list or map of messages, or a
well-known type such as `google.protobuf.Struct`, is read whole at its key. A
message read whole, `Struct` included, cannot sit above one of the plugin's
secrets, since it would carry it.

A plugin can also name config keys outside its section, each filling one
field, and `plugin trust` approves them as it does secrets. Each of these fails
the run, naming the key:

- a key in the plugin's own section that is no field (several are named in
  order);
- a value that does not fit, or a plain value or null where a message is
  declared;
- both names of one field set, or two members of one `oneof`, whether in the
  section or split between it and config keys;
- a field set both in the section and by a config key, or by two config keys;
- a set config key that reads a path not approved.

A config key that names a host credential is refused at `plugin trust` and at
every run, naming the key, so a credential reaches a plugin only as a secret it
asks for. A host credential is any key with one of gtb's credential names
below a section, at any depth and in any case: `auth.*`, `api.key`,
`api.env`, `api.keychain` or `ssh.key.*`, or Bitbucket's `app_password` and
`keychain`. So `github.auth.value`, `bitbucket.app_password` and a config
source's `config.sources.team.auth.value` are all refused, and a forge or
provider added later under the same names is covered too.

A tool's own key with a credential name is refused as well, even when it holds
no secret
([spec 0223 D35](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0223-a-tool-can-ship-heavyweight-commands-as-a-plugin)).

**Host config crosses field by field.** A config key outside the plugin's own
section hands over only the fields the plugin's message declares. A message
with `name` and `url` can fill from one section, from each entry of a list, or
from each entry of a map. Anything else in there, such as a token beside the
`url`, is left out and does not stop the run
([spec 0233](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0233-a-plugin-reads-declared-fields-from-host-config)).

`plugin trust` lists every path the plugin reads, and approves those paths and
no others. `[]` stands for each entry of a list and `*` for each entry of a
map:

```text
  may read config github.url.api
  may read config forge.profiles[].name
  may read config forge.profiles[].url (new)
  may read config mirrors.*.url
```

A run that would read a path the record does not hold is refused, and so is a
new build that reads more, until the plugin is trusted again. Read this list
before you agree to it. Credentials are refused by name, not by value, so a
`url` with a password in it would still cross.

Some rules follow from reading by field:

- An entry with none of the declared fields still crosses, empty. The names
  of a map's entries cross too.
- A map entry whose own name is a credential name, such as a mirror called
  `auth`, stops the run. The error names the entry, and renaming it fixes it.
- An entry that is a plain value where the plugin declares a message, or a
  value that does not fit its field, stops the run. The error names the place
  and never the value.
- A key cannot fill a map of plain values, a `google.protobuf` message such as
  `Struct`, or a message that holds itself, because the plugin does not declare
  what would cross.
- A key, or a field name in the message it fills, cannot hold `*`, `[` or `]`,
  and a field name cannot hold a dot. Either could be mistaken for another
  path.

So does a plugin whose message has a field for one of its secrets, or one
whose JSON name holds a dot and so reaches below a secret, such as
`token.value` beside the secret `plugins.<name>.token`, or two fields with the
same name ignoring case, or that names a config key at, below
or above a secret or in another plugin's section (D46, D49, D73). `plugin trust`
refuses such a config key too, rather than approving one every run would
refuse. A plugin that
lists a secret outside its own `plugins.<name>.` section, spelt exactly, cannot
be trusted or run (D42).

```yaml
plugins:
  deploy:
    region: eu-west-2
    targets: [web, worker]
```

**Stopping.** Ctrl-C or SIGTERM asks the plugin to stop, waits the grace period,
then kills the plugin and everything in its process group. A second Ctrl-C kills
it at once, before the tool itself exits, so even a plugin that has hung does
not outlive it. Either way the tool exits 130 after Ctrl-C and 143 after
SIGTERM, as a shell does (D39). On Windows, Ctrl-Break counts as Ctrl-C, and
closing the console, logging off or shutting down count as SIGTERM. A plugin
that responds also ends when its host is killed outright. On Linux and macOS, a
plugin that has hung, and a child that left its process group, can outlive it
(D41). On Windows the host starts the plugin suspended inside a job that ends
with the host, so a hung plugin and every process it started end when the host
does, however the host ends, and none can leave the job.

**Exit codes and output.** The plugin's output goes to the tool's stdout and
stderr, and its log lines go to the tool's logger, tagged with the plugin's
name. A plugin that fails reports its own error, hint and exit code, and the
tool exits with that code. A reported code outside 1 to 255, which a process
cannot exit with, exits 70 and names the code. A plugin that ends without reporting, because it
crashed, exits 70 with the host's own error and whatever the plugin wrote to
its stderr. That stderr is otherwise shown only at debug level (D37, D38). A
command or flag the plugin does not declare exits 2.

| Setting | Default | What it does |
| :--- | :--- | :--- |
| `plugin_host.grace_period` | `10s` | How long a cancelled plugin has before it is killed. |
| `plugin_host.describe_timeout` | `10s` | How long a plugin has to describe its commands before the run fails. |
| `plugin_host.proxy` | unset | The proxy given to every plugin, in place of `HTTPS_PROXY` and `HTTP_PROXY`. |
| `plugin_host.ca_file` | unset | The CA bundle given to every plugin, in place of `SSL_CERT_FILE`. |

## Project files

An untrusted project-local `.<tool>.yaml` can set nothing under `plugin_host` or
`plugins`. A repository that commits settings for a plugin needs `config trust` before
the plugin sees them. See
[project-local trust](config/index.md#project-local-trust-security-keys-are-ignored-until-you-trust-the-file).

`config trust` needs the tool's `config` command, which is off by default. If your
tool has plugins that a project configures, turn it on with `gtb enable config`.
Without it, plugin settings can't come from a project file, and the warnings point to
the user's own config file and the environment instead.

A plugin can also read settings outside its own section, the ones `plugin trust` listed.
It doesn't take those from an untrusted project file either. The tool itself still may, so
the two can use different values. Say your own config and the project's disagree:

```yaml
# ~/.mytool/config.yaml
service:
  url: https://service.example.com

# .mytool.yaml in the project
service:
  url: https://staging.example.com
```

Until you run `config trust`, `mytool` uses the staging address and its `deploy` plugin
uses the first one. Every run of the plugin says so on stderr before its command starts,
whatever the log level:

```text
WARN deploy is not using "service.url" from "/work/app/.mytool.yaml", because nobody has trusted that file.
     mytool may use the file's value, while the plugin uses /home/you/.mytool/config.yaml.
     Please check the file, then run 'mytool config trust' to let the plugin use it.
```

If nothing else sets the value, the plugin uses its own default. With `log.format` set to
`json` or `logfmt`, the warning is one record in that format, with the fields `plugin`,
`file`, `settings`, `plugin_uses` and `hint`. The values themselves are never printed.

## Doctor

| Check | Fails when |
| :--- | :--- |
| Plugin host | Never: it warns while plugins are a preview. |
| Plugin verification | The build has verification off, no plugin key, a partner key without a valid endorsement, or a key source of `external` or `both` with plugin keys that do not share one email. |
| Plugin trust files | A trust file cannot be read. It warns when a plugin has a record in both files. |
| Plugins | Any plugin would be refused, with each reason. |
| Command names | A plugin was skipped because its name is taken. |
| Plugin revocation | The revocation record cannot be read. It reports how many keys, builds and versions of the tool are revoked and the date the record was saved, and warns when the tool embeds a list or names a keys site but has no usable revocation authority to verify either, or embeds a list made for another tool. With verification off the tool reads no list, and the check says so. |

The errors are listed under [`pkg/pluginhost`](errors.md#pkgpluginhost).
