@cli @integration
Feature: Keys a project file may never set
  A tool can declare config keys that no project-local file may set, trusted
  or not, so a committed ".gtb.yaml" can never acquire a secret. The key
  still comes from the user's own config. The e2e binary keeps accounts.**
  out of project files (spec 0231).

  Background:
    Given the gtb binary is built

  Scenario: A trusted project file's covered key is ignored, its other keys apply
    Given a project-local config file with:
      """
      accounts:
        github:
          user: planted
      log:
        level: debug
      """
    When I run gtb in the project directory with "config trust"
    Then the exit code is 0
    And stdout contains "never reads these from a project file, trusted or not: accounts.**"
    When I run gtb in the project directory with "config get log.level"
    Then the exit code is 0
    And stdout equals "debug"
    And stderr contains "trust does not admit them"
    When I run gtb in the project directory with "config get accounts.github.user"
    Then stderr contains "not found"

  Scenario: config set writes a covered key to the user's config, not the trusted project file
    Given a project-local config file with:
      """
      log:
        level: debug
      """
    When I run gtb in the project directory with "config trust"
    Then the exit code is 0
    When I run gtb in the project directory with "config set accounts.github.user octocat"
    Then the exit code is 0
    And stderr contains "keeps it out of project-local config files"
    When I run gtb in the project directory with "config get accounts.github.user"
    Then the exit code is 0
    And stdout equals "octocat"
    And stderr does not contain "trust does not admit them"
