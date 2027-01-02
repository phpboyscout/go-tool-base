# Changelog

## [v0.61.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.61.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.60.0...v0.61.0)

### Notes

- A mistake in a tool's start-up code, such as a feature declared twice or an
  embedded key that can't be read, now stops it with one error that names every
  mistake, in place of a Go stack trace. The exit code is still 2.
  `Keys`, `AuthorityKeys`, `RotationAuthorityKeys`, `PluginKeys` and
  `PluginPartners` return nil when a file can't be read, so code that calls them
  outside the tool, such as a test, should check `props.StartRefusal()` after.
  Once regenerated, a project that embeds a plugin revocation list without its
  signature or its authority refuses to start. Before, it ignored the list.
  Upgrade go-tool-base first, then run `gtb regenerate project`.

### Features

- **props**: refuse to start on a mistake in start-up code ([fc3cc29](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fc3cc2981137cfaf67e51b13eebbbb78ba4b50fa))

## [v0.60.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.60.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.59.3...v0.60.0)

### Notes

- An `azure-blob` config source whose `service_url` is not one of Azure's own
  `https` addresses, or an `azure-appconfig` source whose `endpoint` is not,
  needs the new `endpoint_credential` setting: `azure` to send the Azure login
  there, `none` to send no login. `azure` is refused with an `http://` address.
  A tool already using such an address stops after upgrading until you add it,
  or, if the source is optional, starts without that source and warns.

- **`Watch` on `flags.ConfigBackend` now gives each caller its own channel, and closes it** when its context ends or the backend closes. It also works before `Init`, and sends `Change{}` when `Init` succeeds.

  **Check your `select` loops.** A loop that receives without checking `ok` now runs flat out once the backend closes. This one is safe:

  ```go
  for {
  	select {
  	case <-ctx.Done():
  		return
  	case _, ok := <-changes:
  		if !ok {
  			return
  		}

  		refresh()
  	}
  }
  ```

  A `for range` loop needs no change, unless it has to carry on after `Close` and another `Init`. For that, call `Watch` again once `Init` has been called. Before then, the channel you get is already closed.

- A `TELEMETRY_LOCAL` value that isn't a boolean, such as `yes`, now keeps telemetry on your machine. It used to turn `telemetry.local_only` off, so events were sent. The tool also warns when such a value in `TELEMETRY_LOCAL` or `TELEMETRY_ENABLED` decides something.

- Beside a project config file you had trusted, `telemetry disable` could say
  "Telemetry disabled." while telemetry stayed on. It saved the choice to the
  project file, which ended that file's trust, so the next run ignored it. The
  first-run telemetry question lost its answer in the same way and was asked
  again. The choice is now saved to your own config file. If you turned
  telemetry off beside a trusted project file, run `telemetry disable` again to
  make it stick.

- A `gcp-gcs`, `gcp-secret` or `gcp-parameter` config source whose `endpoint` is
  an emulator or a private host name needs the new `endpoint_credential` setting:
  `none` for an emulator, `google` for a private host name that leads to Google.
  `google` is refused with an `http://` address.
  A tool already using such an endpoint stops after upgrading until you add it,
  or, if the source is optional, starts without that source and warns.

- `telemetry status` and `doctor` now report whether the tool really collects telemetry. They used to ignore TELEMETRY_ENABLED, TELEMETRY_LOCAL and an author who forces telemetry on, so they could say it was off while it was on. `telemetry status` also names what overrode your config.

- Agents can no longer set these built-in flags: update --force, --allow-version-mismatch and --from-file, config migrate-credentials --yes and --skip-verify, init --clean and --dir, man --dir, and docs serve --host. They still work at a terminal. An agent given config convert can still choose which file it reads and which new file it writes.

- A tool can keep one flag of a command off MCP: call setup.WithholdFlagFromMCP(cmd, "force") after defining the flag.

- A tool can keep a trusted project file trusted after its own write, with `setup.RenewProjectConfigTrust`.

### Features

- **config**: choose the login for an Azure source's own address ([e58dcfd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e58dcfda6328dbd4968f03f367ab5ef42630a905))
- **flags**: give each watcher of the config backend its own channel ([4915cee](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4915cee90f0d34b48bfea5f1136f2878b3fc9133))
- **generator**: name a generated command's positional arguments ([8a15cbe](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8a15cbeb1fa840553062aabfb159283d5b5e4438))
- **config**: choose the credential for a GCP source's own endpoint ([f1398e2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f1398e24c732d7f9d7b002a0edeb84f3bc216035))
- **mcp**: keep risky built-in flags away from agents ([a3b0aff](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a3b0aff84661855fc8552f547acccd9c90dcaf40))
- **mcp**: withhold one flag of a command from MCP ([39459dd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/39459ddfe11cfbfbb088d42e7bf2c05ec714f888))
- **setup**: let a tool keep a project file trusted after its own write ([843f7a6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/843f7a609144e06b4374b015b01cb8e035e85dd7))

### Bug Fixes

- **telemetry**: keep events local when TELEMETRY_LOCAL isn't a boolean ([d934ee9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d934ee9407d163f97fe06ab89cb75c7ece3ad7ec))
- **telemetry**: keep the telemetry choice a person makes ([e608dc7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e608dc7d82d0793401d84260cb2c26b2c9dc487f))
- **telemetry**: report what the tool collects, not only what config says ([f084c43](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f084c43ef23a1f9bd7598e6243f0f1c55f72aaaf))

## [v0.59.3](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.59.3)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.59.2...v0.59.3)

### Notes

- `config trust` no longer warns about the file it is about to trust, and the SSH wizard, the overwrite prompt and `gtb enable plugins` describe the problem correctly.

- `changelog generate` exits 1 when it can't read the git history or write the file. A pipeline that runs it, or `go generate ./...`, on a shallow clone now fails: fetch the full history with `GIT_DEPTH: "0"` or `fetch-depth: 0`.

- The --dry-run of generate command and regenerate project now lists every file the run would create, change or delete, including the parent command, the manifest and the docs pages. generate docs --dry-run lists them too.

- A generated project's scripts are its only executable files. A file from your own template source is executable when its first line starts with #!.

### Bug Fixes

