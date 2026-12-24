@generator @integration
Feature: A generated GitLab project carries its rotation manifest on its releases
  A project that signs its releases ships a committed key-rotation manifest
  on the next release, so a revoked key reaches every user. On GitLab CI
  colophon creates the release, so goreleaser uploads the manifest and
  colophon links it, and gtb writes both halves or neither.

  Covers https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0230-a-generated-gitlab-project-carries-its-rotation-manifest
  D1 to D5.

  gtb no longer sets this up for a new project. One that already has the key
  and the wiring keeps both.

  Scenario: A new signed GitLab project carries neither half, and a key added later is not wired
    Given I generate a gtb project with the flags "--forge-backend gitlab --host gitlab.com --signing --signing-key-id alias/acme-release-signing-v1"
    Then the project exit code is 0
    And the generated ".goreleaser.yaml" file does not contain "rotate-keys.json"
    And the generated ".colophon.yaml" file does not contain "optional_assets:"
    Given the project has a file "internal/trustkeys/rotation/authority.pub" holding 'RWkey'
    When I run gtb in the project with "enable signing --key-id alias/acme-release-signing-v1"
    Then the project exit code is 0
    And the project output contains "add the line back to props.SigningConfig by hand"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "RotationAuthorityKeys"
    And the generated ".goreleaser.yaml" file does not contain "rotate-keys.json"

  Scenario: A project that already uses a rotation key keeps both halves, and signing off removes them
    Given I generate a gtb project with the flags "--forge-backend gitlab --host gitlab.com --signing --signing-key-id alias/acme-release-signing-v1"
    And the project has a file "internal/trustkeys/rotation/authority.pub" holding 'RWkey'
    And the project has a file "pkg/cmd/root/cmd.go" holding '// RotationAuthorityKeys: trustkeys.RotationAuthorityKeys(),'
    When I run gtb in the project with "enable signing --key-id alias/acme-release-signing-v1"
    Then the project exit code is 0
    And the project output contains "Yours keeps working."
    And the generated "pkg/cmd/root/cmd.go" file sets "RotationAuthorityKeys:" to "trustkeys.RotationAuthorityKeys()"
    And the generated ".goreleaser.yaml" file contains "go tool releasemanifest --verify-only"
    And the generated ".goreleaser.yaml" file contains "- glob: release/rotation/rotate-keys.json{,.minisig}"
    And the generated ".colophon.yaml" file contains "optional_assets:"
    When I run gtb in the project with "disable signing"
    Then the project exit code is 0
    And the generated ".goreleaser.yaml" file does not contain "rotate-keys.json"
    And the generated ".goreleaser.yaml" file does not contain "--verify-only"
    And the generated ".colophon.yaml" file does not contain "optional_assets:"

  Scenario: An unsigned GitLab project carries neither half
    Given I generate a gtb project with forge backend "gitlab" on host "gitlab.com"
    Then the project exit code is 0
    And the generated ".goreleaser.yaml" file does not contain "rotate-keys.json"
    And the generated ".colophon.yaml" file does not contain "optional_assets:"
