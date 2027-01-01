@generator @integration
Feature: generate command --dry-run
  As an author about to add a command
  I want the preview to name every file the run changes
  So that I can judge it before it happens

  Scenario: the preview covers the parent, the manifest and the docs
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name post --short posts --dry-run"
    Then the project exit code is 0
    And the project output contains "+ pkg/cmd/post/cmd.go"
    And the project output contains "+ docs/reference/cli/post.md"
    And the project output contains "~ pkg/cmd/root/cmd.go"
    And the project output contains "~ .gtb/manifest.yaml"
    And the project manifest does not contain "name: post"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "post"
