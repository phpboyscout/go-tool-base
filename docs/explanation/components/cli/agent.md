---
title: Agent Package
description: The Autonomous Repair Agent architecture for self-healing code generation.
date: 2026-02-16
tags: [components, internal, agent, ai, repair]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Agent Package

The `cli/pkg/agent` package defines the capabilities and environment for the **Autonomous Repair Agent**. This agent is responsible for the self-healing code generation feature, where AI-generated code is iteratively fixed until it compiles and passes tests.

## Overview

When the user runs `generate command --script` or `--prompt`, an AI loop is initiated. This loop allows the LLM (Large Language Model) to act as a developer working in your project. The `agent` package defines the **Tools** available to this developer.

## Available Tools

The agent has no shell. It works through the fixed set of tools in `tools.go`.

!!! warning "This is not a sandbox"
    The agent can write a new test and run it with `go_test`. That test is
    ordinary Go code: it runs as you, with your environment variables, your files
    and your network. Only give `--script` and `--prompt` text you trust, and use
    an AI provider you trust. To keep the run away from your own account, run it in
    a container or on a CI machine with no credentials.

| Tool Name | Purpose | Implementation Details |
| :--- | :--- | :--- |
| `list_dir` | Explore the project structure | Lists files in the project. |
| `tree` | See the whole layout | Lists the project's files in one call. |
| `read_file`, `read_files` | Read code content | Returns one file, or several in one call, to the LLM context. |
| `write_file` | Create or update code | Writes a file this run wrote, or a new one. Any other file is [asked about first](#which-files-it-may-change). |
| `go_build` | Verify compilation | Runs `go build ./...` and captures `stderr`. |
| `go_test` | Verify functionality | Runs `go test ./...` and captures output. |
| `go_get` | Fix dependencies | Runs `go get <package>` to resolve missing imports. Refused when `go.mod` or `go.sum` is sealed in `.gtb/ignore`, as is `go_mod_tidy`. |
| `golangci_lint` | Enforce standards | Runs the project's linter configuration. It reports and never fixes. |
| `query_user` | Settle a design choice | Asks the person at the terminal. Only offered when there is one. |

## The Repair Loop

The repair process follows a **ReAct (Reason + Act)** pattern:

1.  **Draft**: The initial generation is written to the filesystem.
2.  **Verify**: The agent runs `go_build` and `go_test`.
3.  **Analyze**: If verification fails, the agent reads the error logs (compiler errors, test failures).
4.  **Reason**: The agent determines the root cause (e.g., "undefined variable", "import missing").
5.  **Act**: The agent calls `write_file` to patch the code or `go_get` to add a dependency.
6.  **Loop**: Steps 2-5 repeat until success or the step limit is reached (20, or what `--max-steps` says).

## Integration with Generator

The `cli/pkg/generator` package orchestrates this agent.

1.  `ai.go` and `commands.go` create the chat client.
2.  `verifier/agent.go` registers the tools, scoped to the project root, and sends the prompt.
3.  The chat client runs the loop, calling the tools until the model answers `SUCCESS` or `FAILURE`.

### Which files it may change

The repair step follows the same file rules as the rest of the run.

| File | What happens |
| :--- | :--- |
| One this run wrote | The agent can rewrite it. |
| One that doesn't exist yet | The agent can create it. |
| Any other file, including a `main.go` or docs page that was already there | You're asked first, and the file is kept if nobody can answer. |
| One a `.gtb/ignore` rule covers | Refused, whatever the flags. |
| Anything under `.gtb` or `.git` | Refused, whatever the flags. |

`--force` and `--overwrite allow` answer yes only for a file gtb has a recorded
hash for. `--overwrite deny` keeps every file the run didn't write. After a
refusal the agent is told why, so it can fix the problem in another file or
report what you need to change.

### Security Strategy: File Paths

The file tools only accept paths under a `basePath` (typically the project root). The `ensurePathAllowed` helper enforces this, which prevents directory traversal attacks (`../`). Code the agent runs with `go_test` isn't held to it.

It makes both paths absolute and resolves every symlink in them before it
compares them, so a link inside the project that points outside it is refused.

### Security Strategy: Subprocess Output Redaction

Every `go_build` / `go_test` / `go_get` / `golangci_lint` failure folds the
subprocess's combined output into the error that the ReAct loop hands back
to the AI provider. That output is first passed through `truncateOutput`,
which:

- caps the retained text to a head + tail window (50 lines each) so a noisy
  build can't flood the model context, and
- routes the retained window through `redact.String` from go/redact, so a credential
  echoed by a tool (an `Authorization:` header, a `user:pass@host` URL, a
  `sk-`/`ghp_`/`AIza` token) is scrubbed **before** it can leave the
  process for a third-party AI endpoint.

### Security Strategy: go_get Argument Validation

`go_get` validates its `package` argument against
`^[a-zA-Z0-9_./@][a-zA-Z0-9_\-./@]*$` before exec. The leading character
class deliberately excludes `-`, so a value can never be mistaken for a
flag and injected into the `go get` subprocess (e.g. `-modcacherw` or a
future value-carrying flag). A rejected value returns
`ErrInvalidPackageName`.

## Adding a tool

A tool is a function in `cli/pkg/agent` that returns a `chat.Tool` from
[go/chat](https://chat.go.phpboyscout.uk). It takes the filesystem and the
project root, and holds every path it's given to that root. This one counts the
lines in a file:

```go
// CountLinesTool returns a tool that counts the lines in a file.
func CountLinesTool(afs afero.Fs, basePath string) gochat.Tool {
	return gochat.Tool{
		Name:        "count_lines",
		Description: "Counts the lines in the file at the given path.",
		Parameters: jsonschema.Reflect(struct {
			Path string `json:"path" jsonschema:"description=The absolute path to the file"`
		}{}),
		Handler: func(_ context.Context, args json.RawMessage) (any, error) {
			var params struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(args, &params); err != nil {
				return nil, errors.Wrap(err, "invalid arguments")
			}

			resolvedPath, err := ensurePathAllowed(afs, basePath, params.Path)
			if err != nil {
				return nil, err
			}

			content, err := afero.ReadFile(afs, resolvedPath)
			if err != nil {
				return nil, errors.Wrap(err, "failed to read file")
			}

			return bytes.Count(content, []byte("\n")), nil
		},
	}
}
```

Then add it to the list in `VerifyAndFix`, in `cli/pkg/generator/verifier/agent.go`:

```go
tools := []gochat.Tool{
	agent.ReadFileTool(v.props.FS, projectRoot),
	// ...
	agent.CountLinesTool(v.props.FS, projectRoot),
}
```

Three things to keep to:

- **Return an error the model can act on.** The loop hands it back as the tool's
  result, so "failed to read file: no such file" lets the model try another path.
- **Write files only through the `FileWriter` the verifier passes in.** It applies
  the [file rules above](#which-files-it-may-change).
- **Pass subprocess output through `truncateOutput`.** It shortens the output and
  removes credentials before the model sees them.

!!! note "What the tools limit"
    The tools decide which files the agent edits directly. They don't limit what a test it writes can do when `go_test` runs it.
