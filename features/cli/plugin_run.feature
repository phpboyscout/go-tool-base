@cli @plugins
Feature: Running a plugin
  A trusted plugin's commands run under the tool's own name. The tool passes
  the arguments through, relays the plugin's output, exits with the plugin's
  exit code, and answers a secret the plugin asks for from the tool's config
  only once the plugin's trust record approves it. Trusting the plugin
  approves what it lists (spec 0223 D35). The plugin is cli/cmd/e2e/noddy,
  signed with each scenario's test plugin key.

  Background:
    Given the gtb binary is built
    And an empty config directory
    And the tool is built with a test plugin key
    And the noddy plugin is installed signed by the plugin key
    And I run gtb with "plugin trust noddy"

  Scenario: Trusting a plugin shows the secrets it may ask for
    When I run gtb with "plugin trust noddy"
    Then the exit code is 0
    And stdout contains "may ask for secret plugins.noddy.token"

  Scenario: A trusted plugin's command runs, with its output relayed
    When I run gtb with "noddy echo --shout hello world"
    Then the exit code is 0
    And stdout contains "HELLO WORLD"

  Scenario Outline: A plugin reads and writes relative paths in the user's folder
    Given a project-local config file with:
      """
      log:
        level: info
      """
    And the trust record for "noddy" pins the "<transport>" transport
    When I run gtb in the project directory with "noddy read .gtb.yaml"
    Then the exit code is 0
    And stdout contains "level: info"
    When I run gtb in the project directory with "noddy write --out report.txt"
    Then the exit code is 0
    And the file "report.txt" in the project directory contains "written by noddy"

    Examples:
      | transport |
      | unix      |
      | tcp       |
      | stdio     |

  Scenario: A plugin's scratch space goes when its run ends
    When I run gtb with "noddy scratch"
    Then the exit code is 0
    And stdout names a file that is gone

  Scenario: Trusting a plugin says which folder its commands run in
    When I run gtb with "plugin trust noddy"
    Then the exit code is 0
    And stdout contains "run in the folder you are in"

  Scenario: A failing plugin command exits with the plugin's own code and hint
    When I run gtb with "noddy fail"
    Then the exit code is 4
    And stderr contains "the kettle is empty"
    And stderr contains "fill it and run again"

  Scenario: A command the plugin does not have is a usage error
    When I run gtb with "noddy brew"
    Then the exit code is 2
    And stderr contains "config, echo, fail, read, scratch, secret, serve, write"

  Scenario: The tool answers an approved secret from its config
    Given a config file exists with:
      """
      plugins:
        noddy:
          token:
            env: NODDY_TOKEN
      """
    And I set environment variable "NODDY_TOKEN" to "s3cret"
    When I run gtb with "noddy secret"
    Then the exit code is 0
    And stdout contains "token=s3cret"

  Scenario: A secret the trust record does not approve is refused, even when it is set
    Given the trust record for "noddy" approves no secrets
    And a config file exists with:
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

  Scenario: An approved secret the config does not hold fails the run, naming its key
    When I run gtb with "noddy secret"
    Then the exit code is not 0
    And stderr contains "plugins.noddy.token"

  Scenario: The plugin receives its config section as its typed payload
    Given a config file exists with:
      """
      plugins:
        noddy:
          name: kettle
          values: [tea, milk]
      """
    When I run gtb with "noddy config"
    Then the exit code is 0
    And stdout contains "{name:kettle,values:[tea,milk]}"

  Scenario: A project file's plugin settings wait for config trust
    Given a project-local config file with:
      """
      plugins:
        noddy:
          name: theirs
      """
    When I run gtb in the project directory with "noddy config"
    Then the exit code is 0
    And stdout does not contain "theirs"
    And stderr contains "ignoring security-sensitive keys"
    When I run gtb in the project directory with "config trust"
    And I run gtb in the project directory with "noddy config"
    Then the exit code is 0
    And stdout contains "{name:theirs}"

  Scenario: A plugin takes the user's value until the project file is trusted
    Given a config file named ".gtb/config.yaml" with:
      """
      kettles:
        main:
          url: https://mine.test
      """
    And a project-local config file with:
      """
      log:
        level: error
      kettles:
        main:
          url: https://project.test
      """
    When I run gtb in the project directory with "config get kettles.main.url"
    Then stdout equals "https://project.test"
    When I run gtb in the project directory with "noddy config"
    Then the exit code is 0
    And stdout contains "https://mine.test"
    And stderr contains "noddy is not using"
    And stderr contains "kettles.main.url"
    And stderr contains "config trust"
    And stderr does not contain "https://"
    When I run gtb in the project directory with "config trust"
    And I run gtb in the project directory with "noddy config"
    Then the exit code is 0
    And stdout contains "https://project.test"
    And stderr does not contain "is not using"

  Scenario: Trusting a plugin shows each host config path it reads
    When I run gtb with "plugin trust noddy"
    Then the exit code is 0
    And stdout contains "may read config kettles.main.url"
    And stdout contains "may read config kettles.spares[].name"
    And stdout contains "may read config kettles.spares[].url"

  Scenario: Only the fields a plugin declares cross from a host section and list
    Given a config file exists with:
      """
      kettles:
        main:
          url: https://main.test
          auth:
            value: s3cret
        spares:
          - name: old
            url: https://old.test
            token: s3cret
          - name: new
      """
    When I run gtb with "noddy config"
    Then the exit code is 0
    And stdout contains "{main:{url:https://main.test},spares:[{name:old,url:https://old.test},{name:new}]}"
    And stdout does not contain "s3cret"

  Scenario: Config the plugin's payload has no field for is refused, naming the key
    Given a config file exists with:
      """
      plugins:
        noddy:
          colour: red
      """
    When I run gtb with "noddy config"
    Then the exit code is not 0
    And stderr contains "colour"

  Scenario: Run directly, the plugin says it belongs to the tool
    When I run the noddy plugin directly
    Then the exit code is 2
    And stderr contains "gtb"

  Scenario: A signal asks a long-running plugin to stop, and the tool dies by it
    Given the gtb binary is running the noddy plugin's serve command
    When I send SIGTERM to the running gtb process
    Then the gtb process is terminated by SIGTERM
    And the running process stdout contains "stopped cleanly"
