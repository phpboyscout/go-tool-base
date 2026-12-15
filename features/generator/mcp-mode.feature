@generator @integration @annotations
Feature: MCP publication mode
  A generated tool publishes its commands over MCP compactly by default: three
  discovery tools, whatever the size of the command tree. A project that wants
  one native tool per command sets the mcp feature's mode option to direct,
  which the generator renders into props.Tool.MCP so the built binary carries
  the decision without reading the manifest. The mode survives regeneration
  and reconstructs from the code. A manifest that still sets the old
  properties.mcp.mode is refused with the way to move it.

  Covers https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0201-gtb-consumes-go-mcp (D3)
  and https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0227-a-feature-describes-its-own-scaffold (D8).

  Scenario: a fresh project says nothing about the mode, which is compact
    Given a freshly generated gtb project
    Then the project manifest does not contain "options:"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "MCPConfig"

  Scenario: the direct mode renders the Tool field and survives regenerate
    Given a freshly generated gtb project
    When I run gtb in the project with "set features.mcp.mode direct"
    Then the project exit code is 0
    And the project manifest contains "mode: direct"
    And the generated "pkg/cmd/root/cmd.go" file contains "props.MCPConfig{Mode: props.MCPDirect}"
    When I run gtb in the project with "regenerate project"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains "props.MCPConfig{Mode: props.MCPDirect}"
    When I run gtb in the project with "regenerate manifest"
    Then the project exit code is 0
    And the project manifest contains "mode: direct"

  Scenario: a lost manifest recovers the mode from the root
    Given a freshly generated gtb project
    When I run gtb in the project with "set features.mcp.mode direct"
    And I delete the generated ".gtb/manifest.yaml" file
    And I run gtb in the project with "regenerate manifest"
    Then the project exit code is 0
    And the project manifest contains "mode: direct"

  Scenario: the compact mode returns to the default rendering
    Given a freshly generated gtb project
    When I run gtb in the project with "set features.mcp.mode direct"
    And I run gtb in the project with "set features.mcp.mode compact"
    Then the project exit code is 0
    And the project manifest does not contain "options:"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "MCPConfig"

  Scenario: the old mode path and flag are gone
    Given a freshly generated gtb project
    When I run gtb in the project with "set mcp.mode direct"
    Then the project exit code is not zero
    When I generate a gtb project with the flags "--mcp-mode direct"
    Then the project exit code is not zero

  Scenario: a manifest that still sets properties.mcp.mode is refused
    Given a freshly generated gtb project
    And the project manifest sets the old properties.mcp.mode to "direct"
    When I run gtb in the project with "regenerate project"
    Then the project exit code is not zero
    And the project output contains "properties.mcp.mode"
    And the project output contains "gtb set features.mcp.mode direct"
