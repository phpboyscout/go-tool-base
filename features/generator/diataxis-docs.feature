@generator @integration
Feature: Diátaxis-structured documentation generation
  A freshly generated project scaffolds the neutral Diátaxis docs tree, records
  the diataxis layout in its manifest, and `generate docs` places generated pages
  in the correct quadrant (commands -> reference/cli, packages ->
  explanation/components) with leaf commands as flat files and parents as
  subsections.

  Scenario: a freshly generated project scaffolds the neutral Diátaxis tree
    Given a freshly generated gtb project
    Then the generated "docs/index.md" file exists
    And the generated "docs/getting-started.md" file exists
    And the generated "docs/how-to/index.md" file exists
    And the generated "docs/reference/index.md" file exists
    And the generated "docs/reference/cli/index.md" file exists
    And the generated "docs/reference/config/index.md" file exists
    And the generated "docs/explanation/index.md" file exists
    And the generated "docs/explanation/components/index.md" file exists
    And the generated "docs/explanation/concepts/index.md" file exists
    And the generated "docs/tutorials/index.md" file exists
    And the generated "docs/about/index.md" file does not exist
    And the project manifest contains "docs_layout: diataxis"

  Scenario: a generated leaf command lands in reference/cli, not the flat tree
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name deploy --short deploy-tool"
    Then the project exit code is 0
    And the generated "docs/reference/cli/deploy.md" file exists
    And the generated "docs/commands/deploy/index.md" file does not exist

  Scenario: a subcommand lands beside its parent under reference/cli
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name deploy --short deploy-tool"
    Then the project exit code is 0
    When I run gtb in the project with "generate command --name start --parent deploy --short start-it"
    Then the project exit code is 0
    And the generated "docs/reference/cli/deploy/start.md" file exists
    And the generated "docs/reference/cli/deploy/index.md" file exists
    And the generated "docs/reference/cli/deploy.md" file does not exist

  Scenario: a parent whose last subcommand is removed gets its leaf page back
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name deploy --short deploy-tool"
    Then the project exit code is 0
    When I run gtb in the project with "generate command --name start --parent deploy --short start-it"
    Then the project exit code is 0
    And the generated "docs/reference/cli/deploy/index.md" file exists
    When I commit the generated project
    And I run gtb in the project with "remove command --name start --parent deploy"
    Then the project exit code is 0
    And the generated "docs/reference/cli/deploy.md" file exists
    And the generated "docs/reference/cli/deploy/index.md" file does not exist

  # A project with no docs_layout recorded is on the flat layout.
  Scenario: migrating a flat docs tree keeps what gtb does not recognise
    Given a freshly generated gtb project
    When I run gtb in the project with "generate command --name deploy --short deploy-tool"
    Then the project exit code is 0
    When I delete the generated "docs/reference/cli/deploy.md" file
    And I remove the line "docs_layout: diataxis" from the project manifest
    And the project has a file "docs/commands/deploy/index.md" holding 'My deploy page'
    And the project has a file "docs/commands/deploy/diagram.png"
    When I run gtb in the project with "regenerate project --force"
    Then the project exit code is 0
    And the generated "docs/reference/cli/deploy.md" file contains "My deploy page"
    And the generated "docs/commands/deploy/index.md" file does not exist
    And the generated "docs/commands/deploy/diagram.png" file exists
    And the project manifest contains "docs_layout: diataxis"
