---
title: Generating Commands
description: Comprehensive guide on generating new commands, including nesting, flags, and assets.
date: 2026-02-16
tags: [cli, generator, commands]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Generating Commands

### Autonomous Repair Agent

By default, the `generate command` utility uses an **Autonomous Repair Agent** to verify and improve the generated code.

You can trigger AI generation in two ways:
1. **Script Conversion**: Provide an existing script (bash, python, js) using the `--script` flag.
2. **Prompt-Based**: Provide a natural language description using the `--prompt` flag (either as a raw string or a path to a file).

!!! warning "Important"
    `--script` and `--prompt` are mutually exclusive.

Ready to add some muscle to your tool? The `generate command` utility is the most powerful weapon in your arsenal. ⚡

Whether you're adding a simple utility or building a complex command hierarchy, this tool handles the heavy lifting of structure, registration, and documentation.

## Core Features

### 1. Simple Command Generation

To add a new command at the root level:

```bash
gtb generate command --name "my-command" --short "Short description"
```

This creates:

- `pkg/cmd/my-command/cmd.go`: The **read-only** command registration and boilerplate.
- `pkg/cmd/my-command/main.go`: The **editable** implementation file where your logic lives.
- `docs/reference/cli/my-command.md`: AI-generated reference documentation for the command (a command with subcommands becomes `docs/reference/cli/my-command/index.md`). When a command gains its first subcommand, the generator moves its page to `my-command/index.md`, edits included, and `gtb remove command` moves it back when the last one goes. `gtb regenerate project` moves any page an older gtb left at the wrong path. A page already at the destination, or one covered by `.gtb/ignore`, is left where it is. Links you wrote by hand in other pages are not rewritten, so update any that point at the old path.
- An entry in `.gtb/manifest.yaml`.

A command can be named after a Go keyword, such as `import`, `type` or `go`. Its Go package then takes a `cmd` suffix, so `pkg/cmd/import/main.go` starts with `package importcmd`. The command, its directory, its help and its docs page all keep the name `import`. A command named `main` or `documentation` takes the suffix too, because Go refuses to import a package of that name: `package maincmd`, `package documentationcmd`.

A command named `init`, or after a predeclared identifier (`error`, `string`, `nil`) or a name its parent's `cmd.go` already uses (`cobra`, `setup`, `props`, `tool`, `cmd`) keeps its own package name. The parent imports it under a `cmd` suffix, `errorcmd` for `error`, so the import can't shadow what the parent file uses. The same goes for any name the parent file uses, including the package name of an import you added yourself (`v1` for `k8s.io/api/core/v1`) and the alias of an attached external command, and for a function, type, variable or constant that another file in the parent's package declares. `generate command` and `remove command` work with whatever alias a parent already imports a command under. `regenerate project` renders a parent afresh, so a command an older gtb imported as `version` is imported as `versioncmd` from then on.

Two commands under the same parent can't share an import name, because the parent imports both. `generate command` refuses a name that reduces to a sibling's: `my_cmd` beside `my-cmd`, `typecmd` beside `type`, or `errorcmd` beside `error`.

Generating a command again keeps what you leave out: its descriptions, aliases, `--args`, the names of its arguments, whether it's hidden, and its MCP exposure and hints. Its flags are kept too unless you pass any `--flag`, which replaces the set and takes a flag that has gone out of its `mutually_exclusive` and `required_together` groups. A long description you never gave follows the short one. An empty `--long` or `--args` counts as left out. An option such as `--assets` is the exception, because leaving it out is how you turn it off. To take an alias away, remove it from the command's entry in `.gtb/manifest.yaml` and run `gtb regenerate project`.

A command named `vendor` builds, but it can't have children. Go refuses to import a package below a directory of that name, so `generate command` refuses one whose parent path contains `vendor`.

A top-level command can't have the name of a built-in the project has, because only one of them could run. `generate command` refuses `update`, `init`, `mcp`, `docs`, `doctor`, `changelog`, `config`, `man` and `telemetry` while that feature is enabled. Run `gtb disable update` to use the name `update` yourself. `version` and `help` have no feature to disable, so they are always refused. `completion` is allowed. The same goes for a top-level command's aliases, because the tool answers to either. A nested command can have any of these names.

