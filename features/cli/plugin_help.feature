@cli @plugins
Feature: Help and completion for a plugin's commands
  A plugin's commands appear in the tool's help and shell completion as if
  built in. Both read the command tree recorded when the plugin was trusted,
  so neither launches the plugin (spec 0223 D31, D45, D50).

  Background:
    Given the gtb binary is built
    And an empty config directory
    And the tool is built with a test plugin key
    And the noddy plugin is installed signed by the plugin key

  Scenario: Help for a trusted plugin lists its commands
    Given I run gtb with "plugin trust noddy"
    When I run gtb with "noddy --help"
    Then the exit code is 0
    And stdout contains "gtb noddy [command]"
    And stdout contains "echo"

  Scenario: Help for one of a plugin's commands shows its flags
    Given I run gtb with "plugin trust noddy"
    When I run gtb with "noddy echo --help"
    Then the exit code is 0
    And stdout contains "--shout"

  Scenario: Help for a plugin never trusted says how to trust it
    When I run gtb with "noddy --help"
    Then the exit code is 0
    And stdout contains "gtb plugin trust noddy"

  Scenario: Completion offers a trusted plugin's commands
    Given I run gtb with "plugin trust noddy"
    When I run gtb bare with "__complete noddy e"
    Then the exit code is 0
    And stdout contains "echo"

  Scenario: Completion offers nothing beneath a plugin never trusted
    When I run gtb bare with "__complete noddy e"
    Then the exit code is 0
    And stdout does not contain "echo"
