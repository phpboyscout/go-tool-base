@generator @integration
Feature: MCP command exposure gating
  A command is on the MCP tool surface only when it is enabled. gtb enable
  mcp puts a command on and gtb disable mcp takes it off. A generated command
  records its decision as mcp_enabled and has its cmd.go re-rendered to match.
  CLI behaviour is unaffected; only the MCP surface is gated.

  A command gtb did not generate (a built-in, or one attached from a module)
  has no cmd.go to mark, so its path goes on properties.mcp.enable or
  properties.mcp.withhold and into the root's props.Tool.MCP.

  Covers https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0089-mcp-command-exposure-gating
  https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0213-a-tool-can-withhold-any-command-from-mcp
  and https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0232-mcp-exposure-is-opt-in.

  Scenario: a generated command is off until it is enabled
    Given a gtb project with a "post" command
    Then the project manifest does not contain "mcp_enabled"
    When I run gtb in the project with "enable mcp post"
    Then the project exit code is 0
    And the generated "pkg/cmd/post/cmd.go" file contains "setup.IncludeInMCP(cmd)"
    And the project manifest contains "mcp_enabled: true"

  Scenario: disable mcp takes an enabled command off the MCP surface
    Given a gtb project with a "post" command
    When I run gtb in the project with "enable mcp post"
    And I run gtb in the project with "disable mcp post"
    Then the project exit code is 0
    And the generated "pkg/cmd/post/cmd.go" file does not contain "MCP(cmd)"
    And the project manifest contains "mcp_enabled: false"

  Scenario: generate command puts a command on the surface only when asked
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name post --short posts"
    And I run gtb in the project with "generate command --name status --short state --mcp-enabled"
    Then the project exit code is 0
    And the generated "pkg/cmd/post/cmd.go" file does not contain "MCP(cmd)"
    And the generated "pkg/cmd/status/cmd.go" file contains "setup.IncludeInMCP(cmd)"

  Scenario: generate project and regenerate project take the surface as flags
    Given I generate a gtb project with the flags "--mcp-enable update --mcp-withhold doctor"
    Then the generated "pkg/cmd/root/cmd.go" file contains 'Enable:   []string{"update"}'
    And the generated "pkg/cmd/root/cmd.go" file contains 'Withhold: []string{"doctor"}'
    When I run gtb in the project with "generate command --name post --short posts"
    And I run gtb in the project with "regenerate project --overwrite allow --mcp-enable post --mcp-enable doctor"
    Then the project exit code is 0
    And the generated "pkg/cmd/post/cmd.go" file contains "setup.IncludeInMCP(cmd)"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "Withhold:"

  Scenario: a hand-edited command named first does not cost a later one its subcommands
    # Issue #167: given several paths, the first cmd.go kept as hand-edited
    # left every later parent re-rendered without its subcommands.
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name hook --short hooks"
    And I run gtb in the project with "generate command --name worklist --short worklists"
    And I run gtb in the project with "generate command --name list --parent worklist --short list-them"
    And I hand-edit the generated "pkg/cmd/hook/cmd.go" file
    And I run gtb in the project with "enable mcp hook worklist"
    Then the project exit code is not zero
    And the project output contains "1 command(s) put on"
    And the project output contains "run gtb enable mcp hook --overwrite allow"
    And the generated "pkg/cmd/hook/cmd.go" file contains "hand-edited, do not clobber"
    And the generated "pkg/cmd/worklist/cmd.go" file contains "setup.IncludeInMCP(cmd)"
    And the generated "pkg/cmd/worklist/cmd.go" file contains "Register(list.NewCmdList"

  Scenario: a kept cmd.go fails the command, and the same command with overwrite applies it
    # Issue #174: the run ended in success with the command's change not applied.
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name post --short posts"
    And I hand-edit the generated "pkg/cmd/post/cmd.go" file
    And I run gtb in the project with "enable mcp post"
    Then the project exit code is not zero
    And the project manifest contains "mcp_enabled: true"
    And the project output does not contain "command(s) put on"
    When I run gtb in the project with "enable mcp post --overwrite allow"
    Then the project exit code is 0
    And the generated "pkg/cmd/post/cmd.go" file contains "setup.IncludeInMCP(cmd)"
    When I hand-edit the generated "pkg/cmd/post/cmd.go" file
    And I run gtb in the project with "disable mcp post"
    Then the project exit code is not zero
    And the project output contains "run gtb disable mcp post --overwrite allow"
    When I run gtb in the project with "disable mcp post --overwrite allow"
    Then the project exit code is 0
    And the generated "pkg/cmd/post/cmd.go" file does not contain "MCP(cmd)"

  Scenario: a path on the list does not cost a hand-edited command its edit
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name hook --short hooks"
    And I hand-edit the generated "pkg/cmd/hook/cmd.go" file
    And I run gtb in the project with "disable mcp hook sign --overwrite deny"
    Then the project exit code is not zero
    And the project output contains "Changed by path: sign."
    And the generated "pkg/cmd/hook/cmd.go" file contains "hand-edited, do not clobber"

  Scenario: an ignored root fails a listed path until the root carries it
    Given a freshly generated gtb project
    When I run gtb in the project with "ignore add pkg/cmd/root/cmd.go"
    And I run gtb in the project with "disable mcp sign"
    And I run gtb in the project with "disable mcp sign"
    Then the project exit code is not zero
    And the project output does not contain "Already off"
    When I run gtb in the project with "ignore remove pkg/cmd/root/cmd.go"
    And I run gtb in the project with "disable mcp sign"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains 'Withhold: []string{"sign"}'

  Scenario: an ignored cmd.go is refused whatever the overwrite mode
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name post --short posts"
    And I run gtb in the project with "ignore add pkg/cmd/post/cmd.go"
    And I run gtb in the project with "enable mcp post --overwrite allow"
    Then the project exit code is not zero
    And the project output contains "gtb ignore remove 'pkg/cmd/post/cmd.go'"
    And the project manifest does not contain "mcp_enabled: true"
    And the generated "pkg/cmd/post/cmd.go" file does not contain "IncludeInMCP"

  Scenario: an attached command is withheld by path
    Given a freshly generated gtb project
    When I run gtb in the project with "disable mcp sign vault/seal"
    Then the project exit code is 0
    And the project output contains "Changed by path: sign, vault/seal."
    And the project output contains "mcp tools"
    And the project manifest contains "withhold:"
    And the generated "pkg/cmd/root/cmd.go" file contains 'Withhold: []string{"sign", "vault/seal"}'

  Scenario: a withheld path survives a regenerate, and enable mcp puts it on
    Given a freshly generated gtb project
    When I run gtb in the project with "disable mcp sign vault/seal"
    And I run gtb in the project with "regenerate project --overwrite allow"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains 'Withhold: []string{"sign", "vault/seal"}'
    When I run gtb in the project with "enable mcp sign"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains 'Withhold: []string{"vault/seal"}'
    And the generated "pkg/cmd/root/cmd.go" file contains 'Enable:   []string{"sign"}'
    When I run gtb in the project with "enable mcp vault/seal"
    Then the project exit code is 0
    And the project manifest does not contain "withhold"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "Withhold"

  Scenario: a built-in outside the default set is enabled by path
    Given a freshly generated gtb project
    When I run gtb in the project with "enable mcp update"
    Then the project exit code is 0
    And the project manifest contains "enable:"
    And the generated "pkg/cmd/root/cmd.go" file contains 'Enable: []string{"update"}'
    When I run gtb in the project with "disable mcp update"
    Then the project exit code is 0
    And the project manifest does not contain "enable:"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "MCPConfig"

  Scenario: a default built-in is turned off by withholding it
    Given a freshly generated gtb project
    When I run gtb in the project with "disable mcp doctor"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains 'Withhold: []string{"doctor"}'

  Scenario: a built-in of a feature the project does not select is refused
    Given a freshly generated gtb project
    When I run gtb in the project with "enable mcp config/set"
    Then the project exit code is not zero
    And the project output contains "gtb enable config"
    And the project manifest does not contain "enable:"

  Scenario: turning a parent off leaves its children, and --subtree takes them too
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name deploy --short ships"
    And I run gtb in the project with "generate command --name status --parent deploy --short says"
    And I run gtb in the project with "enable mcp --subtree deploy"
    Then the project exit code is 0
    And the generated "pkg/cmd/deploy/cmd.go" file contains "setup.IncludeInMCP(cmd)"
    And the generated "pkg/cmd/deploy/status/cmd.go" file contains "setup.IncludeInMCP(cmd)"
    When I run gtb in the project with "disable mcp deploy"
    Then the project exit code is 0
    And the project output contains "Still on: deploy/status."
    And the generated "pkg/cmd/deploy/status/cmd.go" file contains "setup.IncludeInMCP(cmd)"
    When I run gtb in the project with "disable mcp --subtree deploy"
    Then the project exit code is 0
    And the generated "pkg/cmd/deploy/status/cmd.go" file does not contain "setup.IncludeInMCP(cmd)"

  Scenario: a path under a withheld command cannot be exposed on its own
    Given a freshly generated gtb project
    When I run gtb in the project with "disable mcp keys"
    And I run gtb in the project with "enable mcp keys/publish"
    Then the project exit code is not zero
    And the project output contains "keys/publish is under keys"
    And the project manifest contains "withhold:"
