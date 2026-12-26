@generator @integration
Feature: gtb writes only code the project's framework can run
  Generated code relies on the framework version it was written for. A command
  that can't bring go.mod up to date refuses before it changes anything, and
  names the command that does.

  Scenario: a project on an older framework is refused, naming the fix
    Given a gtb project with a "deploy" command
    And the project's go.mod requires go-tool-base "v0.58.0"
    And I record the state of the generated project
    When I run gtb in the project with "annotate deploy --read-only"
    Then the project exit code is 1
    And the project output contains "the project's framework is older than this gtb needs"
    And the project output contains "go get gitlab.com/phpboyscout/go-tool-base@v"
    And the generated project is unchanged

  Scenario: a .gtb/ignore rule on go.mod is named, and forcing doesn't get past it
    Given a gtb project with a "deploy" command
    And the project's go.mod requires go-tool-base "v0.58.0"
    And the project has a file ".gtb/ignore" holding 'go.mod'
    And I record the state of the generated project
    When I run gtb in the project with "regenerate project --force --overwrite allow --no-verify"
    Then the project exit code is 1
    And the project output contains ".gtb/ignore covers go.mod"
    And the generated project is unchanged