A project that already has such a command keeps it. `regenerate project` warns, and so does generating that command again.

!!! note "Separation of Concerns"
    We separate the boilerplate (`cmd.go`) from your logic (`main.go`) so that we can regenerate the boilerplate as you add flags or change configurations without overwriting your hard work!

### 2. Hierarchical Nesting 🌳

Organization is key to a great CLI. You can nest commands as deeply as you like using the `--parent` flag.

```bash
# Create 'dog' under 'root'
gtb generate command -n dog --parent root

# Create 'cat' under 'dog'
gtb generate command -n cat --parent dog

# Create 'mouse' under 'dog/cat'
gtb generate command -n mouse --parent dog/cat
```

!!! note "A command that gains children stops calling its own run function"

    `dog` was scaffolded as a leaf, so it got a `RunDog` returning
    `errorhandling.ErrNotImplemented`. Adding `cat` beneath it makes `dog` a
    **group**, and a group with no run logic of its own wires
    `RunE: setup.GroupRunE` instead, usage and exit `0` when invoked bare, a named
    error and exit `2` on a verb it does not have.

    `main.go` is yours, so the generator does not touch it: `RunDog` stays exactly
    where it is, simply no longer called. That stub is a live seam rather than dead
    weight: **give it a body and `dog` is a working command again**, and the next
    run wires `RunE` back to it. The
    [migration note](../../reference/migration/v0.x-command-group-behaviour.md)
    covers the exit codes.

### 3. Interactive Mode 🎛️

Running `generate command` without any flags launches a **multi-stage interactive wizard**, similar to `generate project`. The wizard walks you through the core fields first (name, description, parent, options), then conditionally presents additional stages based on your choices:

- **Flag Definition stage**: Enabled by selecting "Add Flags" in the main form. Each flag has its own dedicated form with one field per property. After submitting a flag you can tick "Add Another Flag" to keep adding more. A running summary of already-defined flags is shown at the top of each subsequent form for reference.
- **AI Prompt stage**: Enabled by selecting "Set AI Prompt" in the main form.

### 3a. Adding Flags via CLI 🚩

You can define flags during generation using the `--flag` (`-f`) argument. The full format is `name:type:description:persistent:shorthand:required:default:defaultIsCode`.

Only `name`, `type`, and `description` are required; trailing fields can be omitted.

```bash
# Add a simple string flag
gtb generate command -n greet -f "name:string:Name to greet"

# Add multiple flags
gtb generate command -n server \
  -f "port:int:Port to listen on" \
  -f "verbose:bool:Enable verbose logging"

# Add a flag with a shorthand and default value
gtb generate command -n fetch \
  -f "timeout:int:Request timeout in seconds:false:t:false:30"
```

To make a flag **persistent** (available to this command and all subcommands), set the fourth field to `true`:

```bash
# Add a persistent config flag
gtb generate command -n root -f "config:string:Config file:true"
```

Need to add a flag to an existing command? Check out the [Add Flag](add-flags.md) utility!

### 3b. Smart Asset Handling 📦

Need configuration files or static assets? Use the `--assets` flag.

- The CLI generates an `assets/` directory with a default `config.yaml`.
- It uses Go's `embed` package to bundle these files into your binary.
- Registration logic automatically adds these assets to the `Props` container via `props.Assets.Register("<name>", &assets)`.

### 4b. Lifecycle Hooks ⚙️

You can generate lifecycle hook stubs for your command:

