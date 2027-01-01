@generator @integration
Feature: Custom template-overlay source lifecycle
  The `gtb template` command group manages custom template-overlay sources
  recorded in .gtb/manifest.yaml. Adding a local-folder source records it,
  pins it, and regenerates so its files render over the embedded skeleton;
  `template list` reports it; `template remove` drops it and restores any
  scaffold it replaced. The overlay survives a plain `gtb regenerate project`
  because the pin lives in the manifest.

  The existing custom-templates feature only covers the security rejections and
  the group's --help listing. These scenarios cover the hermetic happy-path
  lifecycle with a local-folder source, and with a git source cloned from a
  server the scenario runs itself (no outside network).

  Covers https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0080-generator-custom-partial-templates.

  Scenario: Add a local overlay, regenerate keeps it, list reports it, remove drops it
    Given a freshly generated gtb project
    And a local template overlay directory "_overlay" providing a "OVERLAY.md" file
    When I run gtb in the project with "template add ./_overlay --name house"
    Then the project exit code is 0
    And the generated "OVERLAY.md" file contains "overlay for feattool"
    And the project manifest contains "name: house"
    And the project manifest contains "type: local"
    When I run gtb in the project with "regenerate project"
    Then the project exit code is 0
    And the generated "OVERLAY.md" file contains "overlay for feattool"
    When I run gtb in the project with "template list"
    Then the project exit code is 0
    And the project output contains "house"
    When I run gtb in the project with "template remove house"
    Then the project exit code is 0
    And the project manifest does not contain "name: house"

  Scenario: Removing an unknown source fails clearly
    Given a freshly generated gtb project
    When I run gtb in the project with "template remove nope"
    Then the project exit code is not zero

  Scenario: Add and update a git source on an existing project
    Given a freshly generated gtb project
    And the project is a git repository
    And a git server with a template repository providing a "OVERLAY.md" file
    When I remember the generated ".git/config" file
    And I remember the generated ".git/refs/heads/master" file
    And I add the git template source as "house"
    Then the project exit code is 0
    And the generated "OVERLAY.md" file contains "overlay for feattool"
    And the project manifest does not contain ".git/"
    And the generated ".git/config" file is unchanged
    And the generated ".git/refs/heads/master" file is unchanged
    And no template clone is left in the temporary directory
    When the template repository's "OVERLAY.md" file changes to "second overlay"
    And I run gtb in the project with "template update house"
    Then the project exit code is 0
    And the generated "OVERLAY.md" file contains "second overlay"

  Scenario: Regenerating on another machine fetches the pinned commit
    Given a freshly generated gtb project
    And a git server with a template repository providing a "OVERLAY.md" file
    When I add the git template source as "house"
    Then the project exit code is 0
    When the template repository's "OVERLAY.md" file changes to "second overlay"
    And the template cache is empty
    And I run gtb in the project with "regenerate project"
    Then the project exit code is 0
    And the generated "OVERLAY.md" file contains "overlay for feattool"
    And no template clone is left in the temporary directory

  Scenario: A git source that cannot be fetched leaves nothing behind
    Given a freshly generated gtb project
    And a git server with a template repository providing a "OVERLAY.md" file
    When I remember the generated ".gtb/manifest.yaml" file
    And I add a git template source the server does not have
    Then the project exit code is not zero
    And the project output contains "failed to fetch git template source"
    And the generated ".gtb/manifest.yaml" file is unchanged
    And no template clone is left in the temporary directory

  Scenario: Adding a template beside an edited linter config keeps the edit
    Given a freshly generated gtb project
    And a local template overlay directory "_overlay" providing a ".golangci.yaml" file
    And I hand-edit the generated ".golangci.yaml" file
    When I run gtb in the project with "template add ./_overlay --name house"
    Then the project exit code is 0
    And the generated ".golangci.yaml" file contains "hand-edited, do not clobber"
    And the project output contains "template source house supplies this file"
    When I run gtb in the project with "template update house --overwrite allow"
    Then the generated ".golangci.yaml" file contains "overlay for feattool"
    And the generated ".golangci.yaml" file does not contain "hand-edited, do not clobber"
    When I run gtb in the project with "regenerate project"
    Then the project exit code is 0
    And the generated ".golangci.yaml" file contains "overlay for feattool"