- **docs**: say why a search pattern was refused ([44b7d1d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/44b7d1d4aae2af5cf1d67227f434f69ccef742c3))
- **setup**: replace the project trust store in one step ([7c068b9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7c068b998f8a98a85bc82f07a269acd45cebb6d8))
- say what is true in four messages ([e590ee5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e590ee58df307f6e3459c595d7af6e77593ed510))
- **changelog**: fail when the changelog can't be generated ([27b8915](https://gitlab.com/phpboyscout/go-tool-base/-/commit/27b89151b6ee09259217aaf599ffbee3641a79f8))
- **config**: say when a command withdraws a project file's trust ([8d3ce9a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8d3ce9a1be302f0cdec1a239cff521abd40fd0ae))
- **telemetry**: say when a refused batch is only kept in memory ([d8a5e88](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d8a5e88b856fd4d8087ae5026885ddb2234c8395))
- **update**: count installations, not paths to one ([67191eb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/67191eb2bbc4aca79e3eb7faae1e8bc4b001d51e))
- **generator**: name every file generate command --dry-run would change ([3106942](https://gitlab.com/phpboyscout/go-tool-base/-/commit/31069422ba802fc7344693a2259c67f104bf0442))
- **generator**: only make a generated project's scripts executable ([edc5ffe](https://gitlab.com/phpboyscout/go-tool-base/-/commit/edc5ffe26a75daae450040ecee4c6a6a5b9332ec))
- **generator**: don't take a function's argument for a command's name ([350a05e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/350a05e4d28cd247b15efe4e78e76c3186084b96))
- **generator**: keep help text regenerate manifest can't read ([47818b9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/47818b95ce6987326e2080deb2772405aafb24e0))

## [v0.59.2](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.59.2)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.59.1...v0.59.2)

### Notes

- `config get`, `config list`, `config set` and `doctor report` mask more values, and `token_count`, `max_tokens` and `author` now print. A script that reads a masked value needs `config get <key> --unmask`.

- On pkg.go.dev, a generated tool now opens with its own description instead of a comment about its adapters. Run `gtb regenerate project` to update an existing tool.

- The AI client refuses a redirect to another scheme, host or port. If your gateway redirects, set `ai.base_url` to its final address.

### Bug Fixes

- **config**: decide what to mask from one list of names ([1a093fb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1a093fbe9902434664a964e8e612464ffae8f43d))
- **generator**: describe a generated tool by its own summary ([8f5809d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8f5809ddcdc6df753b8f54543dcd8892401ccaf1))
- **generator**: change a project's templates in one step or not at all ([d4ab8a7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d4ab8a71bf9df50862e3c0f05ef548b972d787a2))
- **chat**: keep AI requests at the configured endpoint ([c72d225](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c72d2258eff7e6b73ead3d64e45df5b8ebedd967))
- **deps**: update aws-sdk-go-v2 monorepo ([46e7334](https://gitlab.com/phpboyscout/go-tool-base/-/commit/46e7334c471b4eca830dc7285e2cb2aa3a389851))

## [v0.59.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.59.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.59.0...v0.59.1)

### Notes

- gtb can now be installed from its apt and yum repositories. v0.59.0 was released without them, so they start at v0.59.1.

### Bug Fixes

- **release**: give the package publishing job the store's keys ([3b4852a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3b4852a866b03b7ff2ff4349763225de2e01bc71))

## [v0.59.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.59.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.58.0...v0.59.0)

### Notes

- **Security fixes in tools built on the framework.** Update the framework and release your tool again to get these.

  - An untrusted project file could send a tool's credentials elsewhere (v0.27.0 to v0.58.0). A `.<tool>.yaml` in the current project could change the forge or AI provider address, and the tool sent its token there. Those settings are now ignored until the user runs `config trust`. If you ran a tool in a folder you didn't trust, replace the forge or AI token it uses.
  - A project file was looked for too widely (v0.27.0 to v0.58.0). The search went up to the root of the filesystem, so a file in a shared folder such as `/tmp` applied to anyone working below it. It now stays inside the project.
  - Telemetry files could be written to, and read from, a shared place (every release up to v0.58.0, only with telemetry on). Another person's file there could be sent as yours. The files now stay in the tool's own config folder.
  - `config get` and `config list` could show a credential (every release up to v0.58.0). A whole section, or a list, printed secrets that the same command masks one at a time, to agents over MCP too. They are now masked, and an agent can't pass `--unmask`.

  **Security fixes in gtb.** Update gtb.

  - A changed manifest could put its own code into a generated file (every release up to v0.58.0). The `args` field now takes only cobra's own argument rules.
  - A changed manifest could delete files outside the project (v0.18.0 to v0.58.0). The paths under `hashes` must now be plain paths inside the project.
  - A template source could copy your files into a project through a link (v0.18.0 to v0.58.0). gtb now refuses anything but a regular file.
  - A linked folder could send generated files outside the project (every release up to v0.58.0). gtb now leaves anything behind a symbolic link alone.
  - On macOS and Windows, a template could write a protected file by changing the case of its name (v0.18.0 to v0.58.0). Protected names now match in any case.

  **Security fix in projects gtb generated for GitHub.** Update gtb, then run `gtb regenerate project`. If you edited the workflow, make the change by hand.

  - The release workflow gave pull request builds its secrets (every release up to v0.58.0). A pull request from a branch of the same repository ran with write access and the release secrets. Pull requests now build in a separate job with neither. If people you don't fully trust could push branches to the repository, replace its release secrets.

  **Corrections to other notes in this release.**

  - `config trust` needs the `config` command, which is off by default. Run `gtb enable config` if your users need a project file to set trusted keys.
  - The `enabled` update policy now blocks every command until the tool is updated. It is listed only as a bug fix.
  - `gtb template add`, `update` and `remove` ask before the first fetch only when run interactively. With `--ci`, `ci: true` or no terminal they log a warning and fetch.
  - The AI repair step can still run `go get` and `go mod tidy`, which change `go.mod` and `go.sum` without asking. Only a sealed rule in `.gtb/ignore` stops them.
  - gtb rewrites framework files such as the root `cmd.go` without asking, and says so afterwards. A rule in `.gtb/ignore` keeps yours.
  - New projects don't get a release-rotation key folder or its steps. A project that already holds a key keeps it working.
  - `plugin_host.describe_timeout` (`10s` by default) is how long a plugin has to describe its commands.
  - Plugins are built for Linux, macOS and Windows. So is the install script. Only Linux has been run by hand.

- A project generated for GitHub now turns cgo off when its release workflow installs colophon, which otherwise fails where a C compiler is present. In an existing project, run `gtb regenerate project`, or add `CGO_ENABLED: "0"` under `env:` in `.github/workflows/release.yaml`.

- gtb refuses to write a project's Go files or its MCP settings when the project builds with go-tool-base older than v0.59.0, unless the same command updates `go.mod`; it names the `go get` command to run, which you need when `.gtb/ignore` covers `go.mod`.

- `config set`, `config unset`, `telemetry enable` and `telemetry disable` refuse with a conflict, rather than overwrite, when somebody else changed the file after it was read.

- the Linux and macOS install script says so at the start when `awk` is not installed.

- `gtb enable mcp <path>` and `gtb disable mcp <path>` warn when gtb can't find the command, because a mistyped path stops the built tool's `mcp` commands from starting.

- `--force` no longer writes a `main.go` that leaves out a function a kept `init.go` or `cmd.go` still calls, and `regenerate project --force` writes a group's `main.go` formatted, so the lint step passes.

- turning a feature on or off, or regenerating, keeps a Go file you wrote yourself at a path that feature uses, such as `cmd/<name>/mcp.go`. The run names it. To have gtb's file there, move yours and run the command again.

- Running a plugin with a command it doesn't have names that command, and `plugin trust` gives up fetching the plugin revocation list after 10 seconds.

- `doctor` fails when a tool's plugin revocation list revokes the version you're running, and `plugin trust` refuses a plugin named after one of the tool's own commands.

- A tool's static release channel must have an `https` base URL. Plain `http` is accepted only for a loopback address such as `127.0.0.1`.

- gtb stops with an error when a project's `.gtb/ignore` cannot be read, or links to a missing file, before it changes any of the project's generated files.

- `ci` and `update.check_interval` in a project-local config file now apply only after `config trust`. The environment, flags and your own config file work as before.

- `config set` masks a credential in the line that confirms the write, as `config get` does. A tool that builds the command itself passes a `Masker` to `config.NewCmdSet`.

- a tool newer than the latest release is no longer told to update, asked to, or blocked by the `enabled` update policy.

- `gtb template add`, `update` and `remove` now ask before the first fetch of any remote source in the manifest that has no pinned commit.

- warnings about an untrusted project file suggest `config trust` only in a tool that has the `config` command. It's off by default, so run `gtb enable config` if your users need a project file to set trusted keys or plugin settings.

- a generated GitHub project's docs workflow now publishes to GitHub Pages. Set **Settings > Pages > Source** to **GitHub Actions** first, and run `gtb regenerate project` to update an existing project.

- `gtb regenerate manifest` reads a command's `Use`, `Short` and `Long` from a constant in the same file, and names the file when it can't work out the command's name.

- `gtb regenerate project` now fetches a git template source at its pinned commit when it isn't cached, and asks first if the source has no pin yet. A source's ref can be a tag or a commit as well as a branch.

- a folder rule in .gtb/ignore, such as docs/ or /docs, now covers every file in the folder. Run `gtb ignore list` to see what each rule covers.

- gtb no longer writes or deletes project files through a symbolic link when it generates. Replace the link with a real file or folder, or add a .gtb/ignore rule for it.

- `config get` on a section and `config list` now mask each value whose own key is sensitive, inside sections and lists too, and a credential inside a URL. An ordinary value that looks like a credential, such as a SHA-256, can be redacted as well, so a script should read it with `config get --unmask`.

- A tool now keeps its telemetry files only in its own config folder (`~/.<tool>`, or `$XDG_CONFIG_HOME/<tool>`). `telemetry.ResolveDataDir` and `ResolveDataDirFromProps` are removed; use `setup.TelemetryDir`.

- On the static release channel, a self-update download can now take up to five minutes. It used to stop after 30 seconds.

- A generated GitHub project now builds pull requests in a separate `snapshot` job with a read-only token and no secrets, and pins its actions to commits. Run `gtb regenerate project` in each project on GitHub, and if a branch rule requires the `goreleaser` check, change it to `snapshot`.

- A revoke fetched from a tool's keys site is kept for every later run, except when the tool's config directory is inside a git checkout. There it lasts for that run only, so build the list into the next release as well.

- `gtb enable signing` warns when `--public-key` names a file outside `internal/trustkeys/keys/`, the only release keys a tool embeds.

- New projects no longer get a release-rotation key directory or its release steps. A project that already holds a key keeps it working.

- `gtb enable plugins --revocation-authority` sets the key that signs a tool's plugin revocation lists. The tool must sign its own releases first.

- `props.Tool.Plugins.RevocationAuthority` holds the key that signs a tool's plugin revocation lists. Keys in `props.Tool.Signing.RotationAuthorityKeys` don't sign them.

- A tool built with plugin signature checks off reads no revocation list, and `doctor` says so.

- A plugin can refuse to run under a revoked version of its tool, and the user sees the plugin's own reason.

- A tool's plugin revocation list can revoke a plugin key, a single build or a version of the tool. A revoke is permanent, and `gtb enable plugins --revocation-list` refuses a list that leaves one out.

- A plugin's definition is checked by the plugin library's own rules when it is trusted and at each run (so a flag a parent command already passes down, or a config key that fills no field, is refused, even in a plugin already trusted by a build from source), a plugin flag that clashes with one of the tool's own is refused by name, and a protocol version mismatch says which side to update.

- the one-line install works again on Linux, macOS and Windows, and checks the archive against the release's checksums before installing it.

- requires go/config v0.23.0; code that calls config.WithFlags, NewFlagBackend, BindFlag or FlagOption uses With, NewBackend, Bind and Option from go/config/cliflags instead.

- The Target() of a connection from grpc.DialLocal or DialLocalFromReader is now "passthrough:///localhost:<port>". A resolver passed with grpc.WithResolvers is used only if it is registered for the passthrough scheme.

- setup.ExcludeFromMCP keeps a framework command, and the framework's defaults beneath it, off MCP. gtb disable mcp no longer says "Already off" for a command it cannot see.

- gtb refuses a version.go or --go-version that go.mod would not accept, such as go1.27, and an MCP title in the manifest that gtb annotate would refuse.

- The AI repair step after generate command --script or --prompt asks before it changes a file the run didn't write, and never changes one a .gtb/ignore rule covers.

- Commands that change an existing project no longer let the linter rewrite your files; they report what it finds, and only generate project into a new folder still fixes.

- gtb template, enable, disable, set, unset, attach, detach and wizard now ask before they replace a file you have edited, and keep it when there is no terminal; pass --overwrite allow to replace it without a question.

- `regenerate project --force` no longer deletes images and extra pages from `docs/commands` and `docs/packages` when it migrates a flat docs layout, and `generate docs --package` keeps the prose around the packages index table.

- `regenerate project` no longer adds a second Run function to main.go when you have moved yours to another file, and leaves a protected command's main.go alone unless something calls a function that is missing.

- The project wizard and `gtb generate docs --help` no longer point at `gtb init`, which gtb does not have. To let gtb call a model in projects that do not say, set `generator.ai: true` in `~/.gtb/config.yaml` or `GTB_GENERATOR_AI=true`. A CI run ignores both, so there set `properties.generator.ai: true` in `.gtb/manifest.yaml` or pass `--ai`.

- A plugin takes the tool settings it reads from a project-local config file only after `config trust`. Until then each run warns on stderr and says where the plugin's value comes from instead.

- `gtb remove command` now refuses, and changes nothing, when it would delete a file that a `.gtb/ignore` rule covers or that is not in the last git commit. `--force` deletes those files too, but never a sealed one, and `--dry-run` lists what would go. A script that removes a command it has just generated has to commit first or pass `--force`.

- A protected command keeps its files through `gtb regenerate project --force`: `protected: true` in the manifest becomes a rule in `.gtb/ignore` the first time gtb writes the manifest, and `generate command` over a protected command now fails instead of exiting 0.

- The generator follows `.gtb/ignore` when it writes or deletes skeleton, adapter and signing files, keeps an edited file it no longer needs, reports a replaced framework file from every command, and no longer loses a `replaces` template's own file in a run that cannot ask.

- Regenerating a command no longer deletes an init.go you wrote or edited, and `--force` no longer replaces a main.go that a rule in .gtb/ignore covers.

- A plugin's commands run in the folder you run the tool from, so relative paths work as they do for any other command.

- `gtb generate command --args`, and `args` in the manifest, now accept only `NoArgs`, `ArbitraryArgs`, `OnlyValidArgs`, `ExactArgs(n)`, `MinimumNArgs(n)`, `MaximumNArgs(n)` and `RangeArgs(min, max)`. A manifest with any other value has to be corrected before it regenerates.

- gtb now refuses a manifest with a `hashes` key that is not a clean relative path. gtb never writes such a key, so only a hand-edited manifest is affected.

- A custom template source may hold only regular files and directories. One with a symbolic link in it is refused, so commit a copy of the file instead.

- A template source that is a git checkout no longer overwrites the project's own `.git`. If you used a local git checkout as a template source with an earlier version, check the project's remotes and branch.

- `gtb template add` and `gtb template update` work with a git template source again. They stopped with `overlay path "." escapes the project root`.

- A project generated for github.com no longer sets `github_urls` in `.goreleaser.yaml`, which pointed releases at an address that does not exist. Run `gtb regenerate project` in an existing github.com project, or delete the block by hand.

- Settings under `plugins` in a project-local config file now apply only after `config trust`.

- A project-local config file is now looked for only up to the git repository's root, or in the working directory alone outside a repository. One in a temporary directory is never read, and one another user owns needs `config trust`. `setup.FindProjectConfig` takes the tool and returns a `ProjectConfig`. See the migration note "Where a project file is looked for".

- A project-local config file now needs `config trust` before it can choose a forge or AI provider, their addresses, where telemetry is sent, or the update asset names. Set them in your own config, the environment or flags otherwise.

- Security fix: an environment variable could still set a key declared file-only (`Tool.Config.FileOnly`) when the tool read that section into a struct. Upgrade if your tool declares file-only keys by name.

- Plugins ship as a preview while the plugin transport's credentials are under review. They run on Linux, macOS and Windows.

- No MCP list can publish plugin trust or a plugin: mcp refuses to serve while the enable list names one, and gtb enable mcp refuses plugin and plugin trust.

- A plugin can read declared fields from host config sections, lists and maps, and plugin trust now lists every config path it reads.

- A generated project no longer fails to start its MCP server when an MCP list names a built-in whose feature is off, except a withheld path whose root an attached or adapter command could own; gtb leaves the path out of the root until the feature is back on.

- gtb generate command leaves a new command off the MCP surface unless --mcp-enabled is given; generate project and regenerate project decide built-ins with --mcp-enable and --mcp-withhold, and the wizard on its MCP page.

- gtb enable mcp and gtb disable mcp decide built-in commands too, through the new properties.mcp.enable list, and both take --subtree.

- MCP exposure is opt-in: a tool serves only the read-only built-ins until its author enables more, and commands that were exposed only by default are off after upgrading (see the v0.x-mcp-exposure-is-opt-in migration note).

- A generated GitLab project that signs its releases now carries a committed rotation manifest. Existing projects move the cicd pin to v0.68.3 or later and run gtb enable signing again.

- An MCP client can no longer pass `--unmask` to `config get`, so an agent sees stored credentials only masked.

- gtb remove now takes a top-level command out of a root with the external command adapter attached, instead of leaving its registration behind.

- `plugin trust <name> --system --as <user>` trusts a plugin for every user, describing it as that user and writing only once you agree (or with --yes when unattended).

- A generator run that fails to rewrite a parent command's cmd.go now leaves the file as it was, rather than empty.

- An update.* environment variable such as MYTOOL_UPDATE_REQUIRE_SIGNATURE now takes effect when the config file does not name the key.

- A plugin config key that names a host credential at any depth, such as github.auth.value, is refused at plugin trust and at run, and a key outside the plugin's own section can no longer fill a map, Struct or other field read whole.

- A tool can declare config keys that no project-local file may set, trusted or not, with ConfigSpec.NotFromProject.

- `gtb enable plugins --revocation-list` builds a signed plugin revocation list into a plugin host, and `--revocation-url` names the keys site the host fetches newer lists from; both need release signing.

- `gtb regenerate manifest` follows a registration through a `var`, inside a block of its parent's constructor, or through a dot import, and stops rather than silently drop a command it cannot follow; `gtb remove` takes a variable's registration out with the variable, and stops without changing anything when it cannot take a registration out or another file still imports the command (a sealed parent is still never written).

- A file-only `telemetry.enabled`, `telemetry.local_only` or `ai.provider` now also ignores `TELEMETRY_ENABLED`, `TELEMETRY_LOCAL` or `AI_PROVIDER`, with a warning.

- A tool that hosts plugins now runs them on Linux and macOS: `<tool> <plugin> <command>` starts the trusted plugin, relays its output and exits with its code. New settings `plugin_host.grace_period`, `plugin_host.proxy` and `plugin_host.ca_file` are described in the plugins docs.

- **Breaking (generator):** the MCP publication mode is now the `mcp`
  feature's `mode` option. `gtb generate project --mcp-mode`,
  `gtb set mcp.mode` and `properties.mcp.mode` in the manifest are removed.
  A manifest that still sets `properties.mcp.mode` is refused until it is
  moved: delete the line, and for `direct` run
  `gtb set features.mcp.mode direct`. Generated code is unchanged. See
  docs/reference/migration/v0.x-feature-options.md.

- gtb can now be installed and upgraded with apt or dnf; see "Install gtb from the apt or yum repository".

### Features

- **plugins**: name an unknown plugin command and wait less for the keys site ([b9a73d1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b9a73d13568468985589b09a460d41c834344ec9))
- **plugins**: check the tool's own version, command names and list address ([60738a9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/60738a9f8504fdf1e68041d15f960f9e324e97bc))
- **root**: start the update-check steps before the updater is built ([bc3902a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bc3902a018217f4a2fed55a55bc71078d8a469c7))
- **generator**: warn when the release public key is not one the tool embeds ([9f22485](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9f22485ec64fcc162300fb3e33d84dc72fa49848))
- **generator**: stop setting up a release-rotation key for new projects ([4a5e221](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4a5e2218afc5b5d3e3cb37900c5b171b9f5c1034))
- **plugins**: set the revocation key with gtb enable plugins ([0b3e88b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0b3e88bed1d7aa28e63f9ef9b75c963ed4d1a84a))
- **plugins**: give plugin revocation lists a key and record of their own ([5e09d0d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5e09d0d882f1c048776d56520b5e976b75de6d9b))
- **plugins**: read no revocation list when verification is off ([4d4eba7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4d4eba7320eac0226671036f41f1386cbd655e8f))
- **plugins**: pass revocation lists to plugins and show why one refuses ([94d86f5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/94d86f51534d58069bef2212db7bcc9f3a34d817))
- **plugins**: read revocation lists that withdraw keys, builds and versions ([642f89a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/642f89a01646e57c1c2f5df64d0ab2de71832406))
- **plugins**: check a plugin with the same rules its author's build does ([a0de323](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a0de323938947b1a78338a3b8c61ed9c35491db0))
- **plugins**: ignore a plugin revocation list that adds a key ([fef3f06](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fef3f06e551c77a83d3b965a5d1e88b75973519c))
- **mcp**: keep a command its author excluded off MCP ([db03215](https://gitlab.com/phpboyscout/go-tool-base/-/commit/db03215ca4698bbcf9d709cf4a8a954cb79b49f0))
- **generator**: refuse a project write that skips the file rules ([496bfac](https://gitlab.com/phpboyscout/go-tool-base/-/commit/496bfac1d72611a233dc5f5e196f5bbbb6c4c0c5))
- **generator**: ask before the repair step changes an existing file ([283c763](https://gitlab.com/phpboyscout/go-tool-base/-/commit/283c763326a167e51bddf32d694666fc0b0bc97a))
- **generator**: ask before any command replaces an edited file ([73ebc0f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/73ebc0f63c9dec7366b1c70b8ed18bf6fe27e3f1))
- **plugins**: keep an untrusted project file's values from a plugin ([d3c64a2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d3c64a24c525ad07dcc6b3dfe0c9fa99e54590c1))
- **generator**: check everything a command removal deletes first ([5782ccb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5782ccb1b86edb10c1a5e027fe8a26b4ffe34b9d))
- **config**: look for a project file only inside the project ([b5ebab3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b5ebab3991e07a0f11bed80ff7926220c23613e3))
- **mcp**: keep the plugin host's commands off MCP whatever the lists say ([c77eb5b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c77eb5bda79ba35eaed3afec36c6b6c83bd6d853))
- **pluginhost**: read only the fields a plugin declares from host config ([62997b1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/62997b1a10a132208235e387c04295d0bc9ebfb7))
- **generator**: new commands start off the MCP surface, and the wizard decides built-ins ([0f57f82](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f57f8261bfc899abb96ccfe5298abcc7de29051))
- **generator**: enable and disable built-in commands on the MCP surface ([205dc5f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/205dc5f9345e8cf5049404f99e9d0e751224c324))
- **mcp**: a command is on the MCP surface only when it is enabled ([f8cb25f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f8cb25f78c3453f17ed487a38156c63e75756d1f))
- **generator**: a generated GitLab project carries its rotation manifest ([e93af3f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e93af3fac379ef4105f2770cef49145bde8fbaa6))
- **pluginhost**: trust a plugin for every user, described as a named user ([796ee0c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/796ee0c2403ec1ce48165705abc8d80df5e6194b))
- **pluginhost**: refuse a plugin config key that names a host credential ([a886a02](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a886a0286c84ddcb85359985bcf15aa2b8a5fff5))
- **generator**: carry not_from_project in the manifest ([7eb8f33](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7eb8f33e2578e684f3199d66c8786917de7428a2))
- **config**: a tool can declare keys a project file may never set ([27f94f9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/27f94f91e281a3feade3febb2bc8665cae111c28))
- **generator**: gtb enable plugins embeds a plugin revocation list and names the keys site ([bd60135](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd60135819096a1d29d85cc858953a5f08ea2bc9))
- **pluginhost**: doctor and plugin trust report the plugin revocation list ([8fb1217](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8fb12175cdb3598bf5725a91236b4d6c37adcc44))
- **pluginhost**: the update check fetches and stores the plugin revocation list ([a362ae9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a362ae9fdcb4fb0675673afd169ee238df6d2b91))
- **root**: run features' update-check steps beside the version probe ([5aa33e1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5aa33e120835e3516179deba165207a230392d5a))
- **pluginhost**: check the keys-site URL before fetching a revocation list ([65ef791](https://gitlab.com/phpboyscout/go-tool-base/-/commit/65ef791f76db08ac5b8e61568f3cc9493676140b))
- **pluginhost**: a second Ctrl-C kills the plugin before the tool exits ([04e5e91](https://gitlab.com/phpboyscout/go-tool-base/-/commit/04e5e9105139e1878e56385b735455ac6b328f42))
- **root**: a second signal runs the force-quit hooks before the exit ([ad06799](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ad067996c5a3c2a3531591a217e38f26684d49b1))
- **pluginhost**: a plugin's own -h or --help is its flag ([0807908](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0807908682b436a294b5363a36a7e2ca5ef56238))
- **pluginhost**: keep the plugin revocation record in the host's user directory ([7ff451d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7ff451d6b4f8fe22714f1dc0fdd58bb9bc911c33))
- **pluginhost**: refuse a plugin binary larger than 1 GiB ([e939b30](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e939b301be447b297f01ca579f20ab721f7713cb))
- **pluginhost**: give a plugin's help a context when cobra has none ([83ecb43](https://gitlab.com/phpboyscout/go-tool-base/-/commit/83ecb43c38d7dca42f542a2181600fe2597e9ed8))
- **pluginhost**: keep a revoked key's revoke date when keys are revoked again ([1f0a6e8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1f0a6e89a59579e1a26995159d616792e1f31a15))
- **pluginhost**: read the plugin file the checks ran on, not its link ([2c94ba5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2c94ba5884dbc6974fac3216d6bd51c14ee73958))
- **pluginhost**: exit 70 when a plugin reports a code outside 1 to 255 ([e165512](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e165512f6e5c91cd31230139a2f167e3f0c6fe8a))
- **pluginhost**: refuse a dotted JSON name below a plugin's secret ([0f373b4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f373b4dd569f38c6f3c0625361ee5ba71af6d9e))
- **config**: file-only keys also block the variables gtb reads by name ([ab7748a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ab7748a87c0067e6d2fd4655ebe79b9bee4f1b65))
- **pluginhost**: read a plugin's arguments with cobra, against its declared types and bounds ([e05a0fd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e05a0fdbc3bd281096ffaf39e335d48a67ba2173))
- **pluginhost**: read a plugin's well-known types as the host defines them ([917661b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/917661b77066edfe3f863a18f9c28724c787cb1c))
- **pluginhost**: lock the trust file while a trust or forget updates it ([9fa97e1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9fa97e1a301cd3ae6914138d3211946cf76a2278))
- **pluginhost**: drain a plugin's stdout, and bound its listening line ([de1e083](https://gitlab.com/phpboyscout/go-tool-base/-/commit/de1e08358fa1881f067acafa054f92de1dfc4065))
- **pluginhost**: refuse a plugin whose flags would panic help and completion ([872e00f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/872e00f8023d93d9724c250ae22f4cc451351fbd))
- **pluginhost**: mark what a re-trusted build newly asks for, and disclose a proxy password ([bbbcbb7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bbbcbb746ea6183fb5ea89aacbef637e07f7f450))
- **pluginhost**: refuse plugin trust --system until it can run as the named user ([b8b6658](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b8b6658f2c9ae4299c44f383a46f6d15b047d7a8))
- **pluginhost**: retry removing a run directory Windows refuses for a moment ([5863548](https://gitlab.com/phpboyscout/go-tool-base/-/commit/58635486a6d91a53587b5ccbd2e8de39c8569f3c))
- **pluginhost**: warn when a plugin's run does not end cleanly ([2bda162](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2bda162e4fb082d0b9bd22e830fbb440c69dbc34))
- **pluginhost**: end a plugin's job before removing its run directory on Windows ([5a4ee0c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5a4ee0c277679bc43acde92695a41d8c14313686))
- **pluginhost**: a child that holds a plugin's stderr no longer holds the run ([03fdfa5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/03fdfa5e816947f6059a7bfd83ec0cd392c3cc12))
- **pluginhost**: launch plugins on Windows ([960b9b6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/960b9b6aea5ac0827cccacec8a39e0735466fea5))
- **pluginhost**: complete a plugin's persistent flags, and keep the tool's flags out of completion ([2bab854](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2bab854b303dbbfe53d7d08fe5487f9d0e03739d))
- **pluginhost**: send a plugin its config as its typed payload ([953d4a0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/953d4a085aa63d5df6dbbc0c896529e433aa9ff8))
- **pluginhost**: help and completion for a plugin's commands ([46038d3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/46038d3a6903208431660dc6224dc5ab87c74209))
- **pluginhost**: record a plugin's commands and asks when it is trusted ([d1fb04e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1fb04e63bcbce56b6b0e731b1d28ed428d9fed9))
- **pluginhost**: answer only the secrets a plugin's trust record approves ([93495a2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/93495a2a5d34710fe49fa65c0a2c3bea3f4a9df8))
- **pluginhost**: keep the tool's own flags out of a plugin's arguments ([e59619a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e59619aec3588a7c42e3a87aa5020b7f89c03ead))
- **pluginhost**: bound Describe, and refuse a downloaded plugin while unverified ([e216c1e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e216c1e5ec288063fdcfe241490f882b0ecffb34))
- **pluginhost**: run a plugin's command and relay it ([472baed](https://gitlab.com/phpboyscout/go-tool-base/-/commit/472baed758424468915861634806c551d408bb1c))
- **pluginhost**: start a plugin and connect to it over its transport ([69aa015](https://gitlab.com/phpboyscout/go-tool-base/-/commit/69aa01565537b5ec7690eefe3c256968b2ebf512))
- **generator**: offer to make the plugin key when generating a host ([5a408ff](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5a408ff90484afa12d63cc626ccc3d1e854ee9ef))
- **generator**: add gtb enable plugins to embed plugin keys ([604ff4a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/604ff4a0a0c47d809c4bb5cf22a83e3c7597b058))
- **generator**: offer the plugin host as a preview feature ([ac43f04](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ac43f0404b79bc8efdcee68a4f91e3eefd5710c1))
- **pluginhost**: describe the plugin host to the generator ([680546e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/680546e5ef6b463eb5ae210b637bb3f8f8359f12))
- **generator**: make the MCP publication mode the mcp feature's option ([10179aa](https://gitlab.com/phpboyscout/go-tool-base/-/commit/10179aa08722d3c16b5145a52e6bcf88e18458cc))
- **generator**: let a described feature take options ([316c5e9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/316c5e95788a44f203ec62fac2c01cc1525afcd1))
- **generator**: scaffold a described feature's files, constants and tool fields ([a87a7aa](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a87a7aac1eaf7fe10c7593e75d40d3d9de3972ee))
- **scaffold**: offer mcp and the keychain to the generator without linking them ([9efa8e7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9efa8e7afcaee68d6b58530eebbec29831e65805))
- **props**: let a link feature be opt-in for generated projects ([f3ce8b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f3ce8b23881db531449bb4e21299086d9c5e4a15))
- **release**: publish gtb's apt and yum repositories ([7c8636b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7c8636bf5c1722875936eeda559c1542e4334821))
- **config**: keep plugin host keys out of untrusted project files ([2764d05](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2764d05f837a82cbe4ae0aa607bc21c45f5e94c5))
- **pluginhost**: link the plugin host and its trust command ([0b0d806](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0b0d8064cd0346bbfb7670829b7d534ea1f71e75))
- **pluginhost**: check a plugin before it runs, and trust one ([2191de3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2191de354b0f476347526bfbdbc792c3320ded51))
- **setup**: attach commands found at run time after every other ([ae6d6ba](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ae6d6ba56de6da00fb0e7c284d20f91bbfa5f032))
- **pluginhost**: revoke plugin keys through a signed list ([6eccb26](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6eccb26d65ccf54d31821ee45645c851bd43eea7))
- **pluginhost**: verify a plugin against the keys the tool was built with ([142a883](https://gitlab.com/phpboyscout/go-tool-base/-/commit/142a883dc872a1bd44cfa0de7fbc9d4c7390bc25))
- **pluginhost**: find plugins in the plugin directory ([584894a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/584894a0bd214c5beb44f89aef4e169e9325eebd))
- **pluginhost**: read and select plugin trust records ([ebb3c57](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb3c5741493064508344ff608bcfba5b5438b3c))

### Bug Fixes

- **generator**: install colophon without cgo in GitHub releases ([d5e745a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d5e745a831c73556796d8124a1caa1b953c83758))
- **generator**: refuse a project whose framework is older than the code needs ([4c33f76](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4c33f762edb30003d8a1e5823e17cdfd0de377f2))
- **deps**: update go/config to v0.24.0 ([f2b04e1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f2b04e1d1e7e0d22234aaa5aade1299812e272f9))
- **install**: name awk when it is missing ([46a1503](https://gitlab.com/phpboyscout/go-tool-base/-/commit/46a1503db75ec24a16fd0b2d000c305a1fab4f7e))
- **mcp**: warn about a command path gtb cannot find ([f33f392](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f33f39249943f00c750ab4e1458e9a25544dea33))
- **generator**: write a main.go that compiles and is formatted under --force ([1665a84](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1665a8498be855d5f18228c8afc2be087a0df179))
- **generator**: keep an author's Go file that has a name a feature uses ([03c9926](https://gitlab.com/phpboyscout/go-tool-base/-/commit/03c9926c89fff0c646ec5dbf16dea66d93858342))
- **update**: require https for the static release channel ([efc511d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/efc511d3848b8ad81495e5fc6d0222c580b5c540))
- **generator**: stop when .gtb/ignore cannot be read ([9940611](https://gitlab.com/phpboyscout/go-tool-base/-/commit/99406118079614d7c9324f31f4721fe39baf961b))
- **config**: take ci and the update interval from a project file only once it is trusted ([7bff1c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7bff1c9bbc5c996e18f044be36163f1c94902b6f))
- **config**: mask a credential in the line config set prints ([2924815](https://gitlab.com/phpboyscout/go-tool-base/-/commit/292481590d03770829c5c1da3bad59f49aa346a8))
- **update**: leave a tool newer than the latest release alone ([08ae8db](https://gitlab.com/phpboyscout/go-tool-base/-/commit/08ae8db0dac31d15799839944f557a0ab5b487ef))
- **template**: ask before the first fetch of any source with no pin ([7509c0e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7509c0e5d76c2810ed66d049dea1fa454c7029a6))
- **config**: only suggest config trust in a tool that has it ([3d7676b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3d7676bcade05762ebb8006277576c8b688e5a71))
- **generator**: publish a GitHub project's docs with Pages actions ([58647b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/58647b2de88fa0a0188864963a905ad2239fc93f))
- **generator**: read a command's name from a constant ([fa09eca](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fa09eca7fa83a7ea88075f5cf8a1244fe699bb5f))
- **generator**: fetch a git template source when regenerating ([56d0808](https://gitlab.com/phpboyscout/go-tool-base/-/commit/56d0808dfa5ef68b893bd41f35986ad048bb7e87))
- **generator**: let a folder rule in .gtb/ignore cover the folder's files ([07e439a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/07e439a205e63ef4a56b83cb5c0995e1e0cbccbc))
- **generator**: leave files behind a symbolic link alone ([55cf4c3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/55cf4c3b1eb3592f84102399e7fbceaccab8b7c0))
- **config**: mask each value inside a section or a list ([cb663d9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cb663d9eefce313ea5f5bec5d207797c448b2309))
- **telemetry**: keep telemetry's files in the tool's own config folder ([b2a2da9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b2a2da9afe0b1514864991df1718f8d2685b9d78))
- **update**: let a self-update download take longer than 30 seconds ([ba49ef0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ba49ef0a3ac7e8840e35ad32a517af003db7e989))
- **generator**: build pull requests in a job of their own on GitHub ([3644e9a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3644e9a5bcd642e8210ce2d2ec473f822807a04a))
- **install**: download the archive itself and check it before installing ([14bbca5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/14bbca5a7c61fa1539017725eba999c693de5c82))
- **deps**: update go modules ([37b7f95](https://gitlab.com/phpboyscout/go-tool-base/-/commit/37b7f952d3a5e2b2ccda49085f7d3f3c048f3bbf))
- **deps**: update module gitlab.com/phpboyscout/go/repo to v0.9.9 ([ffe83f1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ffe83f139c77df94e316803b3ff7ebfbb08c09e4))
- **generator**: stop the linter rewriting an existing project ([6277ffe](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6277ffe1548fa587da3db3b6f5394d374abfbb15))
- **generator**: keep every docs file a person added ([3f5d437](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3f5d437dfcf45df9a6533c1ac5eaa5841bc41b56))
- **generator**: leave a run function where its author moved it ([7aa7970](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7aa7970a9fa6c7b4dedceb411760f829de6e1aec))
- **generate**: stop sending people to gtb init ([78b32f9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/78b32f9105bb51b06e1262834e8f13fafdd7fa94))
- **generator**: keep a protected command with a .gtb/ignore rule ([cc9ab48](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc9ab487076f2e8aa69b96a3dac6141beb391195))
- **generator**: follow .gtb/ignore for skeleton, adapter and signing files ([1ccd482](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1ccd482ce008ecd45daea92141d2c2f3215eed5b))
- **generator**: leave a command's own files alone unless gtb wrote them ([fd1a09a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fd1a09a5fa354a88debc2337771305d0b27af1a9))
- **plugins**: run a plugin's commands in the user's folder ([a99009f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a99009f9fa5116a198ef72ce3dc756815c62d04d))
- **generator**: accept only cobra's own argument validators ([8041018](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8041018ebbcce3bdea431f721c6dbf25435b856c))
- **generator**: require clean relative paths in the manifest's hashes ([126613b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/126613b5c15cd47d967e944be68224d183a4f460))
- **templates**: refuse anything but a regular file in a template source ([5178f44](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5178f44fdcee008c9df0d15ae35c23ce70cdf6d9))
- **generator**: never copy a template source's version control into a project ([b911722](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b91172219133a845e362f3cc58f9be00f4618ffd))
- **generator**: keep the template cache out of a run's buffered filesystem ([420d045](https://gitlab.com/phpboyscout/go-tool-base/-/commit/420d0451a5e02580be17b81858fb61e608b85bf6))
- **generator**: leave goreleaser its own URLs for a github.com project ([b440ac2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b440ac2d523ea245ea1c393831aa99a8c5b796d7))
- **plugins**: ask for trust before a project file sets plugin settings ([190869f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/190869f8c06048731b79795147b6949eb5b6ac06))
- **config**: ask for trust before a project file sets where the tool connects ([f75f846](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f75f846ea9b1d8948ec33bc842636eb32d7fd535))
- **plugins**: keep a plugin from replacing the help and completion commands ([3fce109](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3fce109411b99b5acb544597a19554a13260c935))
- **config**: keep the environment out of file-only keys in a decoded struct ([0c1b2d2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0c1b2d2502297846f85a68232d99139b3e66394e))
- **deps**: update go modules ([897862f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/897862f889b542bfe4c7b67aba20132d2a24ee81))
- **deps**: update go modules ([e90f41f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e90f41f88fd6849c1de37d0b6085035af79e1a4c))
- **generator**: leave a built-in whose feature is off out of the rendered MCP lists ([b0c8121](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b0c81213ba0773c57923d332f1c66c995fa2348c))
- **mcp**: never publish --unmask to an MCP client ([99c3d0e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/99c3d0efb082ac2eae6c7267aacc122f4b8d7bc2))
- **generator**: remove a top-level command from an adapter root ([99874de](https://gitlab.com/phpboyscout/go-tool-base/-/commit/99874deb3e1f5618834e7c5b3c6d9094dfa41bf6))
- **deps**: update go modules ([e7cedcb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e7cedcbd1d99097a35edad02d910fdae9169a9e6))
- **generator**: leave a parent's cmd.go intact when its rewrite fails ([281c0d6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/281c0d69eb36bc2fb7a18a286c51cc6f1fbcee2b))
- **update**: let update variables reach keys the config file omits ([34d4ec9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/34d4ec99f5f17bf2eb87f4e62819895080cd8db6))
- **deps**: update go modules ([d5fafda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d5fafda9fdff4625585af18490c399275e72fc27))
- **deps**: update go modules ([38fe43d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/38fe43dc15054d2d26e983791b7b56c8a9c195e9))
- **deps**: update module github.com/azure/azure-sdk-for-go/sdk/data/azappconfig/v2 to v2.3.2 ([f29d2da](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f29d2da952aaaf2e0a98a308c45d671bdf75cb6c))
- **generator**: regenerate manifest refuses a registration it cannot follow ([f178298](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f178298a603b9e394499ba2db70615a6b54756fb))
- **update**: the enabled policy blocks every command until the tool is updated ([b060c9d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b060c9d24068314253f7aa9e51ea202741e88dd4))
- **deps**: update aws-sdk-go-v2 monorepo ([2337edb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2337edb2009a0b3bb99ec647ba9787f69cf90f60))
- **deps**: update go modules ([20f5e93](https://gitlab.com/phpboyscout/go-tool-base/-/commit/20f5e938007c315a2e4a02365167a0a5925e1fb4))
- **deps**: update go modules ([5b373b8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5b373b884ef74305f861fe17bca6d1a0b797d195))
- **deps**: update go modules ([447e3fd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/447e3fd99ca9ecd4333bead65cf64d040a54aedb))
- **deps**: update go modules ([f4650aa](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f4650aa945a1bb1860e7cd549d2d776821463377))
- **deps**: update go modules ([232caf0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/232caf0d163000be47ebd91b0619978ab11a2f9d))
- **deps**: update go modules ([ca4e908](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ca4e908f4bbe0910bb7135e3249908fe8aabcbd8))
- **deps**: update module go.opentelemetry.io/contrib/bridges/otelslog to v0.21.1 ([5768661](https://gitlab.com/phpboyscout/go-tool-base/-/commit/576866129de75ba340215f57650c588cbd576f63))
- **deps**: update go modules ([650c800](https://gitlab.com/phpboyscout/go-tool-base/-/commit/650c800d7b067e826cd8d2064330b92c25b4670b))
- **deps**: update go modules ([930d5c3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/930d5c32562577be72412efc96af5f2e8034ae21))
- **deps**: update opentelemetry-go monorepo ([368f507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/368f507e21c214643d1b4fc9d2d973b3eb545814))
- **deps**: update aws-sdk-go-v2 monorepo ([2e635cb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2e635cb262ab739677e3665aa874e148e478a283))
- **deps**: update go modules ([184bc61](https://gitlab.com/phpboyscout/go-tool-base/-/commit/184bc6197fae2f12f1ad2a4477f483797cbc7cf9))

### Other

- **root**: build the flag layer with go/config's cliflags package ([8fbd52b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8fbd52b5a3ec1baff08c90b95baf4b98639bed16))

## [v0.58.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.58.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.57.0...v0.58.0)

### Notes

- doctor warns, and generate and regenerate print a hint, while a tool with a release key does not require signatures on update.

- a generated GitLab project with a Homebrew tap now pushes its cask through cicd's homebrew-tap component; regenerate removes the old job and script.

- newly generated projects build reproducible release binaries (commit date and file times instead of build time).

- A release signed by a revoked key now names the key, and the date it was revoked when the stored rotation record has one (a record saved before this release, or a manifest revoke without a date, gives none); scripts matching the old "signed by a key that a rotation manifest revoked" text need updating.

### Features

- **signing**: warn while a tool with a release key does not require signatures ([6a678ff](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6a678ff564f507f40caffa55e8fd6afa35f13f53))
- **generator**: push a scaffolded project's Homebrew cask through cicd's homebrew-tap component ([2e42312](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2e42312a041041b7338cb7c21ba421aee797ad4e))
- **generator**: scaffold release builds that give the same bytes from the same tag ([43b2aa9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/43b2aa98f3daf4fc24f18cf5e3b14a2978ea9d52))
- **update**: name the revoked key and its revoke date ([1ef4304](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1ef430418219983bdf8e0722fb7a0099b1b0fece))

### Bug Fixes

- **deps**: update go modules ([5cb1ff6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5cb1ff6210f6a3c03f867fafab2667134d344a83))
- **deps**: update go modules ([fc9a16b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fc9a16b46b6de9f7a5b2aa91d1e38d2497f5d90e))
- **doctor**: say which keys the rotation record was checked against ([7b48043](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7b4804382809b23d5923c7630662a335f8aa965d))

## [v0.57.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.57.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.56.0...v0.57.0)

### Notes

- An update that meets a release signed by a revoked key now says the release is signed by a key that a rotation manifest revoked, with a hint not to install it and to report it, instead of the generic "signature verification failed".

### Features

- **setup**: say when an update's signing key was revoked ([8c051a9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8c051a9a3d38c9b6cc2ec6e0112f9ad15a4c4b39))

### Bug Fixes

- **doctor**: fail on a bad authority key only when update would refuse ([109fb87](https://gitlab.com/phpboyscout/go-tool-base/-/commit/109fb8772e12147d4ee762de8517f10b92efc23d))
- **generator**: keep the chat default and Go version in a rebuilt manifest ([7cefb37](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7cefb37a889908ba688b3bf4dc771d8a0184ad03))
- **deps**: update module github.com/aws/aws-sdk-go-v2/service/s3 to v1.117.0 ([31c8003](https://gitlab.com/phpboyscout/go-tool-base/-/commit/31c800378b7498eecba0aeca6d9398b2e8cb60cd))
- **deps**: update module github.com/spf13/afero to v1.16.0 ([492b1b6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/492b1b6dd38d6ba6cc7f18a867200f1d31bd73dc))
- **deps**: update module gitlab.com/phpboyscout/go/redact to v0.3.7 ([9f3e8cc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9f3e8ccae6a03e628c1012576e8887c8af77eb78))
- **deps**: update aws-sdk-go-v2 monorepo ([5e52e23](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5e52e23c3f9172f7bb451f5398cbd29fa93db9c4))
- **deps**: update aws-sdk-go-v2 monorepo ([1cf8a4a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1cf8a4a4c11f5bcd53aba7ab075c0910a44f816c))
- **deps**: update go modules ([e793a01](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e793a013196101cdfafa0c04c02e76cf4c4efcfd))

## [v0.56.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.56.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.55.1...v0.56.0)

### Notes

- The go/signing/verify Default* signing variables are no longer read and a tool still setting one is refused at startup; set props.Tool.Signing.RequireSignature, KeySource, RequireExternalCrosscheck and ExternalKeyEmail instead, and regenerate to drop pkg/cmd/root/signing.go.

- A rotation.json that holds keys at epoch 0 is now refused as corrupt, whatever require_signature says, rather than ignored, and doctor's Key rotation check now fails on a record that would leave no key that may sign.

- Key rotation now applies through go/signing-trust (go/signing v0.16.0). A scheduled rotation manifest may revoke a key, and a stored revoke is kept even when a later manifest leaves it out. Manifests must still repeat every earlier revoke, because an install that skipped the revoking release has no stored copy of it. Copies built on gtb v0.52.0 to v0.55.1 refuse a revoke in a scheduled manifest, so while any are installed, a manifest that carries a revoke should say reason: compromise. A rotation.json holding a revoke that is not a 40-character hex fingerprint is now refused as corrupt, whatever require_signature says. A release signed by a revoked key now fails with verify.ErrSignerRevoked as well as ErrSignatureInvalid. A release signature over a hash other than SHA-256, SHA-384, SHA-512, SHA3-256 or SHA3-512 is refused. MaxSignatureSize and MaxWKDResponseSize are read from gitlab.com/phpboyscout/go/signing-openpgp/verify, so a tool that set them on go/signing/verify must set them there instead. The Default* variables stay on go/signing/verify.

### Features

- **signing**: move the signing defaults onto props.Tool.Signing ([62fdcce](https://gitlab.com/phpboyscout/go-tool-base/-/commit/62fdcce32c85bc8abd459f0327a9e73b4133e530))
- **setup**: apply key rotation through go/signing-trust ([fcfed67](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fcfed6793eb020eaa26a4522de3226e22873caf1))

### Bug Fixes

- **setup**: refuse a rotation record that holds keys at epoch 0 ([1c574d7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1c574d765fce96667bcd7081a14b92e710b6ce83))
- **deps**: update go modules ([d1cfa39](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1cfa394ff294cd1c9f4f7a5952ca03f5c5ec05e))

## [v0.55.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.55.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.55.0...v0.55.1)

### Notes

- an update whose rotation manifest would leave out a revoke the applied rotation record holds now fails with `verify.ErrRotationRefused` and keeps the key revoked, where it used to replace the record and trust the revoked key again; two updates in one process can no longer lose a revoke either; until gtb moves to go/signing-trust, every rotation manifest after a compromise must be `reason: compromise` and repeat every earlier revoke, because go/signing v0.15.2 refuses a revoke in a `scheduled` manifest and the store refuses one that leaves a revoke out.

### Bug Fixes

- **setup**: refuse a rotation record that drops a stored revoke ([ef8ec77](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ef8ec777def2149cfb14d1f00c47f5f248624df8))

## [v0.55.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.55.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.54.0...v0.55.0)

### Notes

- `gtb regenerate manifest` stops, naming the directory to move it to and the constructor rename the move needs, at a command that is not at `pkg/cmd/<parent commands>/<name>`, and at a `NewCmd…` registration of another package under `pkg/cmd` that it did not read as a command (one moved without renaming its constructor, a second constructor beside a package's first, or one in `root.go`), where it used to write a manifest that a later `regenerate project` broke by stubbing the command, listing it twice or leaving it out; a project keeping a command elsewhere, a `_legacy` or `testdata` directory included, must move the package and rename its constructor, package clause, options type, run function and `setup.Wrap` name to match before rebuilding its manifest.

- `gtb regenerate manifest` stops and names commands in one directory that register each other, or a command that registers its parent, where it crashed with a stack overflow or dropped them from the manifest without a warning; a longer loop stops as a second registration when the root reaches it, and is left out with an orphan warning otherwise.

- `gtb regenerate manifest` stops and names a command registered from outside the directory that holds the registering command, or registered a second time from another directory, where the registration was lost from the manifest and a later `regenerate project` could drop the command; the hint names the registration to keep, or the directory to move the package to, so that `regenerate project` keeps the command.

- A name given to `gtb attach command --name` is held: `gtb enable`, `gtb generate command` and a second attachment that would take it are refused.

- `gtb generate add-flag`, `protect` and `unprotect` preview under `--dry-run` instead of writing. `generate.NewCmdAddFlag`, `NewCmdProtect` and `NewCmdUnprotect` take the shared flags.

- update on a static release channel stops when the channel refuses to follow a redirect for checksums.txt or its signature, even where neither is required. A missing file still only warns.

- gtb leaves Init<Name> out of a new main.go, with a warning, when another Go file of the command's package cannot be read.

- `gtb generate add-flag` now refuses a protected command. Run `gtb generate command unprotect` first.

- `gtb generate add-flag` now fails when it keeps a `cmd.go`, and takes `--overwrite allow` to replace one edited by hand.

- `gtb regenerate manifest` exits 1 at a Go file under `pkg/cmd` it cannot read or parse, where it used to drop the command and exit 0.

- `gtb enable mcp`, `gtb disable mcp` and `gtb annotate` exit non-zero when a kept cmd.go did not take the change; `--overwrite allow` replaces a hand-edited file, and `RunMCPCommand` takes the overwrite mode.

- `gtb enable`, `gtb disable`, `gtb set` and an external attach no longer record a hand-edited command as gtb's own, so a later run asks before it replaces the file.

- `gtb attach command --name` refuses a name that a built-in or one of the project's own commands has. Use `gtb attach adapter` to attach the command under another name.

- `gtb wizard` keeps the signing rotation overlap and a `both` key source it does not ask about, where a revisit closed the overlap so releases stopped being signed with both keys; a signing change under a `.gtb/ignore` rule stops only when it would rewrite a file the rule keeps, so disabling signing that is already off, or a setting such as `signing.backend` that only the release pipeline reads, goes ahead; a signed project's first `module_path` or release source, which adds the trust keys to the root, now stops under a rule on `pkg/cmd/root/cmd.go` too, whichever command sets it.

- `gtb regenerate project` names each framework file it rewrote over different content, such as an edited `pkg/cmd/root/cmd.go`, and the `gtb ignore add` rule that keeps it; those files are rewritten on every run whatever `--overwrite` says, and `pkg/cmd/root/provenance.go`, written with the manifest, is replaced without a note.

- A `.gtb/ignore` rule now keeps the framework files beside the root that regenerate writes (the link files such as `mcp.go`, `chat.go`, `forge.go`, `config.go` and the signing files), though not `provenance.go`, which is written with the manifest; a signing change (`gtb enable signing`, `gtb disable signing`, `gtb set`/`gtb unset` on a `signing.*` key, or `gtb wizard`) stops and names the file when a rule covers the root or `signing.go`, or the trust keys when signing ends up on, where it recorded a signing posture the built tool did not have; `gtb regenerate project` warns, naming the file, when a kept `signing.go` or root lacks the manifest's signing settings.

- `gtb generate command --parent ... --force` no longer overwrites a hand-edited parent when it gains its first child; `--force` applies only to the command being generated.

- `gtb generate command --parent` leaves a parent with no recorded hash unrecorded, where it recorded a hand edit there as generated and a later `gtb remove command` of the last child replaced it.

- `gtb generate`'s repair agent stops with an error when its input ends before an answer, where it took its first suggestion from empty input, and its questions are answered one line at a time under `--accessible`.

- `gtb remove command` keeps a hand-edited parent's edit and recorded hash, and leaves a parent with no recorded hash unrecorded, where it recorded the edit as its own and replaced it when the last child was removed.

- Under `--accessible`, a conflict prompt whose input ends keeps the file and says so, and View diff prints the diff. `setup.PrepareForm` is deprecated: use `setup.RunFormDetached`.

- update refuses a static channel URL that spells the base URL's path with another percent-encoding, or that holds a . or .. segment followed by a ; or by trailing spaces.

- update refuses a static channel URL that holds a . or .. path segment after the base URL, percent-encoded or not, where it used to follow one out of the base.

- Releases carry a deb and an rpm of gtb for linux amd64 and arm64, listed in checksums.txt.

- the check before a command no longer probes, reminds or blocks an install that Homebrew, dpkg or rpm owns, whatever the update policy. See docs/reference/migration/v0.x-packaged-installs-are-left-alone.md.

- update and doctor warn when a tool's config directory is inside a git checkout (or cannot be resolved), since an applied key rotation is not kept there and a revoked release key is trusted again. Keep the directory outside any checkout.

- A tool can keep its directory under XDG_CONFIG_HOME (Config.Dir, or gtb generate project --config-dir xdg). Breaking for library users: setup.GetDefaultConfigDir is removed for setup.ConfigDir(p.Tool), and fifteen setup functions take p.Tool where they took p.Tool.Name. Run gtb regenerate project if a generated init.go fails to compile. See docs/reference/migration/v0.x-config-dir-takes-the-tool.md.

### Features

- **pkgrepo**: write the apt and yum indexes for a release ([21b30cf](https://gitlab.com/phpboyscout/go-tool-base/-/commit/21b30cf9ac83128ad328b8137c55a616ad0a93a0))
- **release**: build a deb and an rpm of gtb ([5f644c6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5f644c613bb2cc2dffd350c5ae9c186749bc685b))
- **setup**: let a tool keep its directory under XDG_CONFIG_HOME ([085143a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/085143a8249b27287fe3218e63e87dfba43d70ab))

### Bug Fixes

- **generator**: stop a manifest rebuild at a misplaced command ([e42381a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e42381a1e0d5723f256a0b2066031a40229bfebe))
- **generator**: stop a manifest rebuild at commands that register each other ([45affd6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/45affd66583593df2ffa6e1c227322580a452fe0))
- **generator**: stop a manifest rebuild at a command registered from another subtree ([eed825e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/eed825ec4454420d55c223890f7d7f42537a9abc))
- **generator**: keep a name an attached command declares from being taken later ([014900a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/014900a12f58ab2c2b940232946d09111311679f))
- **generate**: write nothing on a dry run of add-flag, protect or unprotect ([7eaee40](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7eaee40705f5b9c66fe45dbcb520f28b00e315d9))
- **update**: stop at a redirect the static channel refuses ([68c4996](https://gitlab.com/phpboyscout/go-tool-base/-/commit/68c49968f83327be832e7bcf9d5cc0b8b28f965a))
- **generator**: leave Init out of a new main.go beside a file it cannot read ([cd99704](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cd997040238d2f73e6d0cc00d377382e8ca7ab65))
- **generator**: refuse to add a flag to a protected command ([99b5dcf](https://gitlab.com/phpboyscout/go-tool-base/-/commit/99b5dcfc0571e50b1a06418b14da55d94a20abd5))
- **generator**: fail add-flag when a kept cmd.go did not take the flag ([9ce1bb6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9ce1bb64b95a52cb81d2a49f71a703691b15aa35))
- **generator**: stop regenerate manifest at a command it cannot read ([4322612](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4322612e81964aa868cc357e9c5507ec1f61e863))
- **generator**: fail an MCP edit that a kept cmd.go did not take ([3f03b5a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3f03b5ae522758f16a63aa69ed446c1efd33e6df))
- **generator**: leave a hand-edited command's recorded hash alone ([37fbd87](https://gitlab.com/phpboyscout/go-tool-base/-/commit/37fbd878b4aabea03b3a7ae1b1cbb7a6c27497a6))
- **generator**: refuse an attached command whose declared name is taken ([8b25bb6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b25bb6938d062c7b186b31742b4f2b0bc90d809))
- **generator**: refuse a signing change only when it rewrites a kept file ([0c70686](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0c706865f3771fb49b37d78441e4469c7130fdaf))
- **generator**: say when regenerate rewrote a framework file over different content ([7877f00](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7877f00fa1ca0980a565d7e4353a11a6fd2cf233))
- **generator**: keep a framework file a .gtb/ignore rule covers ([5b8a201](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5b8a20196d83f3699bafed6a6031c7347e735153))
- **generator**: keep --force off the parent when its first child is added ([2a5a3df](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2a5a3df45180cc6af6d7d06b85df6cb42e021598))
- **generator**: leave a parent gtb has no hash for unrecorded when a command is added ([79a8463](https://gitlab.com/phpboyscout/go-tool-base/-/commit/79a846356695cc12a578e1771af92f48b50fd914))
- **config**: run the last unguarded forms through setup.RunForm ([830c260](https://gitlab.com/phpboyscout/go-tool-base/-/commit/830c260ab42bad204654317bcc8803ef79e2d1bd))
- **generator**: leave a hand-edited parent alone when a command is removed ([7fd1298](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7fd129818d5cab65e85e3d91a0b08b37d854f3a8))
- **generator**: keep the file when the conflict prompt's input ends ([499a13e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/499a13eff45f5540705c2ac49c21e3b4dc5fdcbc))
- **deps**: update module github.com/azure/azure-sdk-for-go/sdk/data/azappconfig/v2 to v2.3.1 ([92f0038](https://gitlab.com/phpboyscout/go-tool-base/-/commit/92f003802208664d75da799408d325191a0e6681))
- **deps**: update aws-sdk-go-v2 monorepo ([75b7863](https://gitlab.com/phpboyscout/go-tool-base/-/commit/75b7863e373fdd97ac9194933ba25b8fcb37286a))
- **release**: compare a channel URL to its base as it is sent ([67482e4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/67482e40e1de2caf2a19381141119bfbbc47c544))
- **release**: refuse a channel URL that climbs out of its base ([574f73a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/574f73abb7313812246b210cdff4dfa14644eb31))
- **update**: leave a package-managed install to its manager before a command ([c53d60b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c53d60bbfee5972505203bc3c7ccfc7d042c26f5))
- **update**: do not wait on a package query's child ([2cae427](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2cae42710441629ff7b4f3f6b35839f45010bdd2))
- **update**: warn when a key rotation cannot be kept ([e0d1bad](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e0d1bad20f7a603f45d903429b7ed7cca63fe57b))

## [v0.54.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.54.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.53.0...v0.54.0)

### Notes

- update refuses a release whose binary was built as another version (setup.ErrVersionMismatch), and releasemanifest refuses to publish one. Build releases in a checkout whose HEAD carries the tag. A tool that requires signatures is refused a release that records no version, rollbacks included, and one whose tag isn't a full version such as v1.2.3 (cli/v1.2.3 isn't one). See docs/reference/migration/v0.x-update-checks-the-binarys-version.md.

- `gtb regenerate project` writes a main.go for a command group that has an initialiser and no Init function.

- `gtb regenerate manifest` keeps a command's pre_run and persistent_pre_run. A manifest it rebuilt before now may be missing them.

- A command generated with --persistent-pre-run no longer overflows the stack when a child runs, nor runs the framework's pre-run twice. Run `gtb regenerate project` to update its cmd.go; in a protected or hand-edited one, delete the block that calls cmd.Parent().PersistentPreRunE.

- gtb generate command --flags-hook lets a command's own code add flags while the command is built, and read from opts.FlagSet which flags were set.

- The static release channel follows at most 10 redirects for one request. A channel that needs more is refused with `static.ErrTooManyRedirects`.

- A tool's `mcp stream` now listens on 127.0.0.1 by default. Pass `--host` (`--host 0.0.0.0` for every IPv4 interface) if anything connects to it from another machine or from outside its container.

- gtb generate command --flag now takes a removed flag out of the command's mutually_exclusive and required_together groups, and says what it did to each. Before, a stale group could leave the built tool panicking on start. Regenerating a project already in that state renders cmd.go without the missing flag and warns about it.

- An external command attached under a name the generated root uses itself, such as tool or p, now compiles. The root imports it with a cmd suffix.

- gtb generate command no longer leaves a project unable to build when another file beside the parent's cmd.go declares the command's name, and refuses a child of a command named vendor, which Go cannot import.

- gtb generate command refuses a top-level command whose name or alias is an enabled built-in's (update, init, docs and so on), and version and help always; gtb enable and gtb wizard refuse the reverse. Disable the feature to use its name. generator.ApplyAuthorSettingsTo now returns an error.

- gtb generate command run again for an existing command keeps its descriptions, aliases, args, hidden state and MCP exposure and hints unless it states new ones. Earlier versions put a command withheld from MCP back on the MCP surface, and could drop its aliases, args, long description and hidden state from the manifest. For a command generated twice, restore what is missing in .gtb/manifest.yaml and then run gtb regenerate project.

- regenerate project imports a command named time, trustkeys, forge or raw, or named as an attached external command's alias, under a cmd suffix (timecmd). Nothing the tool's users see changes.

- A command named init, main or documentation no longer leaves the project unable to build. Run gtb regenerate project to fix one generated earlier. For main or documentation, then change the package clause to maincmd or documentationcmd in every hand-written file in its directory (main.go, config.go and your own tests). If regenerate keeps a parent cmd.go you edited, change the import alias there yourself.

- A tool's own top-level command is now skipped with a warning when the root already has one of its name: an enabled built-in, a command a plugin feature contributes, or an earlier command of the tool's own. A top-level alias that is another command's name is dropped with a warning. Before, either of the two could run. Rename yours, or disable the feature that holds the name.

### Features

- **update**: refuse a release whose binary is another version ([945a878](https://gitlab.com/phpboyscout/go-tool-base/-/commit/945a878ce9bb2734829758310ea7546575dab3c8))
- **generator**: let hand-written command code add flags and read which were set ([021c189](https://gitlab.com/phpboyscout/go-tool-base/-/commit/021c189583672faabe895339ea2107d9933bfecd))
- **generator**: refuse a top-level command with a built-in's name ([9020354](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9020354478f67fd6d9bccee1de609b5555b25e21))
- **root**: skip a tool's command whose name is already on the root ([d91e3f6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d91e3f6b4baa5dde6da1706485225e8036a4270a))

### Bug Fixes

- **generator**: write main.go for a group whose initialiser needs it ([a314f33](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a314f336a1c0457e5ce7aa612f956e6f4ba1d606))
- **generator**: read the pre-run hooks back from source ([c209bd8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c209bd83581772a8477d4d280a6b791e71da3e98))
- **generator**: run a generated persistent pre-run once ([4a80445](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4a8044522117c548c6a7749fd4a6959284dbdcf7))
- **update**: bound redirects on the static release channel ([58bf124](https://gitlab.com/phpboyscout/go-tool-base/-/commit/58bf12478b522647d0b15c677e9b71a2237dfd3b))
- **deps**: update go/mcp to v0.2.7 ([53beaba](https://gitlab.com/phpboyscout/go-tool-base/-/commit/53beaba20417961ad73f4c3b4ce5b05e6d85c780))
- **deps**: update go modules ([edc3efe](https://gitlab.com/phpboyscout/go-tool-base/-/commit/edc3efea644cdc7cd23d3864797909fdfd1960ba))
- **generator**: take a replaced flag out of the command's flag groups ([40e3b9d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/40e3b9d02a46a1f003bdc9e8151d5d1f80283d5a))
- **generator**: keep an attached command's alias clear of the root's own names ([a38fa44](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a38fa44759f38c6cdabe5433510ac8ca0f9f122a))
- **generator**: keep a command's import clear of the parent's other files ([94d8467](https://gitlab.com/phpboyscout/go-tool-base/-/commit/94d8467ef4e3533c1b4a1ef6541358fad5b7b7d1))
- **generator**: keep a command's recorded settings when it is generated again ([e7cfb90](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e7cfb90e5b5c6d5ccae5789a4cd3688ba0e16850))
- **generator**: alias a command that clashes with any name its parent uses ([3f531d3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3f531d3f4242cc89e1046cc97cfd184d3fe6a253))
- **generator**: make a command named init, main or documentation importable ([b25a3bd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b25a3bd95bb03a5a74b746981d8c628b2fa174ad))

## [v0.53.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.53.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.52.0...v0.53.0)

### Notes

- A signed Gitea or Codeberg project on the forge channel now attaches a committed key-rotation manifest (release/rotation/) to every release, as a GitHub one does, so it no longer needs the static channel to rotate its signing key. Run gtb regenerate project to pick it up, or gtb enable signing again if your .goreleaser.yaml is edited.

- `gtb enable signing --overlap-key-id ... --overlap-public-key ...` dual-signs every release through a key rotation, and `--promote-overlap` or `--end-overlap` closes the window. A project using the hand-written sign-release.sh from the rotation tutorial should follow its migration section.

- gtb enable signing and disable signing no longer edit a .goreleaser.yaml that repeats a key; they print what to change and name the repeated key's lines.

- gtb enable signing no longer reports a signed release config for a .goreleaser.yaml holding more than one YAML document, or a ... document-end marker; it leaves the file alone and says what to add by hand. If you ran gtb enable signing with v0.34.0 to v0.52.0 (cli/v0.41.0 onwards) on such a file, your releases may have shipped unsigned: check that the first document of your .goreleaser.yaml has a top-level signs: key.

- doctor's Key rotation check now fails when rotation.json cannot be read or holds a key that does not parse, as update already refused to run then.

- A signed GitHub project on the forge channel now attaches a committed key-rotation manifest (release/rotation/) to every release, after checking it against the rotation authority. Run gtb regenerate project to pick it up, or gtb enable signing again if your .goreleaser.yaml is edited. A GitLab, Gitea or Codeberg project that may need to rotate its signing key should release on the static channel until its forge channel can carry the manifest.

- A command may now be named after a predeclared Go identifier, or after a name its parent's cmd.go uses, such as `error`, `string`, `cobra` or `props`. Its parent imports it as `errorcmd` and so on, and the command keeps its own package name.

- A generated project's trustkeys test now also fails when a rotation authority key is bound as a signing subkey of a release key.

- A signing project generated or regenerated now has internal/trustkeys/trustkeys_test.go, which fails go test when one key is embedded twice. setup.CheckTrustKeys is the check. A trustkeys_test.go of your own is kept.

### Features

- **generator**: attach a committed rotation manifest to a signed Gitea or Codeberg release ([a123285](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a123285c453fc706113dff218701b5b75f61ead7))
- **generator**: dual-sign releases through a key rotation overlap ([191815e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/191815e382ee57d1cb58efbbec8fc7e53d286913))
- **doctor**: fail the key rotation check on a corrupt rotation record ([ef8f8f7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ef8f8f77b7b3d32dccf2c8ccd5aab3e202abb339))
- **generator**: attach a committed rotation manifest to a signed GitHub release ([c992764](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c9927641f19ada4f230bd8c81e213ae2666a63f3))
- **releasemanifest**: check a committed rotation manifest in place with --verify-only ([fcf028e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fcf028e0516ab63ae930c6828a37a562f05d101a))
- **setup**: refuse a trust key bound as another key's subkey ([cdc85d7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cdc85d701c73161121d05e6e62a085d882c1565b))
- **generator**: fail a generated project's tests on a key embedded twice ([3b77fd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3b77fd42620ba16bdd71eef1b8f3493fde71251a))

### Bug Fixes

- **generator**: leave a .goreleaser.yaml with a duplicate key to the author ([b68ddf7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b68ddf7ad2a36ee0da6e9daedb2a4aff1154b25d))
- **generator**: leave a multi-document .goreleaser.yaml to the author ([ceff219](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ceff2197c966bf860a9c4693b409643915f33fca))
- **generator**: import a command whose name its parent uses under an alias ([9b65c1e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9b65c1e2e1a92b21f9ad073d5b8dc2a2c58729e6))

### Other

- **releasemanifest**: stage the rotation manifest inside run, and test it there ([799eb45](https://gitlab.com/phpboyscout/go-tool-base/-/commit/799eb452b84b2f323aaa4fb1d3a383983b5e6f62))

## [v0.52.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.52.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.51.1...v0.52.0)

### Notes

- The install script now says when GitLab refuses the release lookup, for example on a rate limit, and what to do about it, rather than failing with a jq parse error.

- gtb generate project --forge-backend gitea now needs --host, since every Gitea instance is somebody's own. It used to generate the project against github.com.

- The commands index no longer splices its table into a code fence that quotes the gtb:commands markers. A marker must sit on a line of its own.

- A project generated for Gitea or Codeberg now gets a release config that releases through goreleaser's Gitea API. A Bitbucket project's release config disables the forge release, because goreleaser cannot release to Bitbucket, and gtb warns when it generates the project or writes its manifest; release such a tool on the static channel. Run gtb regenerate project to update an existing project.

- A config store over a filtered YAML file (a user config inside a git checkout, or a project-local file) now reports that edits keep comments, as they do.

- gtb no longer prints part of a refused release base URL. From cli/v0.45.0 to cli/v0.51.1, gtb generate project --release-base-url, gtb set release_source.static.base_url and gtb regenerate project (reading it from the manifest) could print a credential embedded in that URL. If you passed one carrying a token or password and it was refused, rotate that credential.

- On Windows, the first regenerate rewrites the hashes keys in .gtb/manifest.yaml from backslash to slash paths, so the committed manifest reads the same on every OS; commit the one-time change.

- releasemanifest now fails the before_publish hook when release.json would exceed 1 MiB, the most update reads, instead of publishing a release nobody can update to; shorten the release's notes if it does.

- A project generated or regenerated with signing gains internal/trustkeys/rotation/: drop a minisign rotation-authority .pub there and the tool follows emergency key rotations. It ships empty, so nothing changes until a key is added. Regenerating needs go-tool-base v0.52.0 or later.

- releasemanifest takes --rotation <dir> and --rotation-authority <dir>, and carries a committed rotate-keys.json and its .minisig onto the release once it verifies against an authority key and has 30 days left; a committed manifest with --rotation-authority unset stops the release. Generated static-channel projects pass both. It needs go-tool-base v0.52.0 or later pinned in the project's go.mod.

- A tool can now follow an emergency release-key rotation: list minisign rotation authority keys in props.Tool.Signing.RotationAuthorityKeys and the updater applies the signed rotate-keys.json a release carries before verifying it. Turn it off with update.rotation.enabled: false.

- regenerate project no longer discards prose around a commands index's gtb:commands markers, and removing a .gtb/ignore rule once more raises a conflict instead of overwriting the edit it protected.

- `gtb sign` and `gtb keys` are removed. Use `sigillum sign` and `sigillum keys` (https://sigillum.phpboyscout.uk), which take the same flags. Self-update and generated projects are unaffected.

- When the static release channel cannot be reached, `update` now says so and suggests checking the connection, instead of printing a bare network error.

- A config file holding more than one YAML document now logs a warning naming the file. Later documents still override earlier ones.

- A static-channel release on a macOS runner without coreutils now moves the latest.json pointer, using shasum when sha256sum is absent.

- Static release channel requests from update and doctor now send User-Agent: <tool>/<version>, so a release store can count update checks per release.

- A generated GitLab project's release now appears with its archives, checksums and signature already attached; regenerate moves an existing project across (see the migration note "a generated GitLab project releases with its assets attached").

- gtb regenerate project no longer reformats pkg/cmd/root/cmd.go straight after gtb generate command.

- gtb set release_source.type static now moves a hosted project to the static release channel instead of refusing it with an error about the organisation name.

- gtb set, gtb unset and the gtb wizard revisit now update the CI file, .goreleaser.yaml, zensical.toml and the other files a setting feeds, so no gtb regenerate project is needed after them. A file you have edited is left as it is, with a warning naming it.

- A package manager can now tell any gtb-based tool its install is managed: set GTB_INSTALL_MANAGER (or <PREFIX>_INSTALL_MANAGER for one tool), and optionally GTB_INSTALL_UPGRADE with the upgrade command. The tool then stops checking for and reminding about updates, and update refuses, naming the manager.

- A command can now be named after a Go keyword, such as `import`, `type` or `go`. Its Go package takes a `cmd` suffix (`package importcmd`), and the command, its directory, help and docs keep the name.

- A command's page in the Diátaxis docs layout now moves to <command>/index.md when the command gains its first subcommand, and back when it loses its last. Run `gtb regenerate project` once to move pages an older gtb left behind.

- gtb update shows the notes of each static-channel release it crosses, and prints no empty heading for a release without notes. A generated project on the static channel gets its notes published by adding `--changelog CHANGELOG.md` to the releasemanifest hook in .goreleaser.yaml, or by regenerating it.

- Generated GitLab projects now run the homebrew-tap job on images/ci-base:v0.3.5 instead of the archived images/dev-tools:v0.3.4. An existing project should change that job's image the same way.

- A tool can now declare config keys that no variable under its env prefix may set, with `props.ConfigSpec.FileOnly` (for example `update.**`). Every spelling of a `MYTOOL_` variable aimed at one, and a bare section variable such as `MYTOOL_UPDATE=x`, is ignored with a warning, and `doctor` lists the patterns. Variables the framework reads by name, such as `TELEMETRY_ENABLED`, are not covered.

### Features

- **generator**: warn when regenerate splits a GitLab project's release files ([b12b1b9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b12b1b953714bb0284786a08eac23bf67b4e43ff))
- **generator**: give a signed project a key-rotation authority directory ([773963b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/773963b95e258593ccb800344b5211286235c6b3))
- **release**: carry a committed key-rotation manifest onto every release ([ea4b1bb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ea4b1bbb6f455e1db8ca47bf0022cc07f7a5df01))
- **setup**: follow a signed key-rotation manifest on self-update ([bfd010f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bfd010f91d9948da1d9f24fd2083551542483fd6))
- **cli**: move the sign and keys commands to sigillum ([32ec760](https://gitlab.com/phpboyscout/go-tool-base/-/commit/32ec760dd80411f2c1f56d6aa3f6388a4bfcfcd8))
- **setup**: name the tool and its version on static release channel reads ([60a7485](https://gitlab.com/phpboyscout/go-tool-base/-/commit/60a74858bf8889e52173ed6ff47586abd41a5793))
- **generator**: release a GitLab project with its assets already attached ([02a1faa](https://gitlab.com/phpboyscout/go-tool-base/-/commit/02a1faa36df63a61ff03a721514a89d70975fcb2))
- **update**: let an installer say a tool's install is managed ([42d6af5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/42d6af523906faa3370377e5005737fb7aac930e))
- **generator**: allow a command named after a Go keyword ([248c217](https://gitlab.com/phpboyscout/go-tool-base/-/commit/248c217a70a9adb78a86ab299b9a9bcb3cd53d03))
- **config**: refuse file-only patterns that would protect nothing ([759ef33](https://gitlab.com/phpboyscout/go-tool-base/-/commit/759ef330203b42089044b5596783726386817b75))
- **generator**: carry properties.config.file_only into the root ([85706d0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/85706d072bc16a849f7e2b6a81d1dcea7e4a9737))
- **config**: let a tool keep config keys out of the environment ([905487d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/905487d210dbc2afe8762b4930890b7031665aa5))

### Bug Fixes

- **install**: report a failed release lookup by its HTTP status ([947e570](https://gitlab.com/phpboyscout/go-tool-base/-/commit/947e5707b85fb662cadbd54646c8e6d90b723164))
- **generator**: require a host for a forge that has no default one ([9e166b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9e166b292bc10981e0af6d2761da4aaedace3a9e))
- **generator**: ignore commands index markers quoted in a code fence ([0100187](https://gitlab.com/phpboyscout/go-tool-base/-/commit/01001870c2818aee773c46673132abdbd81da7de))
- **generator**: give each forge a release config goreleaser can use ([8ccbd5d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8ccbd5d414ccb072f5287e867b68fd10093acbe7))
- **config**: keep comment preservation visible through the trust filters ([c4fd3f0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c4fd3f09cf32d63817b66146a1b34f175f7c6760))
- **generator**: explain a refused release base URL in release terms, quoting none of it ([ff8b2de](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ff8b2de9a9099eec6756f83f174e17b380733f16))
- **generator**: key manifest hashes by slash path on every OS ([5d907bd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5d907bd1ebe5c36c28fb3479bd407837d98cc05c))
- **releasemanifest**: read dated and CRLF changelog sections, and refuse an oversized manifest ([2949e44](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2949e44616a0b818eb583fbb1a44958a3385f1b1))
- **deps**: update go modules ([d89feee](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d89feee38007a63129962390997bb3d1b4adb714))
- **generator**: refuse a command whose package name a sibling already has ([94c4ff5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/94c4ff52329dbce024397f81be7c4afc1e4ee59d))
- **config**: print config path's paths whole, however narrow the output ([b0e12bb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b0e12bb23deaa28dfe9a7715aa08c6add4dbf041))
- **generator**: keep hand-written prose on the commands index and on un-ignored files ([d40fa34](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d40fa34a8e14154b9d522afb153453f114334e36))
- **update**: say when the release channel cannot be reached ([060ae57](https://gitlab.com/phpboyscout/go-tool-base/-/commit/060ae57cbd4765aa67e001be2be8861754121fef))
- **config**: warn when a config file holds more than one YAML document ([fb1592a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fb1592acd31b49714f5e227fc7eb934eb18f2224))
- **release**: move the static pointer on a runner that has only shasum ([ef0538a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ef0538a72fc8a05feed8cbaac54916b82d123a4d))
- **generator**: stop writing empty forge fields into a static manifest ([77f838b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/77f838b62136624294856438c758398119bce01e))
- **generator**: write no CODEOWNERS rule when the project names no owner ([88d9ef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/88d9ef50c4094510eae518d4bf62d2763a7f368e))
- **generator**: register a root command on the line regenerate renders it ([72437a7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/72437a7bbb7bf8c4d8b1afa333ba4a52b7a1dd27))
- **generator**: check a release owner against the forge, not the channel ([63eacc9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/63eacc9f3beda8c71dd4a1e038d1cab358fed33d))
- **generator**: bring every file a setting feeds up to date on set ([9002a77](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9002a77ab246301340482ce7d1ebf1b9bcac88e9))
- **deps**: update go modules ([e8f39b1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e8f39b11f6c43869a3bbac1387aa9456bdc599ec))
- **generator**: move a command's page when it gains or loses subcommands ([7308c6f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7308c6fe9fe2127381023986e36b75e869250e18))
- **update**: show each static-channel release's notes ([6b55b60](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6b55b6031f31c5e75ebd69dd3503cfda9abd585c))
- **generator**: scaffold homebrew-tap on ci-base, not the archived dev-tools ([6373fef](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6373fef2b8fd340159952f6036dc43dc20a5567f))
- **deps**: update module github.com/aws/aws-sdk-go-v2/config to v1.33.19 ([417d8a5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/417d8a59325e54d56cf828eb2956b8b89dc593c2))

### Other

- **generator**: return each render's outcome instead of storing it ([a7e03e0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a7e03e01ea0a7525b5c3caebc1593c85957a4eeb))

## [v0.51.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.51.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.51.0...v0.51.1)

### Bug Fixes

- **deps**: update go modules ([31b565d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/31b565d605c78d01d6630e9e2e95ab777e111eb3))

## [v0.51.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.51.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.50.4...v0.51.0)

### Notes

- When a tool's config directory is inside a git checkout, update ignores a pin found there, and update --pin and update --rollback exit non-zero before installing anything. Use update --version to install a specific release there.

- When a tool's config directory is inside a git checkout, as a CI job's home directory often is, security-sensitive keys in the user config file are ignored and config trust exits non-zero instead of recording trust there, so a CI step that runs config trust in such a home now fails. Set those keys through environment variables or flags instead.

- The fix for subcommand registrations lost when several command paths are changed in one run also covers the wizard's MCP page on a revisit, which made the same writes.

- A tool built on gtb can now keep any command off its MCP surface, including a built-in such as `update` or `config trust` and a command attached from a module such as `sign`. Run `gtb disable mcp sign config/trust update` in the project: each path goes on `properties.mcp.withhold` in the manifest and is compiled into the tool, a listed path covers everything beneath it, and nothing a module stamps on its own command overrules it. `gtb enable mcp <path>` takes it off again. A listed path that names no command stops the tool's `mcp start`, `mcp stream` and `mcp tools`, which name it, so a typo is caught on the first run; confirm the surface with `<tool> mcp tools`. Behaviour change: `gtb disable mcp` and `gtb enable mcp` no longer refuse a path that is not a generated command, so a mistyped name of a generated command is put on the list and surfaces at the first `mcp tools`. Breaking for code that calls the framework directly: `pkg/mcp.BindingOptions` now takes the tool's `*props.Props`, and `props.MCPConfig` and the generator's `ManifestMCP` can no longer be compared with `==`; see the migration note `v0.x-mcp-withhold-list`.

- doctor's Config URLs check warns only when a listed URL is over plaintext http. Any other URL is listed and the check passes.

- doctor's new Config URLs check lists each config value that is a URL, the layer that set it and its scheme and host, and marks http as plaintext. It never fails a run.

- gtb enable mcp and gtb disable mcp given several command paths no longer drop subcommand registrations from parents named after a hand-edited command. A project already affected recovers by re-running the verb on each such parent, one path per call.

- go-tool-base, and so every tool built on it, now needs Go 1.27.4. `gtb sign` (go/signing-cli v0.7.0) refuses a flag belonging to the other format whenever it is set, even to an empty value or false, and refuses an explicit empty `--format ""`; omitting `--format` still signs OpenPGP.

- Correction to the go/observability v0.6.0 note: a stray telemetry.<signal>.exporter key is refused only by telemetry.ObserveSettingsFromConfig; the settings telemetry.SetupFromProps resolves through ObservabilitySettingsFromProps still ignore it.

- go/observability v0.6.0 moves the OTLP endpoint fields off otelcore.Settings onto otelcore.Collector, so a tool that builds telemetry.ObservabilitySettings by hand sets Exporter instead, and a stray telemetry.<signal>.exporter config key now fails to bind rather than being ignored (see the migration note).

### Features

- **mcp**: let a tool withhold any command from MCP by path ([95565bb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/95565bb9bb0ee671c680c5f13f7eb97e78319d6f))
- **doctor**: warn about a config URL only when it is plaintext http ([ae1c708](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ae1c7088af3a59ceeb0c0f906b2052356d596ab1))
- **doctor**: list the config values that are URLs ([63b7465](https://gitlab.com/phpboyscout/go-tool-base/-/commit/63b7465a9bb9f46023f2b6f667a82f07eada84b6))
- **telemetry**: take go/observability v0.6.0 ([b87f8fb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b87f8fb2a29123a3d4c1e729a665d66f24958d27))

### Bug Fixes

- **update**: keep no pin in a config directory inside a git checkout ([1e6eb18](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1e6eb18126b6e668126b2705675b29bba2e4c959))
- **config**: treat a config directory inside a git checkout as repository content ([caf017c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/caf017cf5d42fec139c764570bee7866c17376ba))
- **deps**: update go modules ([32bf69b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/32bf69b899b386158fcd8a4ee83667c365533a60))
- **deps**: update go modules ([6a521fa](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6a521fa6ff3ae54e91ac994f1f7f0f765a64914c))
- **deps**: update module github.com/testcontainers/testcontainers-go to v0.45.0 ([a9e82c4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a9e82c4e1d4b4ccf4226e326ac61d452428a21cb))
- **generator**: keep subcommands when one run re-renders several commands ([2aa3fc8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2aa3fc85ac57b7325ec75d739838cd7bab67fbf8))
- **deps**: update go modules ([c3e108c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c3e108cfbb92d6b171c6c764dfa81e431da122f3))
- **deps**: update module github.com/azure/azure-sdk-for-go/sdk/azcore to v1.24.0 ([cb90680](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cb90680676e2d111e4e239f11701900d0361a63a))
- **deps**: update go modules ([7a81f8f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7a81f8ff1dd00f132051084147b5ac0701c4a797))
- **deps**: update aws-sdk-go-v2 monorepo ([52543d2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/52543d2cb75434268e4352e8f1eeee811638a44f))
- **deps**: update module golang.org/x/crypto to v0.59.0 [security] ([5cb73c7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5cb73c72b179a9ebc954eb371f1ddd9b1e5a2668))
- **deps**: update aws-sdk-go-v2 monorepo ([8147a14](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8147a144b938514ee59b3c1a5dddf4cbb3ad1943))
- **deps**: update go modules ([1c0dac0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1c0dac01072ea641cb3e919c73cbbbc12a58bb78))
- **deps**: update aws-sdk-go-v2 monorepo ([a3e159a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a3e159ad53062c5ce1cacb79da1566febbc5f452))
- **deps**: update aws-sdk-go-v2 monorepo ([3c25c29](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3c25c2911f4e7a763b6bdf9db399cf95835360f1))

## [v0.50.4](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.50.4)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.50.3...v0.50.4)

### Notes

- Correcting the note on HOME in this release: with HOME unset, empty, relative or naming no existing directory, a tool uses the home directory of the user's account, so its config and `config set` keep working. It uses the /etc file alone only when there is no usable home at all.

- With HOME unset, empty or relative, a tool no longer reads a config file from under the working directory, and `config set` targets the /etc file instead.

- The project-local config filter now matches protected keys in any case, at any depth.

- A generated tool's release job now signs with sigillum rather than gtb. Re-run `gtb enable signing --key-id <key>` to move an existing project across. On GitLab a mirrored component source or an overridden goreleaser image has to carry sigillum.

- Generated tools gain internal/trustkeys/authority/ on regenerate. If your rotation-authority key is in internal/trustkeys/keys/, move it there and ship a release, or a release signed with it still verifies.

- A generated tool with release signing now builds and signs in CI without hand-wiring: set the SIGNER_ROLE_ARN CI variable, then re-run `gtb enable signing --key-id <key>` or `gtb regenerate project` on an existing project.

### Bug Fixes

- **config**: find the home directory from the account when HOME can't say ([b083833](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b08383336a05365044c44185ce94381459649e57))
- **config**: read no user config file without an absolute home directory ([6db9763](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6db97631e1ae5bc9e0a4d97191e10144e8b0989a))
- **config**: compare protected project keys case-insensitively ([584fa45](https://gitlab.com/phpboyscout/go-tool-base/-/commit/584fa456e2e3375b6eeff5e3fce3b8fcb1c99cb2))
- **generator**: point the remaining signing guidance at sigillum ([981e480](https://gitlab.com/phpboyscout/go-tool-base/-/commit/981e48007f25b1ed7d80ca859dc51221bf0047e6))
- **generator**: sign a generated tool's releases with sigillum ([888784d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/888784d98ba448c0b25af09984ca02e9ee4bc0f8))
- **generator**: keep a generated tool's rotation authority from signing ([50db773](https://gitlab.com/phpboyscout/go-tool-base/-/commit/50db7730f6494f3affb4b4429288132078789dbd))
- **generator**: wire the release job when a tool signs its releases ([3baf15d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3baf15d97938fa0c5fb02674e66acd6d099af9dd))
- **deps**: take klauspost/compress v1.20.3 for GO-2026-6865 ([a211056](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a211056ff7d99131794188bb2c6cce4a56c55ef3))

## [v0.50.3](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.50.3)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.50.2...v0.50.3)

### Bug Fixes

- **deps**: update module gitlab.com/phpboyscout/go-tool-base to v0.50.2 ([d81cf26](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d81cf2602d895c9a8e1730c547565e489917c503))
- **deps**: update go modules ([23580a6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/23580a6538009954a2bf09b22b788f451a4521af))

## [v0.50.2](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.50.2)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.50.1...v0.50.2)

### Bug Fixes

- **deps**: update phpboyscout modules ([e1b3201](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e1b3201eb8d91581181fd62e250d67a8c6eb74d1))
- **deps**: sync the workspace after the go modules update ([73587a3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/73587a38fcf5f79bf539f8fb89d08f4453ffa7dc))
- **deps**: update go modules ([1a4613f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1a4613f17dcba2ca8f5dc6f94b4e8bbbdc6f2506))
- **deps**: sync the cli module's go.sum with the workspace ([6e87fea](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6e87fea174176c92e21508d949b2718aad867f0e))
- **deps**: update phpboyscout modules ([ce691a0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ce691a05668ada8fd555b72b375925b2626452d3))

## [v0.50.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.50.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.50.0...v0.50.1)

### Notes

- Clone, Fetch, Pull and Push now refuse to send a token to any host but the forge's own, with `ErrUntrustedRemote`. With a token configured, a template cloned over HTTPS from a different forge than the release source now fails with that error instead of cloning. The release source's `host` may still be written as a URL (`https://git.example.com`); only its host and port are used.

- A repository token is now sent only to its forge's host, over HTTPS (go/repo v0.9.0). For gitea, a self-hosted GitLab or GitHub Enterprise, set the release source's `host` as a bare `host` or `host:port`, or token authentication fails. Log lines also change: go/redact v0.3.2 masks more provider tokens as `<redacted-token>`, and go/controls v0.9.0 adds a `stack` attribute to its callback-panic lines.

- `gtb enable signing` and `gtb disable signing` no longer record your edits to `.goreleaser.yaml` as gtb's own, so a later `gtb regenerate project` asks before overwriting them instead of doing it silently.

- `gtb enable signing` and `gtb disable signing` no longer write a `.goreleaser.yaml` that `.gtb/ignore` lists but that does not exist yet.

### Bug Fixes

- **deps**: sync the workspace after the aws-sdk-go-v2 bump ([0c5eb92](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0c5eb9264d11bd74dd101801c867a86def82277a))
- **deps**: update module github.com/aws/aws-sdk-go-v2/config to v1.33.13 ([3396821](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3396821986ed1bc16eff3cbc8f806cce6f81d576))
- **vcs**: normalise the release source host before go/repo sees it ([0631911](https://gitlab.com/phpboyscout/go-tool-base/-/commit/06319110a7474bda70df8f6971799a60872b9ea2))
- **vcs**: send a repository token to the release source's host ([23e2c17](https://gitlab.com/phpboyscout/go-tool-base/-/commit/23e2c173b6dd56ca203d2a6e33cbf65dd09477d6))
- **deps**: sync the workspace after the go modules bump ([bac076b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bac076bc975d808c2e922558c30bcb3df41e0f17))
- **deps**: update go modules ([ac72c56](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ac72c56326149f0f2345d03252824ec52df4d87b))
- **deps**: update go/transport to v0.6.4 ([82ce633](https://gitlab.com/phpboyscout/go-tool-base/-/commit/82ce633cfc4897ba145aff868f7fbd7c8b497856))
- **generator**: signing no longer adopts an edited .goreleaser.yaml as the baseline ([78b13e5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/78b13e52817cb426636ed7b2a1efeead73b80563))
- **generator**: enable signing no longer creates an ignored .goreleaser.yaml ([501cba1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/501cba1a002beabf55b025a8240b43d4aaa54747))

## [v0.50.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.50.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.49.0...v0.50.0)

### Notes

- `gtb generate command --with-initializer` produces a command that builds again, and its initialiser now runs under `init`. A command generated with it since v0.43.0 picks up the fix when you run `gtb regenerate project`; the `Init<Name>` function in your `main.go` is unchanged.

- `update --from-file` now honours `update.require_checksum` and `update.require_signature`. Earlier releases installed an offline archive without the checksum or signature check those settings require; a tool that sets either should take this release.

- A generated project can publish its tool to a Homebrew tap. Pass `--homebrew-tap <owner>/<name>` to `gtb generate project`, or run `gtb set homebrew.tap <owner>/<name>` then `gtb regenerate project`. GitLab projects push with the CI job token, so the tap must allowlist the project; GitHub projects need a `HOMEBREW_TAP_TOKEN` secret. See docs/how-to/framework-cli/publish-to-homebrew.md.

- Release archives now carry README.md, CHANGELOG.md and LICENSE as 0644; earlier releases packed them world-writable. A project generated by gtb gets the same fix when it runs `gtb regenerate project`.

### Features

- **generator**: publish a generated tool's cask to a Homebrew tap ([ce73e6f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ce73e6f598774a419f1c5baa265800f7c062ce39))

### Bug Fixes

- **deps**: sync the cli module with the workspace ([a9d0d88](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a9d0d88cee05a8df63b76f38d225700e394b4d1c))
- **deps**: update aws-sdk-go-v2 monorepo ([708d33f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/708d33f3494d215ec3d2547dcfdd5a629c84a7d4))
- **generator**: make a generated command's initialiser build and run ([c14d8fc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c14d8fc6c0d5a6d0725300254c7b0026621a2c14))
- **update**: honour required verification on an offline update ([71d814c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/71d814c815815387dc0abb610f0eb4ce4548900d))
- **deps**: update github.com/go-jose/go-jose/v4 to v4.1.6 ([753a546](https://gitlab.com/phpboyscout/go-tool-base/-/commit/753a5468077335d394498b637ddcc111e17786c3))
- **deps**: update golang.org/x/net to v0.62.0 ([701350e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/701350e576fa00709a4956f4551318c46788198e))
- **release**: ship archive files as 0644, not world-writable ([5366c97](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5366c974b2e3d4d46364c1c5012d223964492b54))

## [v0.49.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.49.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.48.0...v0.49.0)

### Notes

- gtb no longer calls a model unless asked. Pass `--ai`, set the project's choice with `gtb set generator.ai true`, or answer Yes in `gtb init`; `ai.provider` alone no longer turns on model-written docs, and `--agentless` is removed (use `--no-ai`).

- `doctor`'s Chat providers check now reads each configured provider's API key the way the chat client does. It fails, and `doctor` exits non-zero, when no provider in use (`ai.provider` and its fallback chain) has a key that resolves, so a CI job that runs `doctor` against a tool with no usable provider key will now report it. When only some of them have no key, or a configured key that cannot be read, the check warns instead, because the fallback client still builds. `openai-compatible` is no longer credited with `OPENAI_API_KEY`, and running it without a key is reported as a note. `gemini-vertex` uses Google application default credentials: `init ai` no longer asks for a Gemini key for it, and `doctor` no longer lists it under the Gemini key.

- Chat provider keys now resolve through the same walk `doctor` reports from, so the two agree on every provider, including Azure. A keychain entry that cannot be read now fails with its reason instead of reporting a missing key, and when a plaintext key sits below a broken keychain entry the key is refused rather than used silently. `gemini-vertex` no longer fails when a Gemini key is also configured. A caller passing the deprecated `chat.Config.Credentials` into `NewFromProps` now gets GTB's configured walk instead; pass `Config.Credential` or `Config.Token` to supply your own key. `SettingsFromProps` now always sets `Config.Credential` for `azure-openai`, so a caller that passes the result to `chatazure.New` with `WithTokenCredential` (Entra ID) must first set `Config.Credential` to nil, or construction fails with "both WithTokenCredential and Config.Credential are set".

- `update` can roll back and pin. `update --rollback` installs the release before the running one (or `--rollback=vX.Y.Z`), asks first at a terminal, and pins the tool there; `update --pin` / `--pin=vX.Y.Z` stays on a release, and `update --unpin` resumes updates. A pinned tool's update check stays quiet, even under the `enabled` policy. Behaviour change: at a terminal, `update --version` naming an older release now asks before installing it. Implementations of `update.Updater` gain `ReleaseBefore`; see the migration note.

- On the static release channel a prerelease tag publishes its manifest but no longer moves `latest.json`; a generated tool picks up the script change on `regenerate`.

- `update --version` accepts dotted prerelease tags such as `v1.2.0-rc.1`; `v1`, `v1.2`, build metadata and an unprefixed version are still refused.

- A generated project's README now says to install gtb from a release and run `gtb update --version`, not `go install`; regenerate offers the updated README.

### Features

- **generator**: call a model only when the run, project or person asks ([5e16500](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5e165003542b187480b7c553b93393882dd65dd5))
- **update**: roll back to an earlier release and pin a tool to one ([72ca4ff](https://gitlab.com/phpboyscout/go-tool-base/-/commit/72ca4ff48c2c7eb86ffd62aa341c5694af7fcf93))
- **update**: add the update pin marker and honour it in the pre-run check ([2ef6f02](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2ef6f02b2a4150b503b696efb57e7595973d2cfa))

### Bug Fixes

- **deps**: update module github.com/aws/aws-sdk-go-v2/service/s3 to v1.114.4 ([4cfaf63](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4cfaf63d5048ab6f7102d768a043c98d527df2ac))
- **doctor**: judge each chat provider's key the way the client reads it ([03d48ae](https://gitlab.com/phpboyscout/go-tool-base/-/commit/03d48aef735d9a41e4d459e7abb4126934eb9fea))
- **chat**: resolve provider keys through the credential walk doctor reports ([8f4d9a6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8f4d9a661a500ca4f1d17d882f2ccd65e84620d0))
- **update**: report a corrupt pin only when an update check runs ([bf250d7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bf250d79fc10152e09ddcd1febd6d782cceea1d1))
- **release**: leave latest.json alone when a prerelease is published ([6763414](https://gitlab.com/phpboyscout/go-tool-base/-/commit/67634146a2f308d7c7a633f4aed68e3427fc0373))
- **update**: accept dotted prerelease tags in update --version ([6e830db](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6e830dbdacf154d50b670f22d5282ef8601be15b))
- **generator**: stop telling people to go install gtb ([534a117](https://gitlab.com/phpboyscout/go-tool-base/-/commit/534a117a0473160afd0b673e9c0c308b6948b032))

## [v0.48.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.48.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.47.0...v0.48.0)

### Notes

- `gtb init` can store a generated SSH key's passphrase in the OS keychain so gtb's git operations can open the key, `init <forge>` re-runs SSH setup over a recorded key, and `forge.ConfigureSSHKey` now returns an `SSHKeySelection`.

- gtb now asks ssh-agent first for a recorded SSH key, offering only that key, so a passphrase-protected key generated by an earlier `gtb init` works once you run `ssh-add <path>`.

- `gtb generate project --config-key-case exact`, the wizard's Configuration page, or `gtb set config.key_case exact` make a generated tool compare config keys exactly.

- A tool can declare `props.Tool.Config.KeyCase: "exact"` to keep config keys exactly as each source spells them, and every Store the framework builds for it follows. `config unset` no longer removes a required key named in a different case.

### Features

- **setup**: store a generated SSH key's passphrase in the keychain, or rely on ssh-agent ([f64505a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f64505a1ea263570ed191eb2bdc09499b3307c31))
- **generator**: let an author choose case-sensitive config keys ([676558e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/676558ec5af8fcd99d8e1ae4925b1d783ea37a61))
- **config**: let a tool declare case-sensitive keys, applied to every Store it builds ([ac54d69](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ac54d69a095827398dcbb3274dba16875a0e4a08))

### Bug Fixes

- **deps**: ask ssh-agent first for a recorded SSH key (go/repo v0.6.0) ([f340c3b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f340c3b98c284f21c5158043387297597e811343))

## [v0.47.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.47.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.46.1...v0.47.0)

### Notes

- go/config is now v0.21.0. A config file holding two keys that differ only in case, such as `Log.Level` and `log.level`, used to load with one chosen at random. The tool now stops at startup and names the file and both spellings. This also applies when both keys hold the same value. `config set` on an existing key spelled differently now edits that key in TOML, JSON and HCL files instead of adding a second one, and `config unset` now removes it where it used to remove nothing. See the migration note on config keys that collide in case.

- go/controls is now v0.8.0. A panic in a supervised service's start, status poll or health check is now that service's failure instead of crashing the process; without `controls.WithStopOnGiveUp()` the process stays up but not ready. The background-services how-to shows how to make the tool exit non-zero when a service gives up.

- Self-update now refuses a release signed by the rotation-authority key; tools can mark such keys with `props.SigningConfig.AnchorOnlyKeys`.

### Features

- **controls**: adopt go/controls v0.8.0 so a supervised tool exits on give-up ([23856e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/23856e640ee9ec7b1d8d0e46fb65679e528753a2))

### Bug Fixes

- **deps**: sync the cli module with the workspace ([047f093](https://gitlab.com/phpboyscout/go-tool-base/-/commit/047f09312765ae94fdd52a9d0c4a60cccfa334b6))
- **deps**: take awsclient@v0.1.2, azureclient@v0.1.2, changelog@v0.4.1, config-afero@v0.1.13, config-aws-s3@v0.3.5, config-aws-secrets@v0.3.4, config-aws-ssm@v0.3.3, config-azure-appconfig@v0.3.4, config-azure-keyvault@v0.3.5, config-consul@v0.3.3, config-dotenv@v0.2.12, config-gcp-gcs@v0.3.5, config-gcp-parameter@v0.3.4, config-gcp-secret@v0.3.5, config-hcl@v0.2.12, config-ini@v0.2.12, config-json@v0.2.12, config-keychain@v0.2.11, config-properties@v0.2.12, config-toml@v0.3.12, config-vault@v0.4.4, config-xml@v0.2.12, credentials@v0.3.3, forge@v0.31.1, gcpclient@v0.1.2, httpclient@v0.2.4, mcp@v0.2.1, output@v0.2.3, repo@v0.5.1, signing@v0.10.1, transit@v0.2.4, transport@v0.6.3 ([002d54c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/002d54c1823461c05053fc1e48bfb74c57655d45))
- **config**: probe the keychain before building a keychain source ([1af47bd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1af47bd16f941e958168ffc97e9b0321a249dcdb))
- **deps**: update go/config to v0.21.0, which refuses keys that collide in case ([720bf66](https://gitlab.com/phpboyscout/go-tool-base/-/commit/720bf66149073188090ed6a0a77411d297096ee2))
- **update**: refuse to replace a package-managed binary ([feded5b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/feded5ba08639ad5f3c7c2bcab2dbd894a185436))
- **setup**: return ErrInputEnded when a select's last piped choice is out of range ([6382b24](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6382b2497bc6fb14d0ec27bae513313579048c8a))
- **update**: refuse a release signed by the rotation-authority key ([7bf323e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7bf323e821db7ce6d3a0602abafe8d8bbf585ff3))

## [v0.46.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.46.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.46.0...v0.46.1)

### Notes

- `chat.ProviderNames` is removed. Use `chat.ProviderModules()` for every provider the adapter knows, or `chat.LinkedProviders` for the ones a binary links (see the migration note).

- Credential redaction in logs and telemetry now also masks secret_key, private_key, access_key, client_secret, id_token and private_token, and in JSON key and api-key (go/redact v0.2.3), so some log lines read differently.

### Bug Fixes

- **deps**: update aws-sdk-go-v2 monorepo ([af0d86e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/af0d86e28c1706e4fd13b9ec10b9580f21fbbe92))
- **deps**: take grpc v1.84.0, grpc-gateway v2.31.0 and google api v0.301.0 ([2c60322](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2c603226476138eaa9aedfc7dad35c182f134e92))
- **deps**: bring the estate modules the release check found stale up to date ([0165615](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0165615f57e1ee699eaaefd7604b989c07fe327d))

### Other

- **chat**: remove ProviderNames, which lost its last caller ([e571d96](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e571d96d3cc488f0f5b30a58a22681c83cd77f2a))

## [v0.46.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.46.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.45.3...v0.46.0)

### Notes

- An unattended run (CI, or stdin not a terminal: systemd, a pod, cron,
  piped input) no longer makes the pre-run update check, so the enabled
  update policy no longer blocks it, and with init enabled it no longer
  needs a config file. A person at a terminal sees no change. See
  docs/reference/migration/v0.x-unattended-runs-start-without-a-person.md.

- gtb generate and regenerate keep a file they did not create instead of overwriting it, and leave an existing Renovate config alone.

- A GTB tool stopped by SIGINT, SIGTERM or SIGHUP now drains and then dies
  by that signal instead of exiting 128+signum. A shell's `$?` is
  unchanged, but systemd and anything reading the wait status now see a
  clean stop by the signal, so `SuccessExitStatus=143` workarounds can go.
  SIGHUP now drains like SIGINT. A tool started with SIGINT or SIGHUP
  ignored (a background job, `nohup`) keeps ignoring it. A drain that fails
  exits with its error's code. See the migration note "a signal-ended run
  dies by its signal".

- Generated projects now ignore dist/, so their release builds stop reporting -dirty; an existing project picks it up on its next gtb regenerate project.

- Generated projects now release through colophon instead of
  releaser-pleaser, on GitLab and GitHub. gtb regenerate project moves an
  existing project over; add a COLOPHON_TOKEN CI variable or secret (not
  CI_JOB_TOKEN or GITHUB_TOKEN) and close releaser-pleaser's open release
  MR. See docs/reference/migration/v0.x-generated-projects-release-on-colophon.md.

- A generated tool that selects claude-local or codex-local but never passes
  them tools can ship without the MCP SDK: set chat.tool_bridge: false
  (gtb set chat.tool_bridge false, or --chat-tool-bridge=false). Those
  providers then refuse tools.

- The chat providers move to go/chat v0.32.0. Unset models now default to
  claude-opus-5-5 (with 16000 max tokens), gpt-6.1-sol and gemini-3.8-flash;
  set the model to keep a previous one. Refusals are reported as
  chat.ErrRefused instead of an empty success. claude-local no longer gives
  the model the claude CLI's own tools (Read, Grep, Write). claude-local and
  codex-local need go/chat-mcptools linked to accept tools: a generated tool
  gets the import when either is selected; a hand-wired tool adds it to main.

- Accessible prompts can take a secret again: the AI key, Bitbucket app
  password, manual token and SSH passphrase are read hidden at a terminal,
  and as a plain line on a pipe. A tool's own secret field should take
  EchoMode(setup.SecretEchoMode(p.GetIO())).

- A form fed piped answers that run out before its questions do now fails
  with setup.ErrInputEnded instead of silently taking defaults. Give one
  line per question; an empty line takes that question's default.

- Accessible prompts (--accessible, GTB_ACCESSIBLE=true) now skip the pages
  an earlier answer hides, show current values, and let Enter keep a
  pre-filled answer. The generate project wizard no longer panics there.

- Generated projects can declare config source slots with
  `gtb generate --config-source name=kind`; see the generate reference.

- Errors logged as an attribute beside a different message, such as
  `log.Error("command: failed", "error", err)`, show their reason again at
  normal log levels; it had appeared only under `--debug`.

- Config sources can now be a Cloud Storage object (`gcp-gcs`), Secret Manager secrets (`gcp-secret`) or Parameter Manager parameters (`gcp-parameter`), authenticated through Application Default Credentials.

- Config sources can now be an Azure Storage blob (`azure-blob`), Key Vault secrets (`azure-keyvault`) or App Configuration settings (`azure-appconfig`), authenticated through the standard Azure credential chain.

- Config sources can now be an S3 object (`aws-s3`), Systems Manager parameters (`aws-ssm`) or Secrets Manager secrets (`aws-secrets`), authenticated through the standard AWS credential chain.

- Config sources can now be a Vault KV v2 secret (`vault`) or a Consul KV prefix (`consul`), with tokens from the provider's own variables or GTB's `auth.env` / `auth.keychain` / `auth.value` rungs.

- Config sources can now be a fixed file (`file`) or the OS keychain (`keychain`): blank-import `pkg/config/sources/<kind>`, declare the slot, and configure it with `init config <name>`.

- `<tool> init config <name>` configures each config source a tool declares.

- `--config` no longer appears as a `config` key in `config list`, and no longer hides keys under `config.`.

- Tools can declare config source slots in `props.Tool.Config.Sources` and place them in the layer list. No source kinds ship yet; they follow.

- A project-local config file can no longer set `config.sources`, trusted or not; `config trust` does not re-admit it. Nothing reads it yet: it prepares for config sources.

- Generated tools can read TOML, JSON, HCL, INI, XML, .env and .properties config files: declare them with `--config-formats` (or `gtb set config.formats`), and choose the tool's own file format with `--config-format`.

- When a tool's own config format changes, a user whose file is still in the old format is stopped with both paths named and told to run `<tool> config convert --from <old> --to <new>`. Nothing is converted automatically; `doctor` reports the same condition.

- A tool's own config file can be TOML, JSON or HCL: set `props.Tool.Config.Format` and link the format. `init` writes `config.<ext>` in that format, and `config edit` and `config unset` work on it. `setup.DefaultConfigFilename` is deprecated in favour of `props.Tool.ConfigFilename()`.

- A project-local config file may be in any format the tool links (`.mytool.toml` beside nothing else), and is trust-filtered the same way. Two project files in one directory now stop the command. `setup.DiscoverProjectConfig` is deprecated in favour of `setup.FindProjectConfig`.

- Config files can be TOML, JSON, HCL, INI, XML, .env or .properties when the tool blank-imports `pkg/config/formats/<format>`. A `--config` file with one of those extensions is now refused unless the format is linked; a `.json` file used to be read as YAML. See docs/reference/migration/v0.x-config-stack.md.

- A tool can now order its configuration layers: `props.Tool.Config.Layers`, lowest precedence first, is the precedence. `props.Tool.ConfigLayers` is deprecated, and a generated project's `properties.config_layers` moves to `properties.config.layers` on the next regenerate. See docs/reference/migration/v0.x-config-stack.md.

### Features

- **root**: start an unattended run without a person ([0f0c93a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f0c93ac24a0ac237895b84c05e5c0fa8c239f17))
- **root**: end a signal-ended run by its signal, and drain on SIGHUP ([7e9d6b8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7e9d6b87a0eeab298820c03d6fb0deeef7c353e4))
- **doctor**: report environment variables that set undeclared keys ([294d700](https://gitlab.com/phpboyscout/go-tool-base/-/commit/294d70088897afaaa3579a8861fadebfa580a9e4))
- **config**: name the environment variable behind a refused key ([42fa545](https://gitlab.com/phpboyscout/go-tool-base/-/commit/42fa54502edb7c112200ef1bf5aa5d2eb7fd9f08))
- **generate**: let a tool opt out of the chat tool bridge ([a194a41](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a194a415b7907cbf5dcd2ed5ef3e97cb2ffb3362))
- **chat**: update the go/chat family and link the tool bridge local CLIs need ([9fe7de8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9fe7de853102de7fe93e6ca655989c58886457d2))
- **config**: the store closes the clients its config sources build ([5710d0a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5710d0a29cc068db1e80ff9fbd5111b65c462efb))
- **doctor**: report the config stack in the order it resolves ([fbf805f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fbf805f6e4056f6b20ed82d85ead300666b35475))
- **config**: record how each config source fared and which credential answered ([98e247c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/98e247c034a88f170d235185adc3cc1a9d086dd2))
- **generator**: end the wizard on a summary and a confirm ([a6e076f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a6e076f1c9e56f21e6fea46f2e95d4d315364e10))
- **generator**: the wizard's Configuration page ([5bfe06f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5bfe06f674bf4cb0f650206ab2f8e71d875892f6))
- **generator**: declare config source slots in the manifest and scaffold ([15ea98a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/15ea98a47a319d139d5527658907928bff9dd723))
- **config**: gcp-gcs, gcp-secret and gcp-parameter config sources ([d5d0d3a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d5d0d3adb0358ea880756861ffe9b292c0d84631))
- **config**: azure-blob, azure-keyvault and azure-appconfig config sources ([9a94115](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9a941156f25610c205bb38d5fd8add11a7ceb757))
- **config**: aws-s3, aws-ssm and aws-secrets config sources ([249cdf8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/249cdf8c6ca2f3e8f4a35153e93b9f1826137fff))
- **config**: vault and consul config sources ([707fa6c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/707fa6c6dca5cd7dd14ffd871b7721ef7c4f1ce9))
- **config**: file and keychain config sources ([9d24b1d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9d24b1dbf1f87d441b2c6d857e843f1de6b433c9))
- **config**: init config <name> configures a declared source ([dd92682](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dd92682b86f02dcc38b5ae463bdfdc067796bf85))
- **config**: a tool can declare config source slots ([686025b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/686025b1be92513fe64bcb46229912db8d9daa9b))
- **config**: a project file can never choose a config source ([74b2a95](https://gitlab.com/phpboyscout/go-tool-base/-/commit/74b2a9595505f3fbe4e98c03e11affedd809aa99))
- **generator**: a generated tool links the config formats it declares ([737d8e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/737d8e69f208f07aa22c26ef2f605845d2be714d))
- **config**: a tool refuses a config file left in its previous format ([43053a6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/43053a6130dc367b985dc167826febb5fcc1b0c5))
- **config**: a tool's own config file may be TOML, JSON or HCL ([02baa43](https://gitlab.com/phpboyscout/go-tool-base/-/commit/02baa437ac0b84a91a2a21b433bd48ddbc27d121))
- **config**: the project-local file may be any linked format ([22e6fbf](https://gitlab.com/phpboyscout/go-tool-base/-/commit/22e6fbfa98b6820034a997880799ef073172dfbc))
- **config**: config files are read in any linked format, chosen by extension ([33fa7d2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33fa7d2dd95227020d6084867e2e529b68919a53))
- **config**: the declared config layer order is the precedence ([4141f50](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4141f5034f14c2e98c6f93cd53f5800d9e5b08bd))

### Bug Fixes

- **deps**: move to OpenTelemetry v1.47.0 and go/observability v0.3.3 ([1955247](https://gitlab.com/phpboyscout/go-tool-base/-/commit/195524789d318c82c63521d0f3f71f0d97561232))
- **generator**: keep a file gtb never created, and do not duplicate a Renovate config ([c2b56f2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c2b56f2b81467a19446e347ebe558a30cf58c5ea))
- **docs**: describe ask only when the ai feature is on ([90aac8d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/90aac8dc167707ef7581bf852d9a46d9222e9492))
- **deps**: take golang.org/x/net v0.60.0 and Go 1.27.2 ([0f6e3ab](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f6e3ab4207789b94c3d29a81b03919449fc3410))
- **generator**: ignore dist/ in a generated project ([7f1af84](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7f1af84601bb7fce28055ef41abb2eeb1bf04ceb))
- **setup**: stop the form refusal telling every command to take flags ([290c19c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/290c19cf70f4dd5d388f13c7076378c923847b96))
- **generator**: release generated projects through colophon ([be1167e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/be1167ea9a83a43d18e67ffef6f3269128c29b65))
- **generator**: describe a command by its path in its docs page ([f971966](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f9719668f9c3b4ce7e4d91a39cf9eff3302e618c))
- **setup**: stop writing a .gitignore into the config directory ([ad1fab0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ad1fab0216efba8bb95b36f632fb0fe2de5f2028))
- **generator**: send no default model to an OpenAI-compatible backend ([c163240](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c1632408ece6946950e7997050e0710655376624))
- **setup**: take a secret at accessible prompts ([d66c8f3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d66c8f378d0a74c82699aca0e51c9ffb76dff7e1))
- **deps**: update module github.com/aws/aws-sdk-go-v2/service/s3 to v1.114.0 ([ca3dda2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ca3dda28ae9446160a87674a501409e3a69d7988))
- **setup**: fail an accessible form whose answers run out ([804039b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/804039bd88954065e155f4bc795ef8750a9665e5))
- **setup**: skip hidden pages at accessible prompts ([2344790](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2344790ecdb8f2103d07910d0540c9ae3497b033))
- **setup**: read accessible answers a line at a time ([7364347](https://gitlab.com/phpboyscout/go-tool-base/-/commit/73643475b6a1e182b8bca61668ccf6012008f7da))
- **generate**: leave an unset MCP mode unset on a wizard revisit ([598d25a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/598d25a5d7464a8e843df6569c8bd02de6ca1b10))
- **generator**: name a missing pkg/cmd with a sentinel ([d4908ee](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d4908ee947868f1886df03c74b6f7615fa0cc101))
- **generator**: print dry-run previews to the invocation's stdout ([106907f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/106907fad0335ab59157ddffab29aa837b8f5af6))
- **generator**: render sub-second update intervals as durations ([74e0195](https://gitlab.com/phpboyscout/go-tool-base/-/commit/74e0195d99ca008654da53c75b28039234db6ff7))
- **deps**: update bubbletea, go-crypto and genproto ([3766070](https://gitlab.com/phpboyscout/go-tool-base/-/commit/37660701b17fdfc7f88c24a0face9373401734b8))
- **logger**: keep an error's reason when the log message does not carry it ([ab49325](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ab49325effd97ef9e08408522adaadc10185a706))
- **deps**: update go/mcp to v0.2.0 and the CLI's go-tool-base require to v0.45.3 ([7f9b39a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7f9b39aaa797571013306d42d32d70aeb240702b))
- **deps**: sync cli/go.mod to azcore v1.23.2 ([23ea44a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/23ea44acbd6050eff319eee308b0be126251005d))
- **deps**: update module github.com/azure/azure-sdk-for-go/sdk/azcore to v1.23.2 ([e58164f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e58164f2e28a3239bbde213825d51c5c79f45309))
- **generator**: write manifest features in their canonical order ([a0328c4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a0328c446027159c895c83ad91faab42a69b3b94))
- **generator**: name the config sources in the generated config.go's header ([2b6d7f7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2b6d7f7130a3e80523412c4a2d196c24c65d972f))
- **setup**: leave an existing config file as written when init runs ([5c13057](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5c130577186f949210109aa391ef78375fffd465))
- **config**: apply a config source's policy when the store first loads it ([d753306](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d75330699a5b0ddfbee8371ca11fedd5961d649d))
- **config**: hand the GCP sources' clients to the store ([0c117d1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0c117d1d7298a96c65ebfdc99b8357381d27328e))
- **generator**: explain the wizard's Configuration page and show every row ([131eb76](https://gitlab.com/phpboyscout/go-tool-base/-/commit/131eb768d472c1f047e4b7db14c818d5617467ca))
- **setup**: keep a field editable when huh refuses a page change ([5aaeb41](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5aaeb419058e245e9ed0c8c5637b0d748a281ba1))
- **deps**: require config v0.20.0 and read provenance through DefinedIn ([6711131](https://gitlab.com/phpboyscout/go-tool-base/-/commit/67111318d24fe4733f1403799911b4c7862080c8))
- **deps**: update module github.com/aws/aws-sdk-go-v2/service/s3 to v1.113.4 ([b9f9163](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b9f9163432262776a73b6981a2d180aa98ffc2d2))
- **config**: --config is not a configuration key ([6619efd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6619efd5c65db8d9497b82ee0bf5346ba62fcbd0))

### Other

- **setup**: share the config key recognition rule ([4f7be62](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4f7be62adc05a46f5a3df4e643926c114a438774))
- **config**: one catalogue of what each source kind's init config asks ([77d47b3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/77d47b3a6078e859eebbff32c1e1015d25b8a3cc))

## [v0.45.3](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.45.3)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.45.2...v0.45.3)

### Notes

- Releases are announced to the estate's release feed and to Discord.

- v0.45.0, v0.45.1 and v0.45.2 published every object but did not move the
  static channel's pointer; this release does, and starts the chain.

### Bug Fixes

- **release**: the pointer's PUT carries its payload hash ([1bc67b3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1bc67b3991d9283e588ef2d2d1667c4bdb7f00a0))

## [v0.45.2](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.45.2)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.45.1...v0.45.2)

### Notes

- v0.45.1, like v0.45.0, published every object but did not move the
  static channel's pointer; this release does, and starts the chain.

### Bug Fixes

- **release**: the pointer is read with a signed GET, and a refusal is shown ([bdba351](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bdba35176c65ea8068e2572c14320773cc548e10))

## [v0.45.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.45.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.45.0...v0.45.1)

### Notes

- v0.45.0's binaries reached the store but its pointer did not move, so no
  tool was offered it; this release moves the pointer and starts the
  static channel's chain. A gtb installed before v0.45.0 updates through
  the GitLab release as before.

### Bug Fixes

- **release**: the pointer publisher is handed the store's credentials ([0a5c15e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0a5c15eaf953b1a4a8632f3312870d48b5a7e013))

## [v0.45.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.45.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.44.0...v0.45.0)

### Notes

- A generated project can now self-update from a static location instead
  of its forge: `gtb generate project --release-channel static
  --release-base-url <https URL>`, or "A static location" on the wizard's
  self-update page. The release configuration publishes the pointer and
  per-tag manifests the tool reads (GoReleaser Pro). A project generated
  with `--no-forge` can enable `update` this way. The direct channel's
  flags and manifest keys are withdrawn; an existing `release_source.direct`
  block is dropped on the next regenerate. See the migration note
  docs/reference/migration/v0.x-static-release-channel.md.

- gtb now checks for and downloads updates from
  https://pkg.phpboyscout.uk/go-tool-base directly, reading a small pointer
  and a per-release manifest there, so `gtb update` no longer consults
  GitLab at all. An installed gtb from before this release still updates
  through the GitLab release's asset links, which point at the same store.
  The layout is documented in docs/reference/static-release-channel.md.

- A generated project's release now runs the binary it built, `<tool> version --ci`, before publishing anything, so a release whose binary cannot start fails instead of shipping. Existing projects pick this up on their next `gtb regenerate project`; a project that lists `.goreleaser.yaml` in `.gtb/ignore` adds the `hooks.post` block to its build by hand.

- `update` no longer prints "Update complete" when the running binary is already the latest release; it says nothing was replaced, exits 0, and `--output json` reports `"updated": false`. The post-update config refresh now works on GitLab-hosted tools: it ran `init` with the GitHub profile's `--skip-login` flag, which a GitLab tool's `init` refused, so the refresh had never run for them.

### Features

- **cli**: the wizard and flags offer the static release channel ([4ed5d1a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ed5d1a80183ba9f56f5f78a29229edceac3bee1))
- **generator**: a project can release on the static channel ([92355ec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/92355ec5260b1087bc897cf71088c951a75bf30d))
- **cli**: gtb publishes and self-updates from the static release channel ([86c75af](https://gitlab.com/phpboyscout/go-tool-base/-/commit/86c75af9ff8277a249c1063cdbe1e1c3df8031c5))
- **setup**: the updater takes the static channel from the tool's release source ([451e924](https://gitlab.com/phpboyscout/go-tool-base/-/commit/451e9240e39c042541a046aac522b5f253cccdab))
- **release**: static.Channel reads the pointer, the chain and the files they name ([49aafd5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/49aafd51f21fbda7396aadfada17e00f1f88084c))
- **release**: releasemanifest reads the dist goreleaser has before publishing ([dbbfe20](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dbbfe202ebab0282f2b2161ca6cf93def41eb23f))
- **props**: ReleaseSource.BaseURL and the static channel layout reference ([fb2bbc0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fb2bbc0fe61d0c8091f97f94f86b1ff3227bfe14))
- **release**: go tool releasemanifest writes a tag's manifest from goreleaser's dist ([8716168](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8716168466cd0f378220cceff924acef32b6d6cc))
- **release**: the static channel's two documents, shared by writer and reader ([18fb54b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/18fb54b38a233805c4987f6c514d6838eac5b8d8))

### Bug Fixes

- **release**: the build runs the binary it made before anything is published ([c0a0742](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c0a0742883676f2f1b9fbba24873250e19424143))
- **update**: say when nothing was replaced, and refresh config with no profile's flag ([ea04f5f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ea04f5fe3d5f850f3a398b2d29eacf3e18333b81))

### Other

- **setup**: the updater reads releases through a ReleaseChannel seam ([0359d41](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0359d417097175b54d60d4205087d17bcc11130a))

## [v0.44.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.44.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.43.0...v0.44.0)

### Notes

- Release archives, SBOMs and signatures are now published to https://pkg.phpboyscout.uk/go-tool-base/<tag>/ and the release links and the Homebrew cask point there; GitLab's package registry no longer receives new releases.

- The project wizard always offers the Chat providers page; the AI defaults page (default provider and model) appears only with the `ai` feature selected.

- `docs ask` is now gated on the `ai` feature, as the feature's description always said; a tool with `docs` and without `ai` no longer offers `ask`. `doctor` on a tool without `ai` reports the chat providers it links as information rather than warning about `ai.provider`.

- `chat.providers` in the manifest (and `--chat-providers` on `generate project`) now wires the named go/chat provider modules into the binary whether or not the `ai` feature is enabled, so a tool that uses chat from its own code declares its providers without enabling `ai`. `--chat-providers` defaults to none; the `ai` feature with no list still links every provider. `gtb disable ai` no longer removes `cmd/<name>/chat.go`; it keeps the list and tells you `gtb unset chat.providers` drops it.

- `regenerate project` now drops the legacy `tool` lines whatever path or major an older scaffold recorded them at (`cmd/gtb` as well as `cli/cmd/gtb`, golangci-lint v2 as well as v1), so a project scaffolded before the CLI moved to `cli/` no longer fails `go mod tidy` on a package that no longer exists.

- The generated `.gitignore` now ignores `pkg/cmd/root/assets/site` beside `assets/docs`; a project that added the line by hand can drop its edit on the next regenerate.

- A project scaffolded before forge features existed (its manifest names the forge only under `release_source.type`) now has that forge enabled by its first `regenerate project`, so `cmd/<name>/forge.go` links the adapter and `update` works without `gtb enable <forge>`. A project that carried `cmd/<name>/keychain.go` with no `keychain` entry in its manifest keeps the file: the first regenerate records `keychain: true` instead of removing it.

- A generated tool without the `ai` feature no longer carries an empty `cmd/<name>/chat.go`, and one hosted on no forge no longer carries an empty `forge.go`; the next `gtb regenerate project` removes them. Both are `DO NOT EDIT` files the generator owns, so nothing of yours is touched. `gtb enable ai` writes `chat.go` back, `gtb disable ai` removes it.

### Features

- **release**: publish archives to the release store, not the package registry ([d53ec32](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d53ec32e8b2a260214a0c0cbd04a1014e61ba804))
- **wizard**: the chat providers page is permanent, the AI defaults follow the feature ([071f215](https://gitlab.com/phpboyscout/go-tool-base/-/commit/071f215e6a113cd9744627ee39e0687120b6a9fe))
- **ai**: docs ask follows the ai feature, and doctor names links without judging them ([4b4cbd5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4b4cbd53da4d9925fb55ae5ae6b82dd55be36ee7))
- **generator**: chat providers are linked from the manifest whether or not ai is on ([eec3dba](https://gitlab.com/phpboyscout/go-tool-base/-/commit/eec3dbacf9749e10d0e09fedd971a35a007b89d2))

### Bug Fixes

- **generator**: the legacy tool directives are dropped at any path or major ([6776687](https://gitlab.com/phpboyscout/go-tool-base/-/commit/67766877433f662d6ef516fb6e4301a9930cc743))
- **generator**: the skeleton .gitignore covers the site go generate builds ([04518b7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/04518b70797d5a8d2cbe50ae273b5c020349f3b3))
- **generator**: a pre-0195 manifest gains its backend's forge, and a keychain file is recorded ([da0d9f9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/da0d9f9323f2eed28b7aebc9be8af30d3efccc01))
- **generator**: chat.go and forge.go exist only for a feature the tool uses ([294cb90](https://gitlab.com/phpboyscout/go-tool-base/-/commit/294cb90d7a20a1e64fd54cecaa2eb8b604971981))

## [v0.43.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.43.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.42.0...v0.43.0)

### Notes

- `init <forge>` now runs its credential wizard when the bundled `auth.env` default names a variable that is not set, instead of treating the default as configured.

- `gtb regenerate project` now runs golangci-lint without `--fix`, so it never rewrites a file it did not generate; `gtb generate project` still fixes what it emits. A lint blocked by another running golangci-lint is retried once and then reported as such, not as a verification failure.

- `version` no longer contacts the release source in CI (`--ci`, the `ci` config key, or `CI=true`); it says the live check was skipped. `version --check` still asks.

- A tool whose release source is Bitbucket now builds its release client from the shipped defaults and from the wizard's env-reference mode; the bundled `username.env` and `app_password.env` pointers are read by GTB and handed to the adapter, which no longer reports them as stale.

- `gtb generate command --parent <cmd>` on a hand-edited parent registers the child and keeps the edit, reporting the divergence instead of recording the edited file as generated.

- `gtb set release_source.backend` refuses a forge that contradicts `release_source.type`.

- `changelog` lists releases newest first, writes plain Markdown when its output is not a terminal, and its JSON carries `version`, `category` (by name), `scope` and `description`.

- A binary built from a commit rather than a tag no longer runs the self-update check or warns that it is out of date.

- `init ai` in literal or keychain mode now refuses a blank API key when there is none to keep, instead of reporting success and storing nothing.

- `config validate` no longer reports `azure.api.*` or `features.<id>.enabled` as unknown keys.

- A tool that links one chat provider needs no `ai.provider` even when that provider's module registers others; the default is chosen from the providers the tool declares.

- `gtb generate` and `gtb regenerate` exit 2 when they refuse an invocation (a missing or invalid input), as the reference documents; verification failures still exit 3.

- `gtb regenerate manifest` rebuilding a manifest from scratch now recovers the module path from `go.mod`, so a project not hosted on a forge no longer regenerates with an empty module path in its lint, release and mockery configuration.

- `gtb regenerate project` no longer empties the command table in `docs/reference/cli/index.md` or writes a stray `docs/commands/` tree on a Diátaxis project.

- `gtb regenerate project` now raises the project's `go-tool-base` requirement to the version of the gtb running it, so a project scaffolded by an older release upgrades with that one command and no `go get`.

- `init --accessible` on a piped stdin now runs the credential wizards as line prompts instead of skipping them for want of a terminal.

- A wizard run with `--accessible` on a piped stdin now receives every answer; only the first used to arrive.

- The gtb generator's wizards (`generate project`, `gtb wizard`, `generate command`, `generate add-flag`) now honour `--accessible` and `GTB_ACCESSIBLE=true`, running as line prompts that can be piped.

- A generated tool now embeds its documentation: `go generate ./...` fills `pkg/cmd/root/assets/docs` beside the changelog, so the `docs` command works in a release build. An existing project picks the directive up on its next `gtb regenerate project`.

- `gtb regenerate project` no longer overwrites, on its second run, a hand-edited command file it kept on the first; and a project with the external adapter attached keeps compiling after `generate command` and `regenerate project`.

- Wizards now render with a small margin from the terminal's edge instead of flush against it.

- The generate wizard's environment-variable-prefix page now defaults to the prefix derived from the project name (`my-app` gives `MY_APP`), with None and Other as the alternatives, instead of an empty field.

- Known issue: a tool whose release source is Bitbucket cannot build its release client from the shipped defaults, because the adapter reports the bundled `username.env` and `app_password.env` pointers as stale (go-tool-base #89). Export `BITBUCKET_USERNAME` and `BITBUCKET_APP_PASSWORD` under those names until the fix ships.

- The direct URL release channel offered by the wizard and `--release-channel direct` is withdrawn from this release. It was recorded but never rendered into the generated tool, and its intended shape (discovery and retrieval from a static location through a published manifest, independent of any forge) is being designed under go-tool-base #90. Self-update in this release requires a project hosted on a forge.

- A self-update check that fails (an unreachable release source, a credential that cannot be read) is now retried at the check interval rather than on every command.

- A forge credential that is configured but cannot be read (a malformed keychain reference, a locked keychain) now fails the update client's construction with the reason, where it used to build an unauthenticated client that the forge refused later.

- `gtb regenerate manifest` no longer drops `release_source.backend`; a manifest rebuilt from scratch derives it, so a generate, delete-manifest, regenerate round trip reproduces the manifest exactly.

- `gtb regenerate project` now brings a project scaffolded by an older gtb to a tidy `go.mod` on its own. It drops the `tool` directives for gtb, golangci-lint and mockery that scaffolds carried before they became installed binaries, and raises the forge and chat adapters, keychain and signing links it owns to at least the versions this gtb was built against, reporting each change. A module you added yourself is never touched. With the entry-point fix already in this release, a v0.42.0 project upgrades with `gtb regenerate project` and no hand edit.

- `gtb regenerate project` now rewrites `cmd/<name>/main.go`, `internal/version/version.go` and `pkg/cmd/root/generate.go` to the current skeleton on every run, as it already did the root command. A project scaffolded by v0.42.0 regenerates to a building entry point without a hand edit. These files carry no hash and never prompt; add a `.gtb/ignore` rule to keep a hand-edited one.

- The `mcp` feature is now a link, like `keychain`: a tool has the `mcp` command only when its `main` blank-imports `gitlab.com/phpboyscout/go-tool-base/pkg/mcp`, and a tool without the import ships without `go/mcp` and the MCP SDK. A generated project gets the import as `cmd/<name>/mcp.go` on its next `gtb regenerate project`; a hand-wired tool adds the one line. Until then the tool builds but has no `mcp` command. See the migration note "the mcp feature is a link".

- A generated project's go.mod is now edited in place rather than re-rendered: the generator seeds the direct require lines its imports imply at the versions gtb was built with, your own lines survive every regenerate, and a run without Go on PATH (or with --no-verify) keeps every requirement instead of leaving an empty require block. go mod tidy still runs where it can and owns the result.

- Generated cmd/<name>/chat.go and forge.go now declare their chat providers and forge adapters as link features, so doctor and init ai report the providers the author chose rather than every one the linked modules register. Run gtb regenerate project to pick the declarations up in an existing project.

- The feature core is now the `gitlab.com/phpboyscout/go/features` module (docs at https://features.go.phpboyscout.uk); `pkg/features` is removed and every symbol is in the module unchanged, so a consumer changes the import path and nothing else. Sentinel kinds are `features.<name>`.

- Dynamic feature flags have a seam: `features.Backend`, `features.Dynamic`, `Props.Flags`, and `pkg/setup/flags` with a config-store backend (`features.<id>.enabled`) and a controls registration. A feature opts in with `Dynamic: true` on its descriptor; built-ins are static. No vendor SDK ships; a vendor is an adapter module implementing `Backend`. See docs/how-to/dynamic-feature-flags.md.

- `templates.FeatureCatalogue` is `templates.Catalogue()` (rows are `props.FeatureDescriptor`, `ID` not `Cmd`). Import `gitlab.com/phpboyscout/go-tool-base/pkg/setup/keychain` rather than `go/credentials/keychain` to link the OS keychain: it also declares the `keychain` feature (`props.KindLink`) so doctor and the generator see it. `credentialposture.Register` contributes to the feature registry; `DeclaredFor`, `ReportFor`, `RegisterOn` and `RegisteredIn` are added. `GTB_FRAMEWORK_REPLACE=<dir>` makes a generated `go.mod` replace the framework with a working tree, for development. See docs/reference/migration/v0.x-features-as-a-value.md, phase 3.

- `gtb generate project` refuses an unknown `--help-type`, a Slack or Teams help type with no channel, and `--signing-key-id` without `--signing`.

- Correction to the `.goreleaser.yaml` `main:` fix above: an existing project applies it by editing the `main:` line to `./cmd/<name>` by hand. `gtb regenerate project` re-emits the file only where it is unmodified; a customised one (a `signs:`, `notarize:` or `uploads:` block) is a conflict, and `--overwrite allow` would replace those blocks with the skeleton's.

- `Tool.IsEnabled`/`IsDisabled` are removed; read `p.GetFeatures().Enabled(id)`. `props.New` is the construction path (the scaffolded root returns its error and `main` exits 2); `setup.InitialiserProvider` takes the run's `*pflag.FlagSet`; `setup.Chain` and the `setup.Get*` readers give way to the root's `Chainer` and `features.ContributionsOf`; `--skip-key` is the init command's own flag. Enabling a feature no import declares now fails construction. See docs/reference/migration/v0.x-features-as-a-value.md, phase 2.

- The generated `.goreleaser.yaml` now builds `./cmd/<name>` (the package) instead of `cmd/<name>/main.go` (one file), so released binaries link the keychain and signing backends the generated `cmd/<name>/*.go` files declare. An existing project picks the fix up on `gtb regenerate project` where its `.goreleaser.yaml` is unmodified, or by editing the `main:` line by hand.

- The feature registries no longer seal: `props.SealFeatures`, `props.ErrRegistrySealed`, `setup.SealRegistry`, `setup.Seal`, `setup.IsSealed` and `setup.ResetRegistryForTesting` are removed. Readers take an immutable snapshot, so a late registration is not seen rather than a panic; tests build `features.NewRegistry()` instead of resetting the process's. `props.FeatureID` and `props.FeatureKind` are now aliases of `features.ID` and `features.Kind`. See docs/reference/migration/v0.x-features-as-a-value.md.

- `Props.IO` carries an invocation's stdin, stdout and stderr with the process's as the default, and `--accessible` (or `GTB_ACCESSIBLE=true`) runs every wizard as line prompts. A wizard now refuses a stdin that is neither a terminal nor accessible instead of failing inside the form.

- `gtb wizard` runs the generation wizard again over an existing project, every page pre-filled from the manifest, and applies the answers with the same validation and sync as `gtb set`; `--dry-run` shows what would change. On a revisit the signing page also offers `require_signature`.

- A generated project's `go.mod` no longer carries `tool` lines for gtb, golangci-lint or mockery; the README says how to install the pinned gtb (`go install …@<version.gtb>`), and the justfile and CI already run golangci-lint and mockery as installed binaries. Existing projects lose the lines on their next regenerate, with the golangci-lint v1 pin and the dependency that made adding `chat-gemini` fail to tidy.

- `gtb generate project` and `gtb regenerate project` exit 3 when the files were written but `go mod tidy` or `golangci-lint` failed afterwards, naming the step; `--no-verify` skips verification and exits 0. Exit 2 remains the usage error.

- `gtb set <path> <value>`, `gtb unset <path>` and `gtb get <path>` change, clear and read a generated project's author settings by manifest path, with the same validation as the generate flags and the same sync as `regenerate`; editing the manifest by hand is no longer the documented way.

- `gtb enable`, `gtb disable`, `gtb enable signing` and `gtb attach` now leave the project tree in line with the manifest in one command; no `regenerate` is needed afterwards. `keychain` is toggleable (`gtb disable keychain` removes `cmd/<name>/keychain.go`), and a hand-deleted generated file comes back on the next regenerate: a durable override is a manifest field.

- The manifest now records the Go version (`version.go`), so `regenerate` no longer rewrites `go.mod` when the author's toolchain moves. `gtb generate project` gains flags for telemetry endpoints, bootstrap posture, config layers and update enforcement, and the wizard a Telemetry page. Every author setting has one manifest home, and a test holds the table and the code to each other.

- `init ai` offers only the providers the binary links. `doctor` gains a **Chat providers** check that names the module to import for an unlinked `ai.provider` or fallback member, and drops the old **API keys** count; the credential resolution check reports a chat credential only when its provider is linked.

- A tool that links exactly one chat provider needs no `ai.provider`: the framework uses the one it links. With several linked and none configured, the error names them.

- The `gtb generate project` wizard asks the AI decision on one page: which providers to link, which is the default (narrowed to what is ticked, and never chosen for you), and a model, with an endpoint page only for the providers that need one.

- `init ai` offers every provider the framework knows, skips the credential forms for a local CLI or Bedrock, and its `AI_PROVIDER` note now describes the variable as the fallback it is.

- The framework no longer defaults an unset AI provider to Claude (or `docs ask` to OpenAI). With no `ai.provider` in config and no `AI_PROVIDER`, constructing a chat client fails with a hint naming what to set. A generated tool ships its author's default; an end user runs `init ai`.

- `gtb generate project` records the author's default chat provider, model and endpoint in the manifest (`chat.default`) and ships them as the generated tool's embedded defaults beside `chat.go`. One linked provider is its own default; several require `--chat-default-provider`. An existing project that links several providers regenerates unchanged and warns until its author names one.

- The whole `ai:` section now reaches the chat client: `ai.model`, `ai.base_url`, `ai.api_version`, `ai.project` and `ai.location` configure the primary provider, so `openai-compatible`, `azure-openai`, `gemini-vertex` and `bedrock` are configurable from a file. Azure OpenAI has a credential root (`azure.api.*`). The fallback chain is built by go/chat, which keeps the primary's model and endpoint and lets every other member resolve its own.

- `init` and `doctor` now follow the tool's enabled features: a tool without a forge feature no longer offers `--skip-login`, and `doctor` reports only the credentials of features the tool enables.

- the generate wizard now refuses an invalid project name, env prefix or repository, and an empty chat provider list, at the field rather than after the last page.

- the `gtb generate project` wizard asks whether the project is hosted on a forge, then the forge details or a Go module path, and puts the release channel, update policy and check interval on one self-update page shown only when the update feature is selected.

- `gtb generate project` no longer accepts forge names in `--features`; the forge is chosen with `--forge-backend` (which replaces `--git-backend`, removed) and further forges for credentials with `--forge-credentials`. A default project now links its backend's adapter and can update itself. `doctor` reports a release source with no registered provider.

- tools with a forge feature enabled can check for updates again when no token is in the environment (every CI image); the update check reported the configuration as stale since go/forge v0.8.0 stopped reading `auth.env`.

- in the generate wizard, answering No to release signing after entering details on the signing page now wins; the details are discarded.

- a manifest with `chat.providers: []` now keeps that choice across regenerates instead of reverting to every provider; regenerate refuses a provider name no module registers.

- the generate wizard no longer blocks on the Git Host page when the default host is wanted; leave it empty. The env prefix is offered as a suggestion rather than pre-filled; press tab to accept it.

- `gtb regenerate project` now fails, writing nothing, when the manifest's signing block is invalid. It used to log an error, remove the generated signing wiring and exit 0.

- gtb v0.41.1, v0.41.2 and v0.42.0 shipped without their embedded documentation and changelog (`gtb docs` and `gtb changelog` failed). This release restores both; no action is needed beyond updating.

### Breaking Changes

- **features**: the feature core is the go/features module ([47f52e8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/47f52e84e245431cba38571f93c7b322fe254305))
- **generator,props,credentialposture**: the catalogue derives from the registry, keychain is a link kind, credentials are a slot ([66cbfaa](https://gitlab.com/phpboyscout/go-tool-base/-/commit/66cbfaa569b77863975cb9dd47b255bc7602f98d))
- **props,setup,root**: the root owns its feature set, middleware chain and flag state; props.New is the construction path ([4a2dfde](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4a2dfded3cdcd66a9523d9c954fc5e3c434416e0))
- **features**: the feature registries snapshot instead of sealing, and tests build their own ([2e26247](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2e2624751bacc70ba55ca3398742737088314715))
- **utils**: utils.IsInteractive and pkg/utils are removed; the gtb CLI asks its Props ([6b3b759](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6b3b759d8e7b7810c3093ea18a307d6c8d9eb99e))
- **setup**: the dependency-substitution options give way to props.Tool fields ([55c6397](https://gitlab.com/phpboyscout/go-tool-base/-/commit/55c6397ec81858174ace08a86209ca82053fd9b3))

### Features

- **generator**: the wizard asks the MCP mode, and a revisit asks the surface ([d0b49fd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d0b49fdcec2d3455e0ba8d0d9ac68ce1996dcd10))
- **generator**: framework links share one artefact convention, and mcp is the second ([1481343](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1481343e9a58c80d794557527a2ca21f5e59b9dc))
- **mcp**: pkg/mcp is the link that declares the feature and contributes the command ([3a702ed](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3a702ed1dfd6baa52713d2109c1ac1224d5c55fb))
- **setup**: a root-command contribution slot ([824e0e3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/824e0e39e603e5d46758a53034b0e8e27b23d626))
- **setup**: a protocol-stdout marker, and the consent guard reads it ([da83354](https://gitlab.com/phpboyscout/go-tool-base/-/commit/da83354e5da42cb1233c3d854411aeb9fb3bb4bf))
- **props**: the root's log level is Props.LogLevel ([e17dc19](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e17dc194a88ff81cabbc95855ecd066d16e19320))
- **mcp**: the mcp command is served by go/mcp, and ophis goes ([5c2d886](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5c2d886419de75d3145e8d98cc7eef3985494ff5))
- **generator**: properties.mcp.mode is recorded and rendered into the generated root ([f02b3f9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f02b3f9cda78ffb12e264a6bd2bf90a51e80a534))
- **setup**: a pure command group stays recognisable after the chain wraps it ([d12082b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d12082ba125c489f2d5bf809507307fe38252bda))
- **props**: a tool declares its MCP publication mode ([273a000](https://gitlab.com/phpboyscout/go-tool-base/-/commit/273a00075d61cbb43124233787f956d9bb3ed1c4))
- **generator**: gtb annotate records a command's MCP hints in the manifest and its cmd.go ([13aaf4c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/13aaf4c9211f8643f487f2725ade84d2f44d3c89))
- **setup**: a command declares its MCP tool annotations, and every built-in declares its own ([3d13f9e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3d13f9e19d2cdadd8380b8d71514aaed821770e2))
- **generator**: verification declines with a reason when Go or golangci-lint is not on PATH ([3e2e4a7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e2e4a7320c3a32817705e16dde55359070db9c1))
- **generator**: the scaffold's go.mod is seeded in place, and tidy stays the owner ([00e8688](https://gitlab.com/phpboyscout/go-tool-base/-/commit/00e8688b3ac2328c4971e7a9149a36f4ada5b91d))
- **generator**: the gomod package seeds a go.mod with the requirements the generator implies ([dcd20c1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dcd20c1a9b26c608caaed6ec9de70b7a734fd5df))
- **generator,props,chat,forge**: generated adapter links are declared link features ([a6ddc40](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a6ddc40d6938eaa8d449ef0e3775e10bad968b4d))
- **features,setup**: the dynamic-flag seam, with the config store as the first backend ([9c3a788](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9c3a788f7933c8bfac3255dbdb5306cc7273b19a))
- **props,setup**: Props carries the invocation's streams, and one helper runs every form on them ([01a01a3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/01a01a3f5a43b0fe53e1a8d8437e0c8ef8bfc875))
- **generator**: gtb wizard runs the generation wizard over an existing project ([0f05dc5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f05dc51dedc912e2bf7b36e7cbb2bdadeb4478d))
- **generator**: the generated go.mod names no gtb, golangci-lint or mockery tool line ([868c905](https://gitlab.com/phpboyscout/go-tool-base/-/commit/868c9055b333c5f9b64dfa51c65e73e8548a3519))
- **generator**: generate and regenerate exit 3 when the files they wrote could not be verified ([2b63595](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2b6359579b3bf212f8465c0875f3c64380a8a8f4))
- **generator**: gtb set, unset and get change an author setting after generation ([f4950b9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f4950b940588e599db2be2fc41b97e39f449d93e))
- **generator**: one sync runs after every manifest write, and the keychain follows the manifest ([5a7a01a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5a7a01a2032827a65004c3b7148a6107a77d8f3d))
- **generator**: the manifest owns every author setting, and a table proves it ([2b16db4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2b16db461f34396154ca11b58d2009c39db91381))
- **props**: BoolPtr for the tri-state author baselines a generated root sets ([a44d6b6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a44d6b6b265b9853c4e652335561dd507d06802d))
- **setup,doctor**: init ai offers only the linked providers, and doctor checks them ([cf47e4e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cf47e4e5093b963fa39bdd96fb0d58d84ea6e264))
- **chat**: a tool that links one provider needs no ai.provider, and the registry miss is a sentinel ([70d6d5c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/70d6d5c8c676dbe97212c6a0ab41a0ce1a4d1582))
- **generator**: the wizard asks the AI decision on one page, with endpoint pages where a provider needs one ([4946a50](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4946a509ac2ac620214c64292b5625a56f699fa0))
- **setup**: init ai offers every known provider and asks for a key only where one exists ([702fd17](https://gitlab.com/phpboyscout/go-tool-base/-/commit/702fd17d23ba76264da40236874ec22c59ff6c9d))
- **chat**: one display and one credential-key table, and no vendor as the default ([87c1d1e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/87c1d1e8f16cfd266f44781ecfee2d91f3cfca2c))
- **generator**: the manifest records the author's chat default, and the tool ships it ([4e248fb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4e248fb404e80f4c3aaca26bbdf09ce9ca1397f9))
- **chat**: the whole ai section reaches the client, and the fallback chain is the module's ([4190c6b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4190c6b5e7f05211282a58bd123835457f45aa74))
- **generator**: the wizard asks three separable questions, each on its own page ([fb78761](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fb7876183f45733ce81bb884809e28a3ee2d1c00))
- **generator**: the forge backend implies the forge, and a default project can update itself ([9597276](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9597276d90b6b91a8ed7c492022c31c81eca1d8f))

### Bug Fixes

- **cmd**: man is listed once enabled, and a broken keychain reference has a kind ([674de73](https://gitlab.com/phpboyscout/go-tool-base/-/commit/674de7394c2dae98c59ca899ac2eb6ed8d4a1b9e))
- **config**: list masks declared literals, not the pointers and settings beside them ([05daf34](https://gitlab.com/phpboyscout/go-tool-base/-/commit/05daf343a020569e983fbc3c58d5a3c0853f47b6))
- **telemetry**: status honours --output json ([9395083](https://gitlab.com/phpboyscout/go-tool-base/-/commit/93950831bd3c7087b351a220c147d3522d6288b0))
- **setup**: the resolver-configured line logs at debug, not on every invocation ([63e77ef](https://gitlab.com/phpboyscout/go-tool-base/-/commit/63e77ef4c50481314a2e69c73a489ade0b7a76d3))
- **doctor**: runs without a config file and reports the first-run state as skips ([130e7dd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/130e7dd30f339920e7b245ce000f4247d4c27d3f))
- **setup/forge**: an env reference counts as configured only when it resolves ([14a3ddf](https://gitlab.com/phpboyscout/go-tool-base/-/commit/14a3ddf9a3be1669df5b1d3e4c1f769484a0d89a))
- **generator**: removing a parent's last child reshapes it back to a leaf ([803a8d8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/803a8d8b79fdcb0d8bf3e13620d199f7cdd387ba))
- **generator**: regenerate lints without --fix, and a lint lock earns one retry ([999d046](https://gitlab.com/phpboyscout/go-tool-base/-/commit/999d046b3f1a718f8cc140bdbb261c5552829489))
- **generator**: a plain-HTTP telemetry endpoint is accepted and warned about ([fd03ba4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fd03ba4ce59a8a6dd570158eb9d36c7f16bdacc4))
- **version**: no live release lookup in CI ([08084b0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/08084b0a709d4d2ed5c0ac8c8502a68ee76d50c5))
- **generator**: set refuses to rename the project ([4edc30e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4edc30e5a83a90a60ae2e7cdfd485f1dce41a9f9))
- **root,docs**: an unknown command gets the usage hint and exit code, and two log and help niggles ([68744cb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/68744cbe9ef74445bbb8a16589a7152b564f31a9))
- **generator**: the seed writes the framework version without build metadata ([28c5146](https://gitlab.com/phpboyscout/go-tool-base/-/commit/28c5146a393823ceb781f4be856fab4da28e83bc))
- **generator,setup**: three niggles from the manual round ([a3f6f08](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a3f6f089ba592c154b6614f631eeb8ccf06981da))
- **generator**: set refuses the withdrawn direct channel's keys ([7b88ce7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7b88ce7385aa53a0c679869c952c13ebf6f89dc6))
- **generator**: an integer default renders as one conversion, not int(int64(n)) ([0ffe660](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0ffe66088051b2fc7fbaaff54b1a4dcccda74a0e))
- **vcs,setup**: Bitbucket's two halves reach the factory through GTB's chain ([536e9d3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/536e9d33164f20b067fa58a28c1db62c68ffcce8))
- **generator**: a child added under a hand-edited parent leaves the parent's hash and edit alone ([b1b55bc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b1b55bc3ac11ce1cf4bb1ea17a60ddd84ef8f37c))
- **generator**: a backend that contradicts the release type is refused ([1ab48ad](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1ab48ad3126f292dff58fba1ff1ad166bb37633c))
- **changelog**: newest release first, plain Markdown on a pipe, named fields in JSON ([d1e62ec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1e62ec7daa8f1ca4a1bcc385a550107337c06ad))
- **version**: a Go pseudo-version is a development build ([277f2f0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/277f2f0328f9d988a63e9b66d2f831b08165bbb6))
- **setup/ai**: a blank key with none to keep is refused, not saved as success ([2e179f2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2e179f2e70cb268bf68d560e5fe25b2179a6d4ed))
- **config**: validate derives the framework's sections from what the tool declares ([dcd4fb1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dcd4fb1f557178b1a82f533ccfea7daeb9646189))
- **chat**: the default provider is chosen from the providers the tool declares ([db8346f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/db8346fafac4ccdf18580e1b11adc7deef7b9be2))
- **generate**: a refused invocation exits 2, as the reference says ([c793aae](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c793aae037d8727cb3d0515d71628ef1243c6fa5))
- **generator**: a from-scratch manifest recovers the module path from go.mod ([b934cd9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b934cd901494247974d5dd04d24ea8b9cedf6088))
- **generator**: regenerate keeps the Diátaxis command table and writes no legacy docs tree ([1194ef8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1194ef845e7f67461891ed339a9531713a306333))
- **generator**: the seed raises the framework's own require line to the running gtb ([947eeb1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/947eeb1f4cbde0f16b7e3ae6607030a6c4b7c6da))
- **setup,cmd**: one prompt rule everywhere: a terminal, or accessible on any stdin ([1d7e223](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1d7e223f1a57a7792b3df75434867dc6b8b0b070))
- **setup**: an accessible form on a pipe receives every answer, not only the first ([37d3501](https://gitlab.com/phpboyscout/go-tool-base/-/commit/37d35017e8c86119517b19e945aa08859467a99e))
- **generate**: the generator's wizards honour --accessible and run on the invocation's streams ([c1fc2b8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c1fc2b8ce644c818720034448758f7c0fb663502))
- **generator**: a generated tool embeds its documentation ([bd9486d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd9486da399a2b09377df96bdeb718f45f982eb3))
- **generate**: the module page accepts empty as the project name, so it never traps a change of mind ([13d9b81](https://gitlab.com/phpboyscout/go-tool-base/-/commit/13d9b816184dcd64e144482844e24e57f9f54573))
- **generator**: a kept hand edit on a parent command survives the next regenerate, and a command joins an adapter root inside its literal ([09ecd32](https://gitlab.com/phpboyscout/go-tool-base/-/commit/09ecd3234e79e5c2e41afd9c3751edc6c4fd0ba4))
- **setup,cmd**: every wizard renders set in from the terminal's edge ([5bf19ef](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5bf19ef10d001f3a16b68f94379924a1fd07f783))
- **generate**: the release-channel row names the chosen forge and says what the channel is ([94cf48c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/94cf48c734613c15e1c5d97f22cc15914c5cd7f0))
- **generate**: the env-prefix page is a select with the derived name as its default ([3d162d0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3d162d0c7a4c71afd3fb579151d3e50b1933fb75))
- **generate**: withdraw the direct release channel until its design lands ([f5803e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f5803e65130723f12d4d0b24c21bb45aa7a9a257))
- **root**: a failed update check is stamped, so it retries at the interval ([1db0d6b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1db0d6b5e96922718ad56d102317b55514fe4f85))
- **vcs,setup**: hand the forge factory GTB's credential chain through forge.WithCredential ([e550a46](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e550a46d8e3d2360faa3927d4a098841157eef4f))
- **generator**: regenerate manifest keeps release_source.backend and derives it from scratch ([fbda8db](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fbda8dbc24a85091fd26abafd51304292b0fe68f))
- **generator**: the seed drops the pre-phase-4 tool directives and keeps owned adapters in lockstep ([9a5be69](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9a5be69bde8e9b6226935377f4be5a8db17a87f0))
- **generator**: a pre-0200 manifest's go.mod hash is dropped, not refreshed ([c885bfa](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c885bfaee0a51e5bce38d6177eaf56e3c33f4a1e))
- **generator**: regenerate brings the entry point, version package and generate directives to the current skeleton ([2a791f2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2a791f22dee7c9db9a304afaafaf5b97fc9c745f))
- **deps**: every module to its latest release ([97f8ed9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/97f8ed98cb833de7a28f14341cbeae7cb3e4b10d))
- **generator**: a sealed root command is not rewritten, and the run reports what it did ([16f88da](https://gitlab.com/phpboyscout/go-tool-base/-/commit/16f88daa861ee280898df608706bfc9de2ebd746))
- **generator**: the agentless docs flag table is read from the command's source, shorthands included ([8c33e61](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8c33e61c14a6f434445472ba6a100bc576dbde39))
- **generator**: regenerate consults a chat provider only when --update-docs asks, and never under CI ([d5543be](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d5543be8e38decef8c23a4e021056f3d0701c721))
- **generator**: a command's main.go imports only what it uses, and CI compiles and lints a scaffold ([a886dd3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a886dd3dba23df5616500b046f4d389d9d2ac0bd))
- **docs,setup,props**: the missing-assets hint and key note say what is true, and the reference facts match the code ([944cc37](https://gitlab.com/phpboyscout/go-tool-base/-/commit/944cc37e5f9b330072e92e96e79baa230302b2f6))
- **chat,setup**: the ai link test no longer registers a provider the wizard tests then count ([4b013e7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4b013e78afe01484175c2e18ae6f03d8c73ea8ee))
- **generator**: the provenance file is written beside the manifest it records ([8d79af0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8d79af09cff5e5fee8abc345b49ece412235d51f))
- **generator**: closed-set flags are refused outside their set, and a flag with no effect is refused rather than dropped ([9f71b7c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9f71b7cbe8651646f57f29a71dcdcf8c2a7d3239))
- **generator**: the generated .goreleaser.yaml builds the main package, not main.go ([6c3c17e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6c3c17ef81c86cc844b9aca34ab4dc71d52d10da))
- **generator**: the staged regenerate commit rolls back when it fails part-way ([d755770](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d755770f62ad3f8e81f5200c61b858c5ff01fdd4))
- **init,doctor**: a narrow tool advertises only the flags and credentials of its enabled features ([7cb3df1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7cb3df1f8a6e6760a2a201b3848d5afe300adaf7))
- **generator**: the wizard refuses at the field what the generator refuses afterwards ([b0f3efd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b0f3efd81dfa41216abb450ab9f2b31c0741dae0))
- **generator**: the forge backend, module path and release channel are fields the manifest records ([bd3e833](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd3e833d27eb38281b5d9f849022473755109dfe))
- **generator**: one flag-type table behind every site that renders a flag ([13caf07](https://gitlab.com/phpboyscout/go-tool-base/-/commit/13caf073dcd55fe4f495778589d127354d056580))
- **vcs**: hand provider factories a config that resolves GTB's credential instead of the keys it dereferences ([9dc1580](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9dc1580711e90be2b7c809c9107686b7e1e5af5b))
- **generator**: a page hidden at the end of the wizard contributes no answers ([ae9125a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ae9125a0ba4bc436f460ac8cd146e3ea9eec6cb3))
- **generator**: keep an explicit empty provider list, and refuse unknown providers at regenerate ([c1c8502](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c1c85022190a7ef6e41a799c5fbb41fb434d16e1))
- **generator**: size every wizard multi-select to show all its options on first paint ([08070fb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/08070fbd4526f0c377082b89f8be672a62828ae4))
- **generator**: persist telemetry endpoints in the manifest so regenerate keeps them ([7137183](https://gitlab.com/phpboyscout/go-tool-base/-/commit/71371835c0474b4e14923b142620c3f86f9fbbd0))
- **generator**: the wizard ticks the current selection, not the defaults plus it ([1c2e206](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1c2e206685fde672742e039fa8676ceb293553d3))
- **generator**: the wizard offers the derived host and env prefix instead of seeding values huh cannot show ([48dbc48](https://gitlab.com/phpboyscout/go-tool-base/-/commit/48dbc48c5de777c249f6b6cb3bad881e65166dc0))
- **generator**: refuse to regenerate on an invalid signing block instead of dropping enforcement ([a0b35ad](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a0b35ad474632056ff54b3d252dc8a29d2df97e7))
- **release**: generate the gtb CLI's embedded docs and changelog where the build can find them ([22e0c45](https://gitlab.com/phpboyscout/go-tool-base/-/commit/22e0c4556332905285a95db2462c1c4a006951e4))
- **version**: a +dirty build of the latest release is a development build, and is not behind it ([f3e7392](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f3e739254ddbd615748a7640f2e8b209abde003f))
- **props**: serve .xml assets verbatim, and build the one stray sentinel with NewSentinel ([bfb0388](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bfb038849a919f90d7bda6fe86c4dc16027976a2))

### Other

- **config,credentialposture,chat**: declare the remaining config keys once ([2a8468e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2a8468e66a30afc9c103b547b8a83c3bd816590f))
- **setup,cmd**: nothing in pkg/ names the process's streams ([8ec4349](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8ec4349aae55944f83d021e3d9d7be68f6df07c1))
- **setup/forge**: the device-code prompt runs through RunForm on Props.IO ([45a3380](https://gitlab.com/phpboyscout/go-tool-base/-/commit/45a338076c1f1240e8c49538e865fe945c4a909a))
- **cmd/root**: the update and consent prompts run through RunForm on Props.IO ([be00d78](https://gitlab.com/phpboyscout/go-tool-base/-/commit/be00d7840bb1bc7c8b26bb72fb99c76e5f7e325a))
- **setup/telemetry**: the consent prompt runs through RunForm, and its tests answer it ([afcfd73](https://gitlab.com/phpboyscout/go-tool-base/-/commit/afcfd734235c2374aade6af4cffd2115ebe59280))
- **setup/forge**: the SSH stage is one real form, and its tests drive it ([d5f666e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d5f666ed652954060d6d26c6fb1f0c52623df467))
- **setup/forge**: the dual-credential wizard is one real form, and its tests drive it ([14f480a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/14f480a9666c36254f37a2b8c23350d454960dbb))
- **setup/forge**: the single-token wizard is one real form, and its tests drive it ([d28981d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d28981d6f36b5dd610d2c4f18a0d5861224b6fd7))
- **setup/ai**: the ai wizard is one real form, and its tests drive it ([ea3fb37](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ea3fb3769a8f83435c3ddf52f3b294c16bebd105))
- sweep the parameters nobody read, and let revive keep it that way ([35fe36a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/35fe36a07510f717cca84363e4fc12c48ff2d83a))
- **transport**: share the config-selection plumbing between the http and grpc adapters ([73f5df2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/73f5df216c926b46caf8b1a450186f120b850c7d))
- **props**: Version and Assets are the concrete types their one implementation always was ([cbb200a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cbb200afdb6e90264d9af699f52a706ef3859b60))
- **setup**: resolve the update trust settings from config.Reader, not two ad hoc interfaces ([57471de](https://gitlab.com/phpboyscout/go-tool-base/-/commit/57471de8a281ec1ffbc53459ddc356a127407257))
- **generator**: type the overwrite mode, and validate the help type in the manifest ([49ccb65](https://gitlab.com/phpboyscout/go-tool-base/-/commit/49ccb657383e7759ba78d54c71e523b60c5b72ee))
- **config**: declare the update, telemetry and ai config keys once ([5cbbc1a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5cbbc1acee695366260bfbe28fe6cd164339e033))
- **pkg**: remove exports nothing calls and fix three comments left behind by the moves ([93f7be9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/93f7be94e4e0d13931e6fd10a338fd3b0d472b8b))

## [v0.42.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.42.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.41.2...v0.42.0)

### Features

- **generator**: explain each wizard option, and offer every chat provider a module registers ([7fd9df6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7fd9df6a50590dae68123b299e9406da3f5da560))
- **generator**: emit a tool's chat providers and forge adapters from its manifest ([d571684](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d57168441a9bd045501bcb20346a2d9e77aea153))

### Bug Fixes

- **cli**: build the generator against framework v0.41.0 ([2e1cbc2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2e1cbc24994055eaae6964640d92bac3408b2121))
- **generator**: write the chat block into a new project's manifest ([612d686](https://gitlab.com/phpboyscout/go-tool-base/-/commit/612d686379da63b075bded640c8b6e47e7f83703))

## [v0.41.2](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.41.2)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.41.1...v0.41.2)

### Bug Fixes

- **release**: publish the assets where colophon looks, SBOMs included ([a54a314](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a54a31480a01cd0787cc84bde99ab5cc63e64c39))

## [v0.41.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.41.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.41.0...v0.41.1)

### Bug Fixes

- **release**: give the cask a download URL, and fan out on root tags only ([2e77b2d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2e77b2ddbae9e091d9f971c2fda9519f5b6a09b6))

## [v0.41.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.41.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.40.0...v0.41.0)

### Notes

- The framework no longer registers chat providers or forge adapters. A tool that builds its own main must blank-import the modules it uses (chat-anthropic, forge-github, and so on); gtb-generated tools get them from the manifest. The gtb CLI is a nested module: install with go install gitlab.com/phpboyscout/go-tool-base/cli/cmd/gtb@latest. See docs/reference/migration/v0.x-adapters-registered-by-main.md.

### Features

- **cli**: move the gtb CLI to a nested module and stop registering adapters in pkg ([369844e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/369844e98b0e6553369b70ba5b95be4a72fb6ebb))
- **setup**: report a forge feature whose adapter is not linked ([29ede15](https://gitlab.com/phpboyscout/go-tool-base/-/commit/29ede15c57845b0dc9b23b921f435e8f6aff05f8))
- **setup**: say which refusal a forge returned ([87a7e68](https://gitlab.com/phpboyscout/go-tool-base/-/commit/87a7e68e38b802449a8deb5f7c112e7259563c16))

### Bug Fixes

- **release**: sign with the public key at its moved path, and keep generated-tool paths in the docs ([c4adc5a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c4adc5a0d943f813d6fcd135a300b7b5ca716a88))
- **deps**: follow the controls and chat contracts the toolkit round brought ([b2fc134](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b2fc134f904f78d98fcc63b0518b5aec470f2726))
- **deps**: update go modules ([bc11031](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bc11031847e8fcefcc0520c32b03567b975b86e9))
- **deps**: update module google.golang.org/grpc to v1.83.2 [security] ([73678a9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/73678a93b112b3bac281527d5da5c2b1c21388bc))
- **deps**: update module golang.org/x/crypto to v0.56.0 [security] ([8928b22](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8928b2249abca4893b761b0a8ddc4f859f5388bf))
- **deps**: update module go.opentelemetry.io/contrib/bridges/otelslog to v0.20.1 ([c8bd5bd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c8bd5bd38f420cfffdddead2b9c3c12897838fd2))
- **deps**: update opentelemetry-go monorepo ([eeeb5e5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/eeeb5e51915b99f3addfa7bb80c6daa955a26f28))
- **deps**: take the forge family to the current round ([29f61ac](https://gitlab.com/phpboyscout/go-tool-base/-/commit/29f61ac2eddb30a556d7fe6e38afe6da9a07d10d))

### Performance Improvements

- **ci**: read the coverage profile go-test already produced ([551488c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/551488cfa5b1ab07d72913fd7ff381f0298c583f))
- **generator**: let a generation skip the golangci-lint pass ([15734d1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/15734d14ef1883ed6e831df878b0fe3712b1621a))

## [v0.40.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.40.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.39.1...v0.40.0)

### Features

- **vcs**: address a release source by forge endpoint ([7f0c036](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7f0c03636b7f4e604986528936c76354d2d52d66))

## [v0.39.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.39.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.39.0...v0.39.1)

### Bug Fixes

- **deps**: take the signing modules to the named-instance releases ([508a8e1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/508a8e1cd1937a3ae2589ac5d0b174a9b3b08dd1))
- **deps**: take moby/go-archive to v0.3.0 for GHSA-hfg8-hc9c-6c3h ([b42456f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b42456f850d38af8f96fa1d69494556fb1465316))
- **cmd**: drop the local group wiring for keys, now upstream carries it ([97d205b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/97d205b8f31168d534e14bd06c60aa3295f84881))
- **setup**: take the unknown-verb wording from errorhandling ([50a6de4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/50a6de4d9c0f5c850fc4dd10e7efac4208296ca2))
- **generator**: state a command's positional arguments in its usage line ([5fb23a3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5fb23a360bde72134376779f1f61298462641717))
- **cmd**: inject generate and regenerate's persistent flags ([2ab8559](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2ab8559f643faba25cccd32cbc0cb69811a76ad7))

## [v0.39.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.39.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.38.0...v0.39.0)

### Features

- **setup**: add GroupRunE, the behaviour of a pure command group ([c600671](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c600671e8abed95b93705cbf3271041b21b8b841))
- adopt the chat family at chat v0.10.1 and adapters v0.9.1 ([3e8130f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e8130f0ebd880da0a71deae0e3633b647091dd6))

### Bug Fixes

- **cmd**: wire the group default into gtb's own command groups ([6211f2c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6211f2c4fc784eb34299c827f5077281e875d51e))
- **generator**: say so when a regeneration changes what a command does ([9ff7af2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9ff7af2d2e0d289ad667b37ad2823b7d86d00f22))
- **generator**: emit the framework default for a group with no run logic ([2b90739](https://gitlab.com/phpboyscout/go-tool-base/-/commit/2b907399f3c8d644baad35ba17d5fe0a01a077d1))
- **generator**: classify a command group that has no run logic of its own ([d0f9f58](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d0f9f586c6dd8ffdac7c231d09af48a8315d5390))
- **deps**: update module gitlab.com/phpboyscout/go/config to v0.17.0 ([5aec217](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5aec217f0ad18697cc4cc2bf47c41766c09874b2))
- **deps**: update go modules ([a1ef6a9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a1ef6a93a4f23fad6216d00b12974145fca13372))
- **deps**: track the image pinned as a component input, and bump it ([aa39cd8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/aa39cd81838e5cf6d5f724bba0795bbb4dfd44a0))

## [v0.38.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.38.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.37.1...v0.38.0)

### Features

- **config**: finish a credential migration properly ([f87f70c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f87f70c73c47073f391cc1cb21ef631e87008984))
- **doctor**: let health checks decide the exit code ([a2f9114](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a2f91145d3184c6524011071e83e021a9805e29e))
- **credentials**: refuse a plaintext fallback when a keychain regresses ([55dba9d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/55dba9da099d416c1db5bf71b001d0123c410391))
- **credentials**: choose the default storage mode from the environment ([db9fc1a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/db9fc1a9e1488c432d43e087f94e6055e86f54ae))
- **doctor**: read the credential inventory from declarations, not a list ([1d5095c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1d5095cde7caf4142c787e5518606072cf328e6e))
- **credentialposture**: report which source supplies each credential ([577496b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/577496be2500d4b879f87af1558d5272301ac460))

### Bug Fixes

- **deps**: take golang.org/x/mod to v0.40.0 ([ada049d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ada049d8cbc90c6243abef0696faaee42ba0b360))
- **ci**: bump the cicd components to v0.36.0 for Go 1.26.6 ([e6833b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e6833b250387ddf68b2980befdc90e95a0a8f4ae))
- **generator**: give golangci-lint a cache scoped to the linted directory ([d75e0a7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d75e0a72b235b5e661ee7c7ca5f6edf18882e145))
- **generator**: do not call a Run stub a seal prevents from existing ([5253e59](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5253e592cb43fc829ce3da9d44bc8bd1a8d0aa43))
- **doctor**: only a gating warning fails a run ([c0c35b4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c0c35b4ef3c13c80a16b30906f1254f526f36b04))
- **credentials**: exclude CI from the interactive storage-mode default ([e28a7c2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e28a7c28a887ba6090f232cb13b61b63b780c801))

## [v0.37.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.37.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.37.0...v0.37.1)

### Bug Fixes

- **generator**: call the Run stub a command group is given ([f3ef266](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f3ef266237bd554ea917bfd3a01aa1c1ba50f120))
- **deps**: update go modules ([b367af1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b367af1de65aabd8046bb6de6d6bedd83ed0fc8b))
- **deps**: update config to v0.14.0 ([5ce9020](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5ce9020df5c0c1e2f1849f486b4cf7a4c671851c))
- **generator**: stop a sealed rule being ignored when creating main.go ([1e455da](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1e455dade96f1274c10be7220882184444444120))
- **generator**: reconcile the manifest rebuild instead of replacing it ([8c914b0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8c914b0436393c6d33b2caba80379932bc73432d))
- **generator**: record command file hashes after post-processing ([3577ed2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3577ed2be360191619dbb8ffb95febed916ba1e3))
- **deps**: update go modules ([e7143c4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e7143c47a06d3656b8260ba593bced72bf00211b))

## [v0.37.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.37.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.36.1...v0.37.0)

### Features

- **generator**: split regeneration from wiring in .gtb/ignore, and add sealed rules ([fd0d7a3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fd0d7a31778702c0b215a43f11bc95175cf2b02a))
- **ci**: announce releases to Discord ([89d4d8c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/89d4d8c6e54edde78e995dc0a5a4e34d8dabee47))

### Bug Fixes

- **deps**: update forge-gitlab to v0.8.0, pairing it with forge core v0.11.0 ([41ccf06](https://gitlab.com/phpboyscout/go-tool-base/-/commit/41ccf0669499dbdd778dea34cfd54f3fed23e501))
- **deps**: update forge-github to v0.8.1, dropping the duplicated go-github major ([dff2590](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dff25905c56056498a39beba92e3bd98a31e6d3c))
- **deps**: update module github.com/testcontainers/testcontainers-go to v0.44.0 ([175f918](https://gitlab.com/phpboyscout/go-tool-base/-/commit/175f91851164ab19747bd70811b4b1815810d077))
- **deps**: bump the otel core and contrib families together ([7174bfe](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7174bfe294929f5f0c134d56192db625d12abc29))
- **deps**: update module github.com/google/go-github/v89 to v90 ([576776f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/576776f1ddd2e1ef83e13ba06da09343d911e2c3))
- **deps**: update module github.com/grpc-ecosystem/grpc-gateway/v2 to v2.30.0 ([517158b](https://gitlab.com/phpboyscout/go-tool-base/-/commit/517158b9a6ab4b67800970eea7a876bab1fcd522))
- **deps**: update go modules ([d7c2e17](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d7c2e173310350f0f5282770ab6f7d370b887ae6))
- **generator**: record the commands index hash when it is rewritten ([821ad81](https://gitlab.com/phpboyscout/go-tool-base/-/commit/821ad8125f696593b718a7f5d221f7cef94157ef))
- **generator**: honour .gtb/ignore in docs writes and keep a kept file's hash ([43341de](https://gitlab.com/phpboyscout/go-tool-base/-/commit/43341def92272842a89ac57508f9566b4ccda0a6))
- **generator**: complete regeneration on a project with hand-modified files ([e9c0284](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e9c02841be93f9752c1d12a43cc7e03e694e6014))
- **deps**: update the forge family to forge v0.10.0 ([4a70c21](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4a70c21763ca88d93b981c3c8baa34f46707c84c))
- **deps**: update go modules ([07d5a5e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/07d5a5e16d695e9f91b4cc49d5b7d462f7164151))
- **deps**: update go modules ([dda8084](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda808431dbd470978f58a2bca814f8e38a3b628))
- **deps**: update go modules ([9f90479](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9f90479e0110ea8f13809dbc7aa486f0de2297bf))

## [v0.36.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.36.1)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.36.0...v0.36.1)

### Bug Fixes

- **deps**: update go modules ([8f65a46](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8f65a4642def2e4203d191e8cbc347e0da4761a3))

## [v0.36.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.36.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.35.0...v0.36.0)

### Features

- **logger**: present an error's hints where a person can read them ([ef46e81](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ef46e81d856c37d2ed3ff3e18f15eb2c80e1ed08))
- **errors**: adopt go/errors and errorhandling v0.2.0 ([ac93b15](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ac93b1568eb01047ddaca5b7e7a5a40085a2f8b5))
- **doctor**: report whether a forge credential resolves, and from which rung ([506e62d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/506e62d958f36f37873e0a5ef59e2fdec752e388))
- **forge**: add Codeberg as a first-class forge with its own credentials ([c9efc47](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c9efc470dcc0f2c4426a0736e953bf25db445e79))
- **generator**: declare a project's config layer set in the manifest ([8300a5d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8300a5d3d701ffdb977ca6e27cf21de1497ce92d))
- **props**: let a tool declare which config layers it wires ([b1ccad7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b1ccad748f4879d0bdf8462f84b0f23353a82ac9))
- **vcs**: own forge credential precedence in GTB's config stack ([a00a9df](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a00a9df2800f29e87ef172eb1d0728262ae0ec47))
- **forge**: offer SSH keys to every forge that can accept them ([111dd9a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/111dd9ae13a3141126fa292b8d11991d7e760267))
- **generator**: make forge features scaffoldable ([a92428f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a92428ff6773a620be9cef7391109fdd138ca7de))
- **setup**: add GitLab and Gitea forge profiles with per-forge config bundles ([4cebb19](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4cebb1938a88c0fc0130d687759f807f4b2a3000))
- **props**: complete the feature descriptor and scope the catalogue guard ([c688fc4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c688fc4bd0fea96921011c08eb2c833b6ee99537))
- **props**: make features self-registering, and fix the doctor blind spot ([a76696e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a76696e834b519358484f4bfaf82d8fcd7ceb821))
- **props**: rename FeatureCmd to FeatureID ([8502185](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8502185aac1635533cd7c5d98aa9cb49af8b7834))

### Bug Fixes

- **deps**: update go modules ([948ada5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/948ada54583c5e27cb74860c65085f8940b4b816))
- **generator**: build scaffolded releases with -trimpath ([ed22af4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ed22af4b1869b109de6d799bfab64937bf3ac37c))
- **deps**: update go modules ([28847ea](https://gitlab.com/phpboyscout/go-tool-base/-/commit/28847eabec37bd0d343c1e3ce0b6fa57752e780a))
- **root**: stop warning that a subtree-shaped credential is empty ([0b57e56](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0b57e56baec5d47ce9b91c0532e18caf99f5c0b7))
- **forge**: honour --skip-key for every forge that offers SSH ([e8fc9f0](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e8fc9f0a7fe8f7b24447673f93bc8d6cb1c63dbc))
- **generate**: validate --features and derive the selectable set ([e7041b1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e7041b1838d051253691f626d9e0e6a41ee60c85))
- **generator**: give the scaffolded initialiser its context parameter ([b59ae5a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b59ae5a6862470723cf2fc952cf86dc871b466ff))

## [v0.35.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.35.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.34.0...v0.35.0)

### Features

- **controls**: adopt go/controls v0.2.0 single-owner signal handling ([dcc77d3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dcc77d32b3dcdaf10371adb5ff89ced6f5145598))
- **root**: let a tool opt out of the framework's signal handling ([eda2247](https://gitlab.com/phpboyscout/go-tool-base/-/commit/eda22473e57eda29dfef7e9e90ca36d1e699862e))

### Bug Fixes

- **setup**: stop rendering an empty host in manual-token guidance ([fe9c5d5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fe9c5d5ef509ce7ba06f42b41f5556cf2c83877e))
- **generator**: bring the gitlab skeleton back to fleet standard ([34405bf](https://gitlab.com/phpboyscout/go-tool-base/-/commit/34405bfd00fdedfe48face114e6c73206e7c1bb1))
- **transport**: adapt to the WithTLSPair register option ([a552fa1](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a552fa1737d86baf0da26282ac54b45b039752cd))
- **deps**: update go modules ([6d482d3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/6d482d356a22a0556832daea738de9856e4a4547))
- **e2e**: give the signal scenarios their signal channel back ([9ab3b09](https://gitlab.com/phpboyscout/go-tool-base/-/commit/9ab3b091d322ad2ce12f33c238ae4db7395b1ae3))

## [v0.34.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.34.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.33.0...v0.34.0)

### Features

- **cli**: add gtb attach/detach commands with how-to and BDD coverage ([fe96ee5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fe96ee5a61ce39ea9fb307105a72381f307cb252))
- **generator**: render external command attachments into the root ([641443e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/641443e9fbb2cb282ddc1dad227c2c6c6eabb38a))
- **generator**: add external_commands manifest schema and validation ([c2ca9a5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/c2ca9a547925e3b9735ac2e8150885efe565ffeb))
- **signing**: source sign/keys from the extracted go/signing-cli module ([cb73d1c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cb73d1cf7ffee3cee2d497c393e63e6ecc5f618b))
- **generator**: add gtb ignore command and .gtb/ignore discoverability (#3) ([fc2b1bd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/fc2b1bd1decbe8bef86e52d421f8e2d6971acdcd))
- **root**: project-local config trust, bootstrap robustness, and cleanups ([b615038](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b61503881a3b2d582d235506ed4c7b1929d829cf))
- **props**: add validating New constructor, prune dead provider interfaces ([b6a5acb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b6a5acbccaa2798824036a47f17755d30a903479))
- **grpc**: expose host bind-address key and warn on unknown options ([09cefec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/09cefec268b89567999632662ef24d6b33c0d57d))
- **http**: expose host bind-address key; reject invalid ports and unknown options ([df9e300](https://gitlab.com/phpboyscout/go-tool-base/-/commit/df9e3009b84648c75592f434f4385a1b1be00a32))

### Bug Fixes

- **deps**: update go modules ([64c9251](https://gitlab.com/phpboyscout/go-tool-base/-/commit/64c9251c3ccab3032c03de9dca56171de429c130))
- **generator**: track scaffold version pins with Renovate and bump to head ([d76c90c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d76c90ceaf19f41039dfb06fe4588e9e66df79f7))
- **generator**: conflict-check the CLI index and TTY-guard the conflict prompt (#6) ([84edc2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/84edc2f9527e20a5a113e9a180aec6fad1bb6325))
- **generator**: enable/disable signing must respect .gtb/ignore and inject safely (#4) ([f5e719a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/f5e719a9697cc2bbab1ee2188cca72485ac4e402))
- **generator**: frontmatter-first docs output and --no-ai-attribution flag (#7) ([ff3d1ba](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ff3d1bab0516e746d8c107a6f2be03008df91690))
- **setup**: harden self-update, SSH-key, PAT-wizard, and capability discovery ([8a7e1b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8a7e1b20a526f427655eaed58298614349ec4517))
- **generator**: batched MEDIUM/LOW follow-ups from the architectural review ([95ec27f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/95ec27fbf78ee38576fbf0feeb0fbec90484c381))
- **telemetry**: make the spill-cap prune part of the at-least-once contract ([b02e51f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b02e51f46bb0154774205d8d60fee1436765188f))
- **setup**: resolve middleware Props from command context; add project trust store ([82f12bb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/82f12bb906611456b78dc9aa65fb8109a6471199))
- **deps**: update go modules ([bbd0c3d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bbd0c3d5b8bb7a789c356849ec93d63ef8294249))
- **cmd/root**: retain and invoke the config watcher stop handle on shutdown ([7c0c43d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7c0c43d51ec577ed969c886f78c4ae65c31bcb4a))
- **root**: TTY-guard the pre-run telemetry consent and update prompts ([59e2e69](https://gitlab.com/phpboyscout/go-tool-base/-/commit/59e2e69dd6e6ee6fa7395baf5f277bd63e537c7e))
- **deps**: complete go-github v89 migration ([26803ab](https://gitlab.com/phpboyscout/go-tool-base/-/commit/26803ab06920492b88687576295e61795ec22f10))
- **deps**: update module github.com/google/go-github/v88 to v89 ([abac6e3](https://gitlab.com/phpboyscout/go-tool-base/-/commit/abac6e32ab1aabefbf08ac83df91ac17a1147545))
- **deps**: update go modules ([7a4fc47](https://gitlab.com/phpboyscout/go-tool-base/-/commit/7a4fc473dd1ccf6dfe14bc701a3def41b536ab59))

## [v0.33.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.33.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.32.0...v0.33.0)

### Features

- **trustkeys**: rotate trust anchors to the v2 dual-trust set ([5036845](https://gitlab.com/phpboyscout/go-tool-base/-/commit/5036845120523a4c96f7721935b484db4e5b9cfb))
- **sign**: add --append to merge signatures for dual-sign windows ([991646c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/991646cdda8541b2071acb739f71365467f0e6ba))
- **root**: exempt auxiliary commands from the framework bootstrap ([a3c8b3e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a3c8b3ecf0a00d1f91b6443a3329d3fdf4074f28))

### Bug Fixes

- **version**: degrade gracefully when the release source is unreachable ([54358d9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/54358d9d901707b5422275c7217908158077fb4a))
- adapt to changelog.Parse now returning (*Changelog, error) ([b2e672f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b2e672fa0a0466985375ee079e4db681daea9710))
- **deps**: update go modules ([67baaeb](https://gitlab.com/phpboyscout/go-tool-base/-/commit/67baaeb30f9ba43dbc87531bfc9d4cff676e1238))
- **setup**: refuse implicit self-update downgrades without --force ([72db4a8](https://gitlab.com/phpboyscout/go-tool-base/-/commit/72db4a832079f2d9bd5edc3008e6333da73d3df4))
- **generator**: close manifest-validation gaps behind CI-executed and code-generating sinks ([0585fac](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0585fac9f1bb3dddf5a0cccefa3852abf120a5d9))
- **deps**: adopt device-expiry-bounded forge providers v0.2.1 ([0b389b7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0b389b744bdcd49a4d8184e22956c6ed5deb325b))
- **setup**: scope credential-stage contexts per operation ([822875a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/822875a9cca30b71d411288aa879b6ab8f623986))

## [v0.32.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.32.0)

[Compare to previous version](https://gitlab.com/phpboyscout/go-tool-base/-/compare/v0.31.1...v0.32.0)

This release migrates GTB's configuration subsystem from the Viper-backed container to the extracted **`go/config` Store**, removing Viper from the dependency graph entirely. It is a breaking change on the pre-1.0 line: `Props.Config` is now a `*config.Store` — reads go through a pinned `props.Config.View()` (which satisfies `config.Reader`), writes go through the store's transactional `Apply`, and hot reload is explicit via `Store.Watch`. Downstream tools should follow the [configuration Store migration guide](https://gitlab.com/phpboyscout/go-tool-base/-/blob/main/docs/reference/migration/v0.x-config-store.md).

Highlights beyond the API change:

- **Segregated, always-on defaults** — embedded `assets/config.yaml` defaults merge per feature bundle and always apply, so a key absent from your file resolves to the shipped default rather than a zero value.
- **Corrected write routing** — the per-user config now overrides the system `/etc` file (the Unix convention, previously inverted), and `config set`/`unset`/`edit` land in the user config (created on first write, re-hardened to `0600`), never an un-writable system path.
- **Credential safety** — switching storage mode removes the previous mode's keys atomically, and `config set` warns before writing a recognised credential into a committable project-local `.<tool>.yaml`.
- **Quieter first run** — config-independent commands (`version`, `changelog`, `man`, `docs`) run before any config file exists, and `config validate` no longer flags recognised framework keys as "unknown".

### Suffix / End

This will be added to the end of the release notes.

```rp-suffix

### Features

- **vcs**: remove the superseded pkg/vcs/github wide client ([e0abfe7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e0abfe712c89d870fb4fb263058560f6f0b64048))
- **setup**: unify GitHub and Bitbucket setup into one forge-driven initialiser ([b0bbab5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b0bbab5d8eb004ccbc54beccb9e52a13339b0152))
- **deps**: adopt forge v0.2.0 provider account capabilities ([cf579cd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cf579cd1611838903c51f7c7d8b6983bf2cfe17a))
- **openapi**: consume the extracted go/transport-openapi module ([30e6154](https://gitlab.com/phpboyscout/go-tool-base/-/commit/30e61541dff94a24a73277071ec76d11b1d9decb))
- **output**: consume the extracted go/output module ([57af634](https://gitlab.com/phpboyscout/go-tool-base/-/commit/57af634462f80f6efbc799a7b19daa95b047efd0))
- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **vcs**: remove the superseded pkg/vcs/github wide client ([e0abfe7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e0abfe712c89d870fb4fb263058560f6f0b64048))
- **setup**: unify GitHub and Bitbucket setup into one forge-driven initialiser ([b0bbab5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b0bbab5d8eb004ccbc54beccb9e52a13339b0152))
- **deps**: adopt forge v0.2.0 provider account capabilities ([cf579cd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cf579cd1611838903c51f7c7d8b6983bf2cfe17a))
- **openapi**: consume the extracted go/transport-openapi module ([30e6154](https://gitlab.com/phpboyscout/go-tool-base/-/commit/30e61541dff94a24a73277071ec76d11b1d9decb))
- **output**: consume the extracted go/output module ([57af634](https://gitlab.com/phpboyscout/go-tool-base/-/commit/57af634462f80f6efbc799a7b19daa95b047efd0))
- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **vcs**: remove the superseded pkg/vcs/github wide client ([e0abfe7](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e0abfe712c89d870fb4fb263058560f6f0b64048))
- **setup**: unify GitHub and Bitbucket setup into one forge-driven initialiser ([b0bbab5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b0bbab5d8eb004ccbc54beccb9e52a13339b0152))
- **deps**: adopt forge v0.2.0 provider account capabilities ([cf579cd](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cf579cd1611838903c51f7c7d8b6983bf2cfe17a))
- **openapi**: consume the extracted go/transport-openapi module ([30e6154](https://gitlab.com/phpboyscout/go-tool-base/-/commit/30e61541dff94a24a73277071ec76d11b1d9decb))
- **output**: consume the extracted go/output module ([57af634](https://gitlab.com/phpboyscout/go-tool-base/-/commit/57af634462f80f6efbc799a7b19daa95b047efd0))
- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **openapi**: consume the extracted go/transport-openapi module ([30e6154](https://gitlab.com/phpboyscout/go-tool-base/-/commit/30e61541dff94a24a73277071ec76d11b1d9decb))
- **output**: consume the extracted go/output module ([57af634](https://gitlab.com/phpboyscout/go-tool-base/-/commit/57af634462f80f6efbc799a7b19daa95b047efd0))
- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **openapi**: consume the extracted go/transport-openapi module ([30e6154](https://gitlab.com/phpboyscout/go-tool-base/-/commit/30e61541dff94a24a73277071ec76d11b1d9decb))
- **output**: consume the extracted go/output module ([57af634](https://gitlab.com/phpboyscout/go-tool-base/-/commit/57af634462f80f6efbc799a7b19daa95b047efd0))
- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **output**: consume the extracted go/output module ([57af634](https://gitlab.com/phpboyscout/go-tool-base/-/commit/57af634462f80f6efbc799a7b19daa95b047efd0))
- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **output**: consume the extracted go/output module ([57af634](https://gitlab.com/phpboyscout/go-tool-base/-/commit/57af634462f80f6efbc799a7b19daa95b047efd0))
- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **output**: consume the extracted go/output module ([57af634](https://gitlab.com/phpboyscout/go-tool-base/-/commit/57af634462f80f6efbc799a7b19daa95b047efd0))
- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **generate**: rewrite the wizards on native huh v2 and delete pkg/forms ([8b5732c](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8b5732c077150a19513728346a035440ee45699d))
- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

### Features

- **config**: warn before writing a credential to a project-local config file ([ebb082d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/ebb082d1cf8e3a8d2bcb6436c9057b5f1f2ebd09))
- **setup**: commit credential mode switches as one exclusive transactional write ([e4e5758](https://gitlab.com/phpboyscout/go-tool-base/-/commit/e4e5758b2384a86c6301de95dfb52a71026d5a6f))
- **root**: watch the config store for external changes ([8dfd129](https://gitlab.com/phpboyscout/go-tool-base/-/commit/8dfd12958283d183bb55271a96cafc3bcd2ab98e))
- **generator**: emit store-era initialiser and validation signatures ([b29119a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/b29119aadb21391a6809174d1ec90d621bad3038))
- **root**: the segregated defaults layer always applies ([cc6305d](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6305d79c7f36e6957aa6d8a0007e32a2acb8d9))
- **root**: build one config Store instead of load-then-merge ([dda0f2f](https://gitlab.com/phpboyscout/go-tool-base/-/commit/dda0f2f20043dc942a157202bb592b9307904001))
- **props**: hold a config Store rather than a Containable ([33ef674](https://gitlab.com/phpboyscout/go-tool-base/-/commit/33ef67465f90bd617738ee2cf1bec037c122bf32))
- **vcs**: consume the extracted forge modules ([0478abc](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0478abcd1df4a4ddf8f275bf41b11fe44e95a829))
- **vcs/repo**: consume the extracted go/repo and go/aferobilly modules ([950b151](https://gitlab.com/phpboyscout/go-tool-base/-/commit/950b151fea1f83f410eb3f1bcf075ea8aa1330b4))

### Bug Fixes

- **config**: quiet fresh-tool config noise and let config-free commands run ([3e7bdd4](https://gitlab.com/phpboyscout/go-tool-base/-/commit/3e7bdd411da9e87c5455ef6241cd4ba66921959a))
- **config**: route config writes to the user file, not a missing /etc path ([d983cda](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d983cda33059066c7466805021931868218d025b))
- **ai**: commit the AI provider and its credential in one write ([766a119](https://gitlab.com/phpboyscout/go-tool-base/-/commit/766a1196e4a8f5d4b2e85838a50e7bfbf358a72d))
- **config**: re-harden config file permissions to 0600 on set and migrate ([d1dfef5](https://gitlab.com/phpboyscout/go-tool-base/-/commit/d1dfef52bcb3bae1cb77fd4460290c93a99c6c90))
- **config**: resolve unset and --writable through the store's own routing ([cc6e7b2](https://gitlab.com/phpboyscout/go-tool-base/-/commit/cc6e7b2fb311781bb9fe706c42f92a45043c49a2))
- **config-cmd**: defaults-layer provenance for validate and migrate ([bb5a2e6](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bb5a2e64c07258be347c90532a5511f42a50973b))
- **config-cmd**: interleave migrate's removes and sets per credential ([bd0706e](https://gitlab.com/phpboyscout/go-tool-base/-/commit/bd0706efed2f8c3bde43bc89e189979b2b95bbbf))
- **setup**: WithAuthCheck reads the live store instead of the global viper ([0f3c949](https://gitlab.com/phpboyscout/go-tool-base/-/commit/0f3c9490ced0b7e8e3d4fa2d5d7bf7bfe8ed0175))
- **root**: repair the three phase-2 defects in the config bootstrap ([4ee53c9](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4ee53c9cb3e4d2c3cfa47a17d5f2265f5631082e))
- **root**: read embedded assets through fs.ReadFile, and correct the spec ([a114dec](https://gitlab.com/phpboyscout/go-tool-base/-/commit/a114dec4c3dc33b398226d8930d22245ff7765c4))
- **config**: let an explicit --config suppress the project-local layer ([4df7507](https://gitlab.com/phpboyscout/go-tool-base/-/commit/4df75076fa804e51b8b0019a099665416474021e))
- **deps**: update gomod-weekly ([1fc795a](https://gitlab.com/phpboyscout/go-tool-base/-/commit/1fc795a58cbca0bb43aeab1493ef48c3342a5c72))

```

## [v0.31.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.31.1)

### Bug Fixes

- **generator**: drop global-only platform option from GitLab skeleton renovate config
- guard workflow dedup rule so release tag pipelines fire
- **deps**: update module github.com/google/go-github/v88 to v89
- **controls**: close two pre-extraction lifecycle races
- **deps**: update gomod-weekly

## [v0.31.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.31.0)

### Features

- **generator**: recover signing and template provenance via an annotated file
- **generator**: reconstruct the full manifest from source on a from-scratch rebuild

## [v0.30.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.30.0)

### Features

- **logger**: add slog-first Charm construction and capture handler
- **logger**: add typed Config with slog-ready construction options
- **otelcore**: observe resolved signal settings
- **gateway**: observe composed transport settings
- **grpc**: observe typed server settings
- **http**: observe typed server settings
- **config**: detect observed section changes
- **config**: observe typed config sections
- **config**: add typed section unmarshalling

### Bug Fixes

- **generator**: run go mod tidy during regenerate post-processing
- **generator**: convert logger to *slog.Logger in scaffolded ErrorHandler
- **grpc,http**: stop request logging from exiting on fatal level
- **chat**: suppress spurious fallback override warning
- **agents**: import AGENTS.md into CLAUDE.md instead of linking it
- **ci**: stop osv-scanner failing when it has nothing to report
- **security**: clear the reachable advisories and waive the unreachable one

## [v0.29.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.29.0)

### Features

- **generator**: scaffold and round-trip Tool.Bootstrap policy
- **cmd/root**: honour Tool.Bootstrap policy in the root pre-run
- **props**: add BootstrapPolicy and Tool.Bootstrap field

## [v0.28.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.28.0)

### Features

- **chat**: persist media across snapshots (content-addressed cache)
- **chat**: PDF input for Claude and OpenAI
- **chat**: wire OpenAI media (images)
- **chat**: wire Claude media (images)
- **chat**: extend ChatClient with media input; wire Gemini
- **chat**: media detect + safety-filter core

## [v0.27.2](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.27.2)

### Bug Fixes

- **generator**: converge incremental command rendering with regenerate (keryx follow-ups)
- **generator**: resolve keryx manifest/regen defects (dry-run, const defaults, round-trip)

## [v0.27.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.27.1)

### Bug Fixes

- **release**: restore binary assets via syft-enabled build image

## [v0.27.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.27.0)

### Features

- **config**: project-local .<tool>.yaml config layer (repo-root, overrides global)
- **generator**: add stringArray flag type (non-splitting repeatable string)

## [v0.26.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.26.0)

### Features

- **update**: remove deprecated ExportNew* test seams
- **grpc**: remove deprecated ConfigKey* constants

## [v0.25.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.25.0)

### Features

- **props**: remove .hcl/.tf asset format support

## [v0.24.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.24.0)

### Features

- **http**: cookie credential source for AuthMiddleware
- **generator**: layout-aware nav generation
- **generator**: quadrant-appropriate agentless boilerplate
- **generator**: quadrant-aware, public-conditional doc prompts
- **generator**: regenerate project --force migrates flat docs to Diátaxis
- **generator**: Godog coverage + fix layout-aware index generation
- **generator**: scaffold the neutral Diátaxis docs tree (skeleton)
- **generator**: quadrant-aware doc output paths (diataxis layout)
- **generator**: add manifest docs_layout + module_published fields

### Bug Fixes

- **generator**: validate --package path + review follow-ups
- **generator**: correct Diátaxis index links + persist --public-api
- **generator**: preserve all manifest-only properties on rebuild

## [v0.23.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.23.0)

### Features

- **grpc**: add AuthInterceptor
- **http**: add AuthMiddleware
- **authn**: add JWT/OIDC verifier with bounded JWKS cache
- **authn**: add credential verification core (API-key, mTLS, authorize)
- **gateway**: add WithMiddleware option for the REST surface
- **grpc**: add server rate limiter and client circuit breaker
- **http**: add server rate limiter and client circuit breaker
- **resilience**: add shared circuit-breaker and rate-limit cores

## [v0.22.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.22.0)

### Features

- **repo**: expose the worktree as an afero.Fs (WorkFS/WithWorkFS)
- **repo**: add aferobilly — a safe billy→afero filesystem adapter
- **chat**: add cross-provider fallback ChatClient (E1)
- **chat**: add provider-failover policy and HTTP-status classification
- **doctor**: add 'doctor report' redacted support bundle
- **osinfo**: promote OS-version string to a shared pkg/osinfo
- **man**: generate roff man pages from the command tree
- **config**: add unset, path, and edit subcommands
- **config**: add Container.ConfigFiles() accessor

### Bug Fixes

- **init**: skip credential wizards when stdin is not a terminal

## [v0.21.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.21.0)

### Features

- **cmd**: expose MCP gating via generate flag and enable/disable mcp
- **generator**: thread MCP exposure through manifest, template, and regen
- **root**: gate MCP tool surface via exposure selector
- **setup**: add MCP exposure markers and resolver
- **bitbucket**: thread FormOption through init entry points
- **release**: injectable release source + releasetest double

## [v0.20.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.20.0)

### Features

- **generator**: retire the obsolete --wrap-subcommands flag

### Bug Fixes

- **generator**: regenerate --dry-run logs "Would write" instead of "Writing"
- **generator**: don't persist an unresolved flag default on regenerate manifest

## [v0.19.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.19.1)

### Bug Fixes

- **generator**: key subcommand docs by full command path
- **generator**: preserve command descriptions on regenerate manifest
- **generator**: remove command fully de-registers the command

## [v0.19.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.19.0)

### Features

- **generate**: add-flag --shorthand for single-letter flag shorthands

### Bug Fixes

- **generator**: make regenerate non-destructive on real projects

## [v0.18.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.18.0)

### Features

- **cmd**: toggle built-in features with gtb enable/disable <feature>...
- **update**: configurable self-update check interval baseline
- **generator**: scaffold tools with a self-update policy
- **update**: opt-in three-state ForcedUpdate policy
- **generator**: --template flag and gtb template command group
- **generator**: fetch, cache, and overlay layering for custom templates
- **generator**: custom template overlay engine, descriptor and security model
- **generator**: git-init + initial commit (opt-out) and optional push on generate project
- **generator**: scaffold GitLab CI from phpboyscout/cicd components
- **generator**: richer default README for generated projects
- **props**: add TelemetryProvider interface and GetCollector getter
- **vcs**: split RepoLike into role interfaces (composite preserved)

### Bug Fixes

- **docs**: point docs site_url and generated README links at gtb.phpboyscout.uk
- **generate**: strip a leading host from --repo so projects can regenerate
- **generator**: reject Go reserved words as command names
- **generator**: recognise zensical projects in the docs-nav step
- **generator**: make AI doc-generation opt-in and respect --agentless
- **credentials**: never persist a credential alongside another storage mode

## [v0.17.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.17.0)

### Features

- **http**: add SecurityHeadersMiddleware applied to built-in docs surfaces
- **chat**: surface token usage from all providers
- **props**: add public propstest fixture helper
- **config**: add OnReloadError hook for rejected hot-reloads
- **config**: container-owned hot-reload watcher with candidate-validate-swap
- **config**: bind CLI flags into config precedence
- **vcs**: provider-aware repository auth for clone/push
- **cmd**: signal-aware execution context with graceful cancellation

### Bug Fixes

- **controls**: cancel health-check contexts on stop
- **controls**: warn when Register is called after Start
- **sign**: drop redundant signature buffer and fix inverted flag name
- **chat**: replace tool handlers on SetTools, fix system prompt, seed, empty tool args
- **generate**: validate org for two-segment repo paths
- **agent**: surface missing-binary exec error in single-dir tools
- **generator**: wire escapeShellArg/escapeMarkdownCodeBlock at render sites
- **trustkeys**: fix stale "ships empty" doc and propagate WalkDir error
- **signing**: harden signing chain — reject dup manifest, refuse PSS, log fingerprint
- **chat**: recover panicking tool handlers as tool-error content
- **telemetry**: honour at-least-once, roll back partial setup, sync BackendInfo
- **telemetry**: validate OTLP endpoint fail-fast in ParseEndpoint
- **config**: make GetDefaultConfigDir pure and create the dir at first write
- **props**: default Collector to a noop to uphold the non-nil invariant
- **setup,chat,generate,regenerate**: audit phase 8 error-idiom sweep
- **config,credentials,cmd-root,controls**: audit phase 7 residuals
- **errorhandling,logger,changelog,version**: audit — bug cluster
- **output,browser**: audit — markdown cell escaping and immutable scheme allowlist
- **generate**: validate type/name in non-interactive add-flag path
- **sign,keys,generate**: sign/wkd/docs CLI-edge bug cluster
- **agent**: reject leading-dash go_get arg and redact subprocess output
- **docs**: bind docs server to loopback and route serve through middleware
- **docs**: guard nil ask callbacks, snapshot search mode, harden renderer
- **http**: clamp retry backoff and refuse unsafe body resends
- **http**: gate client-IP proxy headers and harden server shutdown drain
- **vcs**: clamp GitHub PR per-page and derive empty enterprise upload URL
- **vcs**: host-pin bitbucket basic auth to the API host
- **setup**: correct update timestamp, empty-version, and config-dir handling
- **direct**: bound the version-endpoint read
- **setup**: harden WKD key trust with UID filtering and domain validation
- **output**: UTF-8/width-aware table cell truncation
- **output**: return cancellation when a spinner run is interrupted
- **keys**: refuse to clobber an existing private key without --force
- **generate**: preserve command metadata through add-flag regeneration
- **ci**: add 3-day minimumReleaseAge cooldown to Renovate automerge
- **generator**: tighten signing KeyID and normalize PublicKey ./ prefix
- **cmd**: demote interrupt notice from error to debug
- **controls**: idempotent start, real restart semantics, no busy-spin
- **generator**: close manifest/signing/AI-tool validation gaps
- **root**: bootstrap survives child PersistentPreRunE via EnableTraverseRunHooks
- audit — transport bugs (TLS fail-fast, status, rate-limit, telemetry buffer)
- audit — cmd-root/telemetry bug cluster (flush, nil-version, seal, config-set)
- audit — self-update correctness (Windows extract, offline require-flags, target path)
- audit tier 2 — security quick-fixes (redact, telemetry, vcs, http, setup)
- audit tier 2 — chat cross-provider contract conformance
- **vcs**: only send release token to the configured instance host
- **vcs**: guard nil ssh subtree in configureSSHAuth
- **vcs**: treat already-up-to-date pull as success in CreateBranch
- **config**: honour LoadFilesContainer missing-file contract
- **root**: decline update when the prompt cannot be answered

## [v0.16.2](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.16.2)

### Bug Fixes

- **chat**: log tool-failure stack traces at DEBUG, not WARN

## [v0.16.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.16.1)

### Bug Fixes

- **agent**: make golangci-lint a required verification gate

## [v0.16.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.16.0)

### Features

- **agent**: smarter, safer repair agent
- **generate**: add --max-steps and refresh default AI models

## [v0.15.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.15.1)

### Bug Fixes

- **enable**: only prompt for the email on a first enable
- **enable**: merge signing flags onto the existing posture, don't replace

## [v0.15.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.15.0)

### Features

- **generator**: write the GoReleaser signs block via `gtb enable signing`

## [v0.14.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.14.0)

### Features

- **generator**: scaffold release-signing via `gtb enable signing`

## [v0.13.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.13.1)

### Bug Fixes

- **setup**: wire WKD cross-check by setting DefaultExternalKeyEmail
- **keys**: point keys help at the GitLab repo, not the archived GitHub one

## [v0.13.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.13.0)

### Features

- **setup**: flip DefaultRequireSignature = true (Phase 2 close-out)

## [v0.12.2](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.12.2)

### Bug Fixes

- **release**: align goreleaser OIDC `aud` with IAM provider's client ID

## [v0.12.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.12.1)

### Bug Fixes

- **release**: accept OIDC env vars in sign-release.sh's credential guard

## [v0.12.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.12.0)

### Features

- **setup**: Phase 2 self-update signature verification

## [v0.11.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.11.0)

### Features

- **openpgpkey**: DetachSign + gtb sign command

## [v0.10.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.10.0)

### Features

- **openpgpkey**: WKD tree generator + gtb keys wkd command
- **keys**: add gtb keys {mint,generate} commands; revise D12 to RSA-only openpgpkey
- **signing/local**: add PEM-file backend, registers as local
- **signing/kms**: add AWS KMS backend, registers as aws-kms
- **openpgpkey**: add Ed25519 support (D12)
- **signing**: introduce pkg/signing — Backend registry for HSM/KMS signing keys
- **openpgpkey**: add pkg/openpgpkey — mint armored OpenPGP key from crypto.Signer

## [v0.9.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.9.0)

### Features

- **grpc**: add ServerOption pattern for multi-server config prefixes
- **http**: add ServerOption pattern to NewServer/Start/Register

## [v0.8.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.8.0)

### Features

- **http**: add WithCertPool client option

## [v0.7.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.7.1)

### Bug Fixes

- **gateway**: propagate trace context through the gateway's gRPC dial
- **telemetry**: register a controller-safe telemetry service

## [v0.7.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.7.0)

### Features

- **telemetry**: OTel-native observability (traces, metrics, logs) over OTLP

## [v0.6.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.6.0)

### Features

- **openapi**: serve OpenAPI spec + embedded Stoplight Elements docs
- **gateway**: grpc-gateway as a first-class transport

## [v0.5.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.5.0)

### Features

- **generator**: command composition emission (slices 3+4+6)
- **setup**: command composition foundation (slices 1+2+5)

## [v0.4.1](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.4.1)

### Bug Fixes

- **generator**: drop unused imports from generated command files
- resolve gtb install from GitLab releases, not GitHub

## [v0.4.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.4.0)

### Features

- **config**: add generic ValidateStruct[T] / SchemaOf[T] helpers

## [v0.3.0](https://gitlab.com/phpboyscout/go-tool-base/-/releases/v0.3.0)

### Features

- **generator**: scaffold releaser-pleaser instead of semantic-release

### Bug Fixes

- **release**: add "# Changelog" header for releaser-pleaser
- **telemetry**: downgrade OTel sensitive-header advisory to DEBUG
- **release**: resolve public releases config-less via ReleaseSource
- **deps**: bump x/crypto, x/net, go-git for security advisories

## [0.2.3](https://gitlab.com/phpboyscout/go-tool-base/compare/v0.2.2...v0.2.3) (2026-05-14)


### Bug Fixes

* **deps:** regenerate hash-pinned lockfile after renovate version bumps ([f46a44f](https://gitlab.com/phpboyscout/go-tool-base/commit/f46a44fd77e04b4f7a2eef635395b133ca27e9ca))

## [0.2.2](https://gitlab.com/phpboyscout/go-tool-base/compare/v0.2.1...v0.2.2) (2026-05-14)


### Bug Fixes

* **ci:** drop missing-file coverage_report block from tests job ([792c5d2](https://gitlab.com/phpboyscout/go-tool-base/commit/792c5d2aceb2a413ae62a8c951402ae47981c331))

## [0.2.1](https://gitlab.com/phpboyscout/go-tool-base/compare/v0.2.0...v0.2.1) (2026-05-13)


### Bug Fixes

* **release:** switch homebrew tap push to SSH deploy key ([0d9d592](https://gitlab.com/phpboyscout/go-tool-base/commit/0d9d5924714b3ac8daa55977b6c6f67cc0239ad2))

# [0.2.0](https://gitlab.com/phpboyscout/go-tool-base/compare/v0.1.5...v0.2.0) (2026-05-13)


### Features

* **release:** restore homebrew_casks block pointing at gitlab.com/phpboyscout/homebrew ([cc08abf](https://gitlab.com/phpboyscout/go-tool-base/commit/cc08abf2a53acd3e5fab2f7fc56d5a21dd44baa3))

## [0.1.3](https://gitlab.com/phpboyscout/go-tool-base/compare/v0.1.2...v0.1.3) (2026-05-12)


### Bug Fixes

* **release:** drop homebrew_casks block pending tap decision ([a7e913e](https://gitlab.com/phpboyscout/go-tool-base/commit/a7e913ecf8fa99b05572eabf434090ff664bb844))

## [0.1.2](https://gitlab.com/phpboyscout/go-tool-base/compare/v0.1.1...v0.1.2) (2026-05-12)


### Bug Fixes

* **release:** drop the skip-ci directive so tag pipeline runs goreleaser ([b174ba1](https://gitlab.com/phpboyscout/go-tool-base/commit/b174ba11399d67dce279970f0ce4676bc2d40edf))

## [0.1.1](https://gitlab.com/phpboyscout/go-tool-base/compare/v0.1.0...v0.1.1) (2026-05-12)


### Bug Fixes

* **ci:** set GOTOOLCHAIN=auto on goreleaser so it can fetch go1.26 at runtime ([20ffd03](https://gitlab.com/phpboyscout/go-tool-base/commit/20ffd0300bd3f33f6e16ca7d3bbb9fb3df0950a4))
