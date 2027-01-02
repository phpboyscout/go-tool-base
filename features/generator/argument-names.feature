@generator @integration
Feature: A generated command names its positional arguments
  A validator says how many arguments a command takes, never what they mean.
  Named arguments show in the built tool's --help and in what its MCP server
  tells an assistant (spec 0229).

  Background:
    Given a freshly generated gtb project

  Scenario: The names reach the built tool's help and its MCP catalogue
    When I run gtb in the project with "generate command --name activate --short Activate --args RangeArgs(1,2) --arg-name key --arg-name site --mcp-enabled"
    Then the project exit code is 0
    And the project manifest contains "arg_names:"
    When I run gtb in the project with "set features.mcp.mode direct"
    And I build the generated project
    And I run the built tool with "activate --help"
    Then the project output contains "activate <key> [site] [flags]"
    When I run the built tool with "mcp tools --output mcp.json"
    Then the project exit code is 0
    And the generated "mcp.json" file contains "\u003ckey\u003e [site]"

  Scenario: A name with no argument to label is refused
    When I run gtb in the project with "generate command --name activate --short Activate --args NoArgs --arg-name key"
    Then the project exit code is 1
    And the project output contains "key"
    And the generated "pkg/cmd/activate/cmd.go" file does not exist
