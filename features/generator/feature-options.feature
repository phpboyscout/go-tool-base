@generator @integration
Feature: Feature options
  A feature may take options, each with a closed set of choices. They are
  recorded on the feature's entry in properties.features, only where they
  differ from the default, and the feature's scaffold is rendered at those
  values. Disabling the feature keeps its options for when it is enabled again.

  Covers https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0227-a-feature-describes-its-own-scaffold (D6).

  Scenario: generate records an option and renders it
    When I generate a gtb project with the flags "--feature-option mcp.mode=direct"
    Then the project exit code is 0
    And the project manifest contains "mode: direct"
    And the generated "pkg/cmd/root/cmd.go" file contains "props.MCPConfig{Mode: props.MCPDirect}"

  Scenario: generate refuses an option for a feature the project leaves off
    When I generate a gtb project with the flags "--features update --feature-option mcp.mode=direct"
    Then the project exit code is not zero
    And the project output contains "only for a feature the project enables"

  Scenario: set, get and unset address one option
    Given a freshly generated gtb project
    When I run gtb in the project with "set features.mcp.mode direct"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains "props.MCPConfig{Mode: props.MCPDirect}"
    When I run gtb in the project with "get features.mcp.mode"
    Then the project output contains "direct"
    When I run gtb in the project with "unset features.mcp.mode"
    Then the project exit code is 0
    And the project manifest does not contain "options:"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "MCPConfig"

  Scenario: a value outside the choices is refused and nothing changes
    Given a freshly generated gtb project
    When I run gtb in the project with "set features.mcp.mode sideways"
    Then the project exit code is not zero
    And the project manifest does not contain "options:"

  Scenario: disabling a feature keeps its options
    Given a freshly generated gtb project
    When I run gtb in the project with "set features.mcp.mode direct"
    And I run gtb in the project with "disable mcp"
    Then the project exit code is 0
    And the project manifest contains "mode: direct"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "MCPConfig"
    When I run gtb in the project with "enable mcp"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains "props.MCPConfig{Mode: props.MCPDirect}"
