@cli @smoke
Feature: CLI Doctor Command
  The doctor command runs diagnostic checks against the local environment
  and reports their status.

  Background:
    Given the gtb binary is built

  Scenario: Text output shows diagnostic checks
    When I run gtb with "doctor"
    Then the exit code is 0
    And stdout contains "Go version"
    And stdout contains "Configuration"

  Scenario: JSON output returns structured report
    When I run gtb with "doctor --output json"
    Then the exit code is 0
    And stdout is valid JSON
    And the JSON field "status" equals "success"
    And the JSON field "command" equals "doctor"
    And the JSON field "data.tool" is not empty
    And the JSON field "data.checks" is an array with at least 3 items

  Scenario: A fresh install with no config file is diagnosed, not refused
    When I run gtb bare with "doctor --ci"
    Then the exit code is 0
    And stdout contains "[SKIP] Configuration: no config file yet"
    And stdout contains "init` creates one"
    And stdout contains "[SKIP] Permissions: config directory not created yet"

  # Spec 0204 D10. A stack with a declared source is covered by the unit
  # tests: the e2e binary links no source kind.
  Scenario: The config stack is reported in the order it resolves
    When I run gtb with "doctor"
    Then the exit code is 0
    And stdout contains "Config stack"
    And stdout contains "1. defaults: embedded defaults"
    And stdout contains "flags: changed flags"

  Scenario: A prefixed variable the tool does not declare is reported, and does not fail the run
    Given I set environment variable "GTB_PIPELINE_FLAGS" to "do-not-print"
    And I set environment variable "GTB_NON_INTERACTIVE" to "true"
    When I run gtb with "doctor --ci"
    Then the exit code is 0
    And stdout contains "[!!] Environment variables"
    And stdout contains "GTB_PIPELINE_FLAGS sets pipeline.flags"
    And stdout does not contain "do-not-print"
    And stdout does not contain "GTB_NON_INTERACTIVE sets"

  # #172: only the scheme and host are shown, and the check never gates.
  Scenario: A plaintext URL set by the environment is listed with its layer, warned about, and does not fail the run
    Given I set environment variable "GTB_MIRROR_ENDPOINT" to "http://user:do-not-print@mirror.internal:8080/v1?token=do-not-print"
    And I set environment variable "GTB_NON_INTERACTIVE" to "true"
    When I run gtb with "doctor --ci"
    Then the exit code is 0
    And stdout contains "[!!] Config URLs"
    And stdout contains "mirror.endpoint is http://mirror.internal:8080 from env:GTB_MIRROR_ENDPOINT (plaintext)"
    And stdout does not contain "do-not-print"

  Scenario: A credential that would read as the host is withheld
    Given I set environment variable "GTB_MIRROR_ENDPOINT" to "https://do-not-print/abc@mirror.internal"
    And I set environment variable "GTB_NON_INTERACTIVE" to "true"
    When I run gtb with "doctor --ci"
    Then the exit code is 0
    And stdout contains "mirror.endpoint is https://(host withheld) from env:GTB_MIRROR_ENDPOINT"
    And stdout does not contain "do-not-print"

  Scenario: An https URL is listed without a warning
    Given I set environment variable "GTB_MIRROR_ENDPOINT" to "https://mirror.internal/v1"
    And I set environment variable "GTB_NON_INTERACTIVE" to "true"
    When I run gtb with "doctor --ci"
    Then the exit code is 0
    And stdout contains "[OK] Config URLs"
    And stdout contains "mirror.endpoint is https://mirror.internal from env:GTB_MIRROR_ENDPOINT"

  # #134: the check reads each provider's key the way the chat client does.
  Scenario: A chat provider with no key fails the chat providers check
    Given I set environment variable "GTB_AI_PROVIDER" to "gemini"
    And I set environment variable "GEMINI_API_KEY" to ""
    When I run gtb with "doctor --ci"
    Then stdout contains "[FAIL] Chat providers: gemini: no API key resolves"

  Scenario: openai-compatible is not credited with the OpenAI key
    Given I set environment variable "GTB_AI_PROVIDER" to "openai-compatible"
    And I set environment variable "OPENAI_API_KEY" to "an-openai-key"
    When I run gtb with "doctor --ci"
    Then stdout contains "Chat providers"
    And stdout contains "openai-compatible: no API key resolves, so requests are sent without one"
    And stdout does not contain "an-openai-key"

  # #278. The release scenarios are reused for their trust set: bad-signature
  # embeds a release key and leaves require_signature off, unsigned turns it on.
  Scenario: A tool with a release key that does not require signatures is warned, and the run still passes
    Given I set environment variable "GTB_E2E_RELEASE_SCENARIO" to "bad-signature"
    When I run gtb with "doctor --ci"
    Then the exit code is 0
    And stdout contains "[!!] Update signatures: update.require_signature is off, so update installs a release that carries no signature"
    And stdout contains "gtb enable signing --require-signature"

  Scenario: A tool that requires signatures is not warned
    Given I set environment variable "GTB_E2E_RELEASE_SCENARIO" to "unsigned"
    When I run gtb with "doctor --ci"
    Then the exit code is 0
    And stdout contains "[OK] Update signatures: required"
