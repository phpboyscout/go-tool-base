@generator @integration
Feature: Enable and disable release-signing verification end-to-end
  `gtb enable signing` and `gtb disable signing` flip consumer-side self-update
  signature verification on a generated project. Enabling scaffolds the
  internal/trustkeys embed package and wires the Signing field, with the
  enforcement baseline, into the generated root command; no signing.go is
  written (spec 0225). Disabling drops that wiring but deliberately keeps
  internal/trustkeys and any author-added *.asc keys. The manifest carries the decision, so it survives
  `gtb regenerate project`.

  The existing feature-toggle feature only asserts that `Signing:` lands in
  cmd.go on a single enable. These scenarios cover the full lifecycle —
  scaffold, survive-regenerate, tear-down (keeping trust anchors), and
  re-enable. Covers https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0071-signing-generator-feature
  and https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0086-enable-disable-features.

  Scenario: Enabling signing scaffolds the trust package and wiring, and survives regenerate
    Given a freshly generated gtb project
    When I run gtb in the project with "enable signing --email release@acme.test"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains "Signing:"
    And the generated "pkg/cmd/root/cmd.go" file contains "release@acme.test"
    And the generated "pkg/cmd/root/signing.go" file does not exist
    And the generated "internal/trustkeys/trustkeys.go" file exists
    And the generated "pkg/cmd/root/cmd.go" file sets "AnchorOnlyKeys:" to "trustkeys.AuthorityKeys()"
    And the generated "internal/trustkeys/authority/.gitkeep" file exists
    And the generated "internal/trustkeys/rotation/.gitkeep" file exists
    And the generated "pkg/cmd/root/cmd.go" file sets "RotationAuthorityKeys:" to "trustkeys.RotationAuthorityKeys()"
    When I run gtb in the project with "regenerate project"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains "Signing:"
    And the generated "pkg/cmd/root/cmd.go" file contains "release@acme.test"

  Scenario: Disabling signing drops the wiring but keeps the trust anchors
    Given a freshly generated gtb project
    When I run gtb in the project with "enable signing --email release@acme.test"
    Then the project exit code is 0
    When I run gtb in the project with "disable signing"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file does not contain "Signing:"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "release@acme.test"
    And the generated "internal/trustkeys/trustkeys.go" file exists

  Scenario: Re-enabling signing restores the wiring with the trust keys intact
    Given a freshly generated gtb project
    When I run gtb in the project with "enable signing --email release@acme.test"
    Then the project exit code is 0
    When I run gtb in the project with "disable signing"
    Then the project exit code is 0
    When I run gtb in the project with "enable signing"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains "Signing:"
    And the generated "pkg/cmd/root/cmd.go" file contains "release@acme.test"

  Scenario: Naming a signing key wires the release job, and disabling takes it back out
    Given a freshly generated gtb project
    When I run gtb in the project with "enable signing --key-id alias/acme-release-signing-v1"
    Then the project exit code is 0
    And the generated ".goreleaser.yaml" file contains "cmd: sigillum"
    And the generated ".github/workflows/goreleaser.yaml" file contains "cmd/sigillum@"
    And the generated ".github/workflows/goreleaser.yaml" file contains "--snapshot --skip=sign"
    And the generated ".github/workflows/goreleaser.yaml" file contains "vars.SIGNER_ROLE_ARN"
    When I run gtb in the project with "disable signing"
    Then the project exit code is 0
    And the generated ".github/workflows/goreleaser.yaml" file does not contain "SIGNER_ROLE_ARN"

  Scenario: A rotation overlap signs with both keys until the new key is promoted
    Given a freshly generated gtb project
    When I run gtb in the project with "enable signing --key-id alias/acme-release-signing-v1"
    Then the project exit code is 0
    Given the project has a file "internal/trustkeys/keys/signing-key-v2.asc"
    When I run gtb in the project with "enable signing --overlap-key-id alias/acme-release-signing-v2 --overlap-public-key internal/trustkeys/keys/signing-key-v2.asc"
    Then the project exit code is 0
    And the project manifest contains "key_id: alias/acme-release-signing-v2"
    And the generated ".goreleaser.yaml" file contains "cmd: sh"
    And the generated ".goreleaser.yaml" file contains "sign --append"
    When I run gtb in the project with "enable signing --promote-overlap"
    Then the project exit code is 0
    And the project manifest does not contain "overlap:"
    And the generated ".goreleaser.yaml" file contains "cmd: sigillum"
    And the generated ".goreleaser.yaml" file does not contain "alias/acme-release-signing-v1"

  Scenario: An overlap key the tool does not yet embed is refused
    Given a freshly generated gtb project
    When I run gtb in the project with "enable signing --key-id alias/acme-release-signing-v1"
    Then the project exit code is 0
    When I run gtb in the project with "enable signing --overlap-key-id alias/acme-release-signing-v2 --overlap-public-key internal/trustkeys/keys/signing-key-v2.asc"
    Then the project exit code is not zero
    And the project output contains "release it before opening the overlap"
    And the project manifest does not contain "overlap:"