- `--persistent-pre-run`: Generate a `PersistentPreRun` hook (runs before this command and all subcommands).
- `--pre-run`: Generate a `PreRun` hook (runs before this command only).
- `--flags-hook`: Generate a `Flags` hook (called while the command is built, so it can add flags). See [Add flags from your own code](#4c-add-flags-from-your-own-code).
- `--with-initializer`: Generate a config Initializer for this command (creates `init.go` and adds an `Init<Name>` stub in `main.go`).
- `--with-config-validation`: Generate a `config.go` with a `<Name>Config` struct and a `Validate<Name>Config(cfg config.Reader)` function (delegating to `config.ValidateStruct[<Name>Config]`) for validating this command's config keys. See [Define and Validate Config for a Component](../validate-component-config.md).

```bash
# Generate a command with a PersistentPreRun hook and an initializer
gtb generate command -n serve --persistent-pre-run --with-initializer
```

!!! note "Options are authoritative"
    The options you pass to `generate command` are always written directly to the manifest. If you re-run the command **without** an option that was previously enabled, that option is removed from the manifest and its associated files are cleaned up. For example, omitting `--with-initializer` on a subsequent run will remove `init.go` from the command directory.

!!! tip "Updating existing commands"
    If you add a lifecycle hook option to a command whose `main.go` already exists (and you're not using `--force`), the generator will **append the missing stub** to your existing implementation file rather than overwriting it. It will also inject any required imports. Your existing logic is never modified.

### 4c. Add flags from your own code

Declare a flag in the manifest when you can. Use the flags hook when a flag depends on what the binary links, or when the run has to know whether a flag was set at all.

```bash
gtb generate command -n sign --flags-hook
```

The manifest records `flags_hook: true`, and `main.go` gains a `Flags<Name>` function. The generated constructor calls it with the command's own flag set, after every declared flag and flag group, so it can add a flag or change a declared one:

```go
func FlagsSign(props *props.Props, flags *pflag.FlagSet) {
	flags.String("kms-region", "", "KMS region")
	flags.Lookup("backend").Usage = "one of: " + linkedBackends()
}
```

The options struct carries the same set as `opts.FlagSet`. The run and pre-run functions read a hook-added value from it, and ask whether the user set a flag:

```go
func RunSign(ctx context.Context, props *props.Props, opts *SignOptions, args []string) error {
	region, err := opts.FlagSet.GetString("kms-region")
	if err != nil {
		return err
	}

	if opts.FlagSet.Changed("public-key") {
		// Set by the user, even when set to its default.
	}
	// ...
}
```

A hook-added flag appears in help, in completion, in the command's MCP tool schema and as a config layer, like a declared one. These limits come with it:

- **Its config key is its name with dots for dashes.** A hook-added `--log-level` would set the key `log.level`, so pick a name that is not already a key.
- **A name the root already has as a persistent flag shadows the root's flag** on this command, with no error. A name the command itself already has panics when the tool starts.
- **It can't be in a manifest flag group** (`mutually_exclusive`, `required_together`). Check such a rule in the run.
- **A persistent pre-run sees its own command's set.** When `PersistentPreRun<Name>` runs for a child, `opts.FlagSet` is still the ancestor's set. `Lookup(name).Changed` is right for the ancestor's persistent flags. `Visit` sees nothing, and the child's own flags are not in it.
- **A pure group keeps its hook.** Its flags are accepted on the group's own command line, and nothing reads them until you write a run.
- **No declared flag may be stored in the field `FlagSet`.** A flag named `flag-set`, the command's own or inherited, is refused while the hook is on, and adding a persistent one to an ancestor is refused too. An ancestor's flag that is not persistent is fine.

Leaving `--flags-hook` out of a later `generate command` turns the hook off and leaves your `Flags<Name>` function in `main.go`. Delete the function, and any use of `opts.FlagSet`, yourself.

### 5. Command Protection 🛡️

Protect a command when you want to keep its files exactly as you write them, `cmd.go` included:

```bash
gtb generate command protect path/to/command
```

That adds one rule, `pkg/cmd/path/to/command/*`, to [`.gtb/ignore`](../configure-generator-ignore.md). From then on:

- `regenerate project` leaves the files in that folder alone, `--force` and `--overwrite allow` included.
- `generate command` over it, `generate add-flag`, `annotate`, `enable mcp` and `disable mcp` are refused before they change anything.
- A new subcommand is still wired into the protected `cmd.go`, or it would be missing from your CLI. Use `gtb ignore seal` to stop that too.
- Its subcommands aren't covered. Protect each one you want to keep.

To let gtb rewrite the command again, remove the rule:

```bash
gtb generate command unprotect path/to/command
```

You can do both while generating:

```bash
gtb generate command -n critical-cmd --protected          # generate, then add the rule
gtb generate command -n critical-cmd --protected=false    # remove the rule, then generate
```

### 6. Dry-Run Mode 🔍

Want to preview what `generate command` will do before it writes anything? Use the `--dry-run` flag:

```bash
gtb generate command -n my-command --dry-run
```

This shows you:

- **Files to create**: New files that would be generated, with their paths listed.
- **Files to modify**: Existing files that would change, with a unified diff showing exactly what would be different.

Dry-run mode runs the full generation pipeline without writing to your project. The only step skipped is AI-powered documentation generation, since that requires an API call.

!!! tip "Use with regenerate too"
    The `--dry-run` flag is also available on `regenerate project` and `generate skeleton`. See the [Regeneration](../../explanation/components/cli/commands/regenerate.md) and [Skeleton](scaffold-project.md) docs for details.

### 7. Command Safety & Manual Edits 🛡️

The generator is designed to manage the lifecycle of your `cmd.go` files (boilerplate) while you own the `main.go` files (logic).

**What if I edit `cmd.go` manually?**

If you modify a generated `cmd.go` file (e.g., to add a quick flag or change a description manually), the generator will detect this deviation on the next run.

1.  **Hash Verification**: The generator stores a hash of the generated content in `manifest.yaml`.
2.  **Change Detection**: On regeneration, it compares the current file's hash against the stored hash.
3.  **Conflict Resolution**:
    - If a manual change is detected, the generator will **pause and prompt** you: "The file cmd.go has been modified... Do you want to overwrite it?"
    - You can choose `No` to keep your changes (stalling the generator for that file) or `Yes` to overwrite them with the standard boilerplate.

**Bypassing the Check**:
If you are sure you want to overwrite manual changes (e.g., in a CI/CD pipeline or during a refactor), use the `--force` flag:

```bash
gtb generate command -n my-cmd --force
```

### AI-Powered Script Conversion or Prompting

You can use the AI to either convert an existing script (bash, python, etc.) to Go, or implement functionality from a text description.

<video controls autoplay loop muted playsinline width="100%">
  <source src="../../tapes/prompt-demo.mp4" type="video/mp4">
</video>

-   `--script string`: Path to a script to convert.
-   `--prompt string`: Natural language description or path to a file containing the description.

```bash
gtb generate command -n convert --script "./my-script.py" --provider gemini
```

`--script` and `--prompt` are themselves the ask for a model, so they need no `--ai`, and the run's docs page is model-written too. They cannot be combined with `--no-ai`.

This feature uses an **Autonomous Agent** to convert your logic into idiomatic Go and runs a self-healing verification loop to ensure the code is production-ready.

Check out the dedicated [AI Script Conversion](convert-scripts-to-go.md) page for more details on how this works!

## Handling Generation Errors

While we strive for perfection, things can go wrong. Here's how to handle common scenarios:

### 1. "Command is protected"
A `.gtb/ignore` rule covers the command's `cmd.go`, and the error names it. Nothing was changed.

- **The rule is `pkg/cmd/<path>/*`**: run `gtb generate command unprotect <path>`, or generate with `--protected=false`.
- **It is any other rule**: run `gtb ignore remove '<rule>'`.

### 2. Linting Failures
`generate command` doesn't run the linter. Run `golangci-lint run` in your project root to see what it makes of your
code and gtb's.

For more detailed help, see the [Troubleshooting Guide](../../development/troubleshooting.md).

## Resolving Name Ambiguities

If you have two commands with the same name in different branches, use path-based targeting for the `--parent` flag:

- `--parent /cat`: Targets the 'cat' command directly under root.
- `--parent dog/cat`: Targets the 'cat' command that is a child of 'dog'.

### 8. Positional Arguments 🎯

Cobra provides excellent support for validating positional arguments, and we've exposed that directly in the generator.

You can specify validation rules using the `--args` flag:

```bash
# Require exactly one argument
gtb generate command -n echo --args "ExactArgs(1)"

# Require at least one argument
gtb generate command -n delete --args "MinimumNArgs(1)"

# Allow any arguments
gtb generate command -n run --args "ArbitraryArgs"
```

The generator accepts these validators, here and as `args` in the manifest, and refuses any other value:

- `NoArgs`: The command accepts no arguments.
- `ArbitraryArgs`: The command accepts any arguments.
- `OnlyValidArgs`: The command accepts only the arguments listed in its `ValidArgs`.
- `MinimumNArgs(int)`: The command accepts at least N arguments.
- `MaximumNArgs(int)`: The command accepts at most N arguments.
- `ExactArgs(int)`: The command accepts exactly N arguments.
- `RangeArgs(int, int)`: The command accepts at least the first number of arguments and at most the second.

#### Name the arguments

A validator says how many arguments there are, not what they mean, so the usage line says `<arg>`. Name them with `--arg-name`, once for each argument, in order:

```bash
gtb generate command -n copy --args "ExactArgs(2)" --arg-name src --arg-name dst
# Usage: mytool copy <src> <dst> [flags]
```

The names appear in `--help` and, for a command on the [MCP surface](expose-mcp-server.md), in what an assistant is told about its arguments. They change nothing about how arguments are checked.

- You can name fewer arguments than there are. The rest keep their placeholder: `<src> <arg2>`.
- An open-ended list takes one name: `--args ArbitraryArgs --arg-name file` gives `[file...]`. `MinimumNArgs(1)` takes two, one for the required argument and one for the rest.
- A name starts with a lower-case letter and holds only lower-case letters, digits, hyphens and underscores. `arg`, `arg1` and so on, `args`, `more`, `flags` and `command` are refused, because they already mean something in a usage line.

To change the names, run the command again with `--arg-name`, which replaces the whole list, or edit `arg_names` in `.gtb/manifest.yaml` and run `gtb regenerate project`. To remove them, run `generate command` again with `--clear-arg-names`.

!!! warning "Don't take a secret as an argument"
    An argument lands in shell history and in the process list, whatever it's called. Read a key or token from an environment variable or the keychain instead. See [Configure credentials](../configure-credentials.md).

## Documentation Magic

Every time you generate a command, the CLI writes its reference page at `docs/reference/cli/your-command.md` (Diátaxis layout).

- **Boilerplate by default**: the page is deterministic boilerplate and no model is called, unless something asked for one. `ai.provider` in your config only picks the model.
- **AI Generation**: pass `--ai` (for example `gtb generate --ai command ...`), record `generator.ai: true` in the project's manifest with `gtb set generator.ai true`, or put `generator.ai: true` in your own `~/.gtb/config.yaml` to make it your default. The generator then reads your `main.go` and has the model write the page. `--no-ai` refuses for one run. [When gtb calls a model](../../explanation/components/cli/generator.md#when-gtb-calls-a-model) has the full order.
- **Fallback**: If AI generation fails (e.g., due to API issues), it falls back to a clean boilerplate.
- **Updates**: `gtb regenerate project --update-docs` rewrites existing pages with a model. The flag is the ask, so it calls a model even though a plain regenerate does not.

This ensures your users always have up-to-date, high-quality information about your tool's capabilities.

## Annotated Code Examples

To help you understand the separation of concerns, here's what the generated code looks like.

### 1. The Registration File (`cmd.go`)

**DO NOT EDIT THIS FILE.** It handles all the wiring for Cobra.

```go
package greet

// ... imports ...

type greetOptions struct {
    Name string // Flag variable defined here
}

func NewCmdGreet(props *props.Props) *cobra.Command {
    opts := &greetOptions{}

    // Register assets if they exist
    props.Assets.Add(&assets)

    cmd := &cobra.Command{
        Use:   "greet",
        Short: "Say hello",
        Run: func(cmd *cobra.Command, args []string) {
            // Passes control to your logic in main.go
            props.ErrorHandler.Fatal(RunGreet(cmd.Context(), props, opts, args), "failed to run greet")
        },
    }

    // Flags are automatically wired up to the options struct
    cmd.Flags().StringVar(&opts.Name, "name", "", "Name to greet")
    return cmd
}
```

### 2. The Implementation File (`main.go`)

**THIS IS YOUR FILE.** This is where your code lives.

```go
package greet

import (
    "context"
    "gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func RunGreet(ctx context.Context, props *props.Props, opts *greetOptions, args []string) error {
    // Access your flags via the opts struct
    props.Logger.Info("Hello!", "name", opts.Name)
    return nil
}
```

This cleaner separation means you can focus purely on the business logic of your command without worrying about CLI framework details. Happy coding! 🚀
