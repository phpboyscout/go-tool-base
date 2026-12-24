@cli @plugins
Feature: Plugin trust
  A plugin is an executable in the tool's plugin directory. The tool lists it
  as a command, and runs it only once it is trusted: its signature is checked
  against the plugin key the tool was built with, and its digest is recorded.
  A new build, a stranger's signature or a revoked key is refused, naming the
  fix (spec 0223). Each scenario's binary is built with its own test plugin
  key, and signs its plugins with it.

  Background:
    Given the gtb binary is built
    And an empty config directory
    And the tool is built with a test plugin key

  Scenario: A plugin that was never trusted is listed, and refused naming the fix
    Given a plugin "heavy" signed by the plugin key
    When I run gtb with "--help"
    Then stdout contains "heavy"
    When I run gtb with "heavy"
    Then the exit code is not 0
    And stderr contains "plugin trust heavy"

  Scenario: Trusting a plugin records its build and signer
    Given a plugin "heavy" signed by the plugin key
    When I run gtb with "plugin trust heavy"
    Then the exit code is 0
    And stdout contains "trusted heavy sha256:"
    And stdout contains "signed by"
    When I run gtb with "plugin trust --list"
    Then stdout contains "heavy"
    When I run gtb with "doctor"
    Then stdout contains "1 plugin(s) trusted"

  Scenario: A new build is refused until it is trusted again
    Given a plugin "heavy" signed by the plugin key
    And I run gtb with "plugin trust heavy"
    And a new build of the plugin "heavy" signed by the plugin key
    When I run gtb with "heavy"
    Then the exit code is not 0
    And stderr contains "trust this build with `plugin trust heavy`"
    When I run gtb with "plugin trust heavy"
    Then the exit code is 0
    When I run gtb with "doctor"
    Then stdout contains "1 plugin(s) trusted"

  Scenario: A plugin signed by a key the tool was not built with cannot be trusted
    Given a plugin "heavy" signed by the stranger's key
    When I run gtb with "plugin trust heavy"
    Then the exit code is not 0
    And stderr contains "signature does not verify"
    When I run gtb with "plugin trust --list"
    Then stdout contains "no trusted plugins"

  Scenario: A revocation list beside a plugin refuses it, offline, naming the revoke date
    Given a plugin "heavy" signed by the plugin key
    And I run gtb with "plugin trust heavy"
    And a revocation list beside the plugin "heavy" revokes the plugin key
    When I run gtb with "heavy"
    Then the exit code is not 0
    And stderr contains "was revoked on"
    When I run gtb with "plugin trust heavy"
    Then the exit code is not 0

  Scenario: A revoked build is refused, and another build signed by the same key runs
    Given a plugin "heavy" signed by the plugin key
    And I run gtb with "plugin trust heavy"
    And a revocation list beside the plugin "heavy" revokes its build
    When I run gtb with "heavy"
    Then the exit code is not 0
    And stderr contains "the plugin has been revoked"
    And stderr contains "sha256:"
    When I run gtb with "plugin trust heavy"
    Then the exit code is not 0
    Given a new build of the plugin "heavy" signed by the plugin key
    And I run gtb with "plugin trust heavy"
    When I run gtb with "heavy echo hello"
    Then the exit code is 0
    And stdout contains "hello"

  Scenario: A plugin built to check its host refuses a revoked version of the tool, and runs on another
    Given the noddy plugin is installed, built to refuse a revoked version of the tool
    And a revocation list beside the plugin "noddy" revokes version "1.2.3" of the tool
    And I set environment variable "GTB_E2E_VERSION" to "1.2.4"
    And I run gtb with "plugin trust noddy"
    When I run gtb with "noddy echo hello"
    Then the exit code is 0
    And stdout contains "hello"
    Given I set environment variable "GTB_E2E_VERSION" to "1.2.3"
    When I run gtb with "noddy echo hello"
    Then the exit code is not 0
    And stdout does not contain "hello"
    And stderr contains "noddy does not run on gtb v1.2.3: that version has been revoked"
    And stderr contains "gtb update"

  Scenario: A plugin cannot take the name of a command cobra adds
    Given a plugin "help" signed by the plugin key
    And a plugin "completion" signed by the plugin key
    When I run gtb with "help version"
    Then the exit code is 0
    And stdout contains "gtb version"
    When I run gtb with "completion bash"
    Then the exit code is 0
    And stdout contains "bash completion"
    When I run gtb with "plugin trust help"
    Then the exit code is not 0
    When I run gtb with "doctor"
    Then stdout contains "help"
    And stdout contains "completion"
