@generator @integration
Feature: A generated GitLab project carries its rotation manifest on its releases
  A project that signs its releases ships a committed key-rotation manifest
  on the next release, so a revoked key reaches every user. On GitLab CI
  colophon creates the release, so goreleaser uploads the manifest and
  colophon links it, and gtb writes both halves or neither.

  Covers https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0230-a-generated-gitlab-project-carries-its-rotation-manifest
  D1 to D5.

  Scenario: A signed GitLab project uploads and links the manifest, and signing toggles both halves
    Given I generate a gtb project with the flags "--forge-backend gitlab --host gitlab.com --signing --signing-key-id alias/acme-release-signing-v1"
    Then the project exit code is 0
    And the generated ".goreleaser.yaml" file contains "go tool releasemanifest --verify-only"
    And the generated ".goreleaser.yaml" file contains "- glob: release/rotation/rotate-keys.json{,.minisig}"
    And the generated ".colophon.yaml" file contains "optional_assets:"
    When I run gtb in the project with "disable signing"
    Then the project exit code is 0
    And the generated ".goreleaser.yaml" file does not contain "rotate-keys.json"
    And the generated ".goreleaser.yaml" file does not contain "--verify-only"
    And the generated ".colophon.yaml" file does not contain "optional_assets:"
    When I run gtb in the project with "enable signing --key-id alias/acme-release-signing-v1"
    Then the project exit code is 0
    And the generated ".goreleaser.yaml" file contains "- glob: release/rotation/rotate-keys.json{,.minisig}"
    And the generated ".colophon.yaml" file contains "optional_assets:"

  Scenario: An unsigned GitLab project carries neither half
    Given I generate a gtb project with forge backend "gitlab" on host "gitlab.com"
    Then the project exit code is 0
    And the generated ".goreleaser.yaml" file does not contain "rotate-keys.json"
    And the generated ".colophon.yaml" file does not contain "optional_assets:"
