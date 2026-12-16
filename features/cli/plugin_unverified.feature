@cli @plugins
Feature: A tool built with plugin verification off
  A tool built with verification off runs a plugin without checking its
  signature or digest, and says so on every run. It still gives a plugin
  only what its trust record approves, so a plugin never trusted gets no
  secret (spec 0223 D42). This is the e2e binary's second build, made with
  the e2e_unverified tag (D60).

  Background:
    Given the gtb binary is built with plugin verification off
    And an empty config directory
    And the tool is built with a test plugin key
    And the noddy plugin is installed unsigned

  Scenario: An unsigned plugin that was never trusted runs, with a warning
    When I run gtb with "noddy echo hello"
    Then the exit code is 0
    And stdout contains "hello"
    And stderr contains "built with plugin verification off"

  Scenario: A plugin never trusted gets no secret
    Given a config file exists with:
      """
      plugins:
        noddy:
          token:
            env: NODDY_TOKEN
      """
    And I set environment variable "NODDY_TOKEN" to "s3cret"
    When I run gtb with "noddy secret"
    Then the exit code is not 0
    And stdout does not contain "s3cret"
    And stderr contains "is not approved for noddy"

  Scenario: doctor says the tool does not verify plugins
    When I run gtb with "doctor"
    Then stdout contains "built with plugin verification off"
