@cli @smoke
Feature: CLI Telemetry Command
  Users can opt in or out of pseudonymous usage telemetry.

  Background:
    Given the gtb binary is built

  Scenario: Telemetry is disabled by default
    When I run gtb with "telemetry status"
    Then the exit code is 0
    And stdout contains "disabled"

  Scenario: Enable telemetry
    When I run gtb with "telemetry enable"
    Then the exit code is 0
    And stdout contains "Telemetry enabled"
    When I run gtb with "telemetry status"
    Then the exit code is 0
    And stdout contains "enabled"

  Scenario: Disable telemetry after enabling
    When I run gtb with "telemetry enable"
    And I run gtb with "telemetry disable"
    Then the exit code is 0
    And stdout contains "Telemetry disabled"
    When I run gtb with "telemetry status"
    Then the exit code is 0
    And stdout contains "disabled"

  Scenario: Disable telemetry discards pending events
    When I run gtb with "telemetry enable"
    And I run gtb with "telemetry disable"
    Then stdout contains "All pending events have been discarded"

  Scenario: Status shows machine ID
    When I run gtb with "telemetry status"
    Then the exit code is 0
    And stdout contains "Machine ID:"

  Scenario: Reset clears local data and disables telemetry
    When I run gtb with "telemetry enable"
    And I run gtb with "telemetry reset"
    Then the exit code is 0
    And stdout contains "Local telemetry data cleared"
    When I run gtb with "telemetry status"
    Then stdout contains "disabled"

  Scenario: Help flag shows usage
    When I run gtb with "telemetry --help"
    Then the exit code is 0
    And stdout contains "Manage opt-in pseudonymous usage analytics"

  Scenario: Status names the variable that makes telemetry local-only
    When I run gtb with "telemetry enable"
    And I set environment variable "TELEMETRY_LOCAL" to "true"
    And I run gtb with "telemetry status"
    Then the exit code is 0
    And stdout contains "Telemetry: enabled (local-only)"
    And stdout contains "Local-only turned on by: TELEMETRY_LOCAL"

  Scenario: A local-only value that is not a boolean keeps events on the machine
    When I run gtb with "telemetry enable"
    And I set environment variable "TELEMETRY_LOCAL" to "yes"
    And I run gtb with "telemetry status"
    Then the exit code is 0
    And stdout contains "Telemetry: enabled (local-only)"
    And stderr contains "TELEMETRY_LOCAL is neither true nor false"

  Scenario: Status is available as JSON
    When I run gtb with "telemetry status --output json"
    Then the exit code is 0
    And stdout is valid JSON
    And the JSON field "status" equals "success"
    And the JSON field "command" equals "telemetry status"
    And the JSON field "data.machine_id" is not empty
    And the JSON field "data.backend" is not empty

  Scenario: Turning telemetry off holds beside a trusted project file that turns it on
    Given a project-local config file with:
      """
      telemetry:
        enabled: true
      """
    When I run gtb in the project directory with "telemetry enable"
    And I run gtb in the project directory with "config trust"
    And I run gtb in the project directory with "telemetry disable"
    Then the exit code is 0
    And stdout contains "Telemetry disabled"
    And stdout contains "off there as well"
    And stdout contains "no longer trusted"
    And stdout contains "gtb config trust"
    And the file ".gtb.yaml" in the project directory contains "enabled: false"
    When I run gtb in the project directory with "telemetry status"
    Then stdout contains "Telemetry: disabled"

  Scenario: Turning telemetry on never changes a project file that keeps it off
    Given a project-local config file with:
      """
      telemetry:
        enabled: false
      """
    When I run gtb in the project directory with "config trust"
    And I run gtb in the project directory with "telemetry enable"
    Then the exit code is 0
    And stdout contains "telemetry is still off here"
    And stdout contains "never changes a project file"
    And stdout does not contain "Telemetry enabled."
    And the file ".gtb.yaml" in the project directory contains "enabled: false"

  Scenario: Turning telemetry off leaves a trusted project file that doesn't set it trusted
    Given a project-local config file with:
      """
      log:
        level: debug
      """
    When I run gtb in the project directory with "config trust"
    And I run gtb in the project directory with "telemetry disable"
    Then the exit code is 0
    And stdout contains "Telemetry disabled"
    And stdout does not contain "no longer trusted"
