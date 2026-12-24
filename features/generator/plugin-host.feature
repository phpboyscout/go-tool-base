@generator @integration @pluginhost
Feature: A generated tool can host plugins
  The plugin host is an opt-in link: a project hosts plugins only when its
  author chooses the plugins feature. Choosing it writes cmd/<name>/plugins.go
  to link pkg/pluginhost, the trust-keys package's plugin key accessor and
  directories, and two root constants that fix verification and the key
  source when the tool is built. Both are the feature's options, so they
  survive regeneration and a lost manifest.

  Covers https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0223-a-tool-can-ship-heavyweight-commands-as-a-plugin
  (D9, D23, D57, D68, D70, D74, D75) under https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0227-a-feature-describes-its-own-scaffold.

  Scenario: A fresh project hosts no plugins
    Given a freshly generated gtb project
    Then the generated "cmd/feattool/plugins.go" file does not exist
    And the generated "internal/trustkeys/plugins.go" file does not exist
    And the project manifest does not contain "name: plugins"
    And the generated "pkg/cmd/root/cmd.go" file does not contain "PluginHostConfig"

  Scenario: Choosing plugins links the host with verification on and the embedded key
    When I generate a gtb project with features "init,update,docs,plugins"
    Then the project exit code is 0
    And the project manifest contains "name: plugins"
    And the generated "cmd/feattool/plugins.go" file contains "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
    And the generated "internal/trustkeys/plugins.go" file contains "func PluginKeys() [][]byte"
    And the generated "internal/trustkeys/plugins/.gitkeep" file exists
    And the generated "internal/trustkeys/plugins/partners/.gitkeep" file exists
    And the generated "pkg/cmd/root/cmd.go" file contains "const pluginsUnverified = false"
    And the generated "pkg/cmd/root/cmd.go" file contains 'const pluginKeySource = "embedded"'
    And the generated "pkg/cmd/root/cmd.go" file contains "trustkeys.PluginKeys()"
    And the generated "internal/trustkeys/plugin-revocation/.gitkeep" file exists
    And the generated "pkg/cmd/root/cmd.go" file contains "trustkeys.PluginRevocationAuthority()"
    And the generated "pkg/cmd/root/cmd.go" file contains "trustkeys.PluginRevocationList()"
    And the generated "pkg/cmd/root/cmd.go" file contains "trustkeys.PluginRevocationListURL()"

  Scenario: The host's options render as constants and come back from a lost manifest
    When I generate a gtb project with features "init,update,docs,plugins"
    And I run gtb in the project with "set features.plugins.key-source both"
    And I run gtb in the project with "set features.plugins.verification off"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains "const pluginsUnverified = true"
    And the generated "pkg/cmd/root/cmd.go" file contains 'const pluginKeySource = "both"'
    When I delete the generated ".gtb/manifest.yaml" file
    And I run gtb in the project with "regenerate manifest"
    Then the project exit code is 0
    And the project manifest contains "name: plugins"
    And the project manifest contains "key-source: both"
    When I run gtb in the project with "regenerate project"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains "const pluginsUnverified = true"

  Scenario: Disabling the host removes its link and keeps its options for enabling again
    When I generate a gtb project with features "init,update,docs,plugins"
    And I run gtb in the project with "set features.plugins.key-source both"
    And I run gtb in the project with "disable plugins"
    Then the project exit code is 0
    And the generated "cmd/feattool/plugins.go" file does not exist
    And the generated "internal/trustkeys/plugins.go" file does not exist
    And the generated "pkg/cmd/root/cmd.go" file does not contain "PluginHostConfig"
    And the project manifest contains "key-source: both"
    When I run gtb in the project with "enable plugins"
    Then the project exit code is 0
    And the generated "cmd/feattool/plugins.go" file exists
    And the generated "pkg/cmd/root/cmd.go" file contains 'const pluginKeySource = "both"'

  Scenario: Enabling the host with no key says how to make one
    Given a freshly generated gtb project
    When I run gtb in the project with "enable plugins --email plugins@example.test"
    Then the project exit code is 0
    And the generated "cmd/feattool/plugins.go" file exists
    And the project output contains "sigillum keys mint --backend aws-kms"
    And the project output contains "gtb enable plugins --public-key plugin-key.asc"

  Scenario: A keyless host needs verification off
    Given a freshly generated gtb project
    When I run gtb in the project with "enable plugins --no-key"
    Then the project exit code is not zero
    And the generated "cmd/feattool/plugins.go" file does not exist
    When I run gtb in the project with "enable plugins --no-key --allow-unverified"
    Then the project exit code is 0
    And the generated "pkg/cmd/root/cmd.go" file contains "const pluginsUnverified = true"
    And the project output does not contain "sigillum keys mint"

  Scenario: A plugin revocation list or keys site needs release signing
    Given a freshly generated gtb project
    When I run gtb in the project with "enable plugins --no-key --allow-unverified --revocation-url https://keys.phpboyscout.uk/feattool/plugin-revocations.json"
    Then the project exit code is not zero
    And the project output contains "gtb enable signing"
    And the generated "cmd/feattool/plugins.go" file does not exist
    And the generated "internal/trustkeys/plugin-revocation/url" file does not exist

  Scenario: A project keeps its plugin revocation authority, and one key does not replace another without a list
    Given I generate a gtb project with the flags "--signing --signing-key-id alias/acme-release-signing-v1"
    And the project has a file "first.pub" holding 'RWRWR1qnVGNHTAOhB7/zzhC+HXDdGOdLwJln5NYwm6UNXx3chmQSVTG4'
    When I run gtb in the project with "enable plugins --no-key --allow-unverified --revocation-authority first.pub --revocation-url https://keys.phpboyscout.uk/feattool/plugin-revocations.json"
    Then the project exit code is 0
    And the generated "internal/trustkeys/plugin-revocation/authority.pub" file contains "RWRWR1qnVGNHTAOhB7"
    And the generated "internal/trustkeys/plugins_test.go" file contains "pluginhost.CheckEmbeddedRevocationList("
    Given the project has a file "second.pub" holding 'RWQAAAAAAAAAAAOhB7/zzhC+HXDdGOdLwJln5NYwm6UNXx3chmQSVTG4'
    When I run gtb in the project with "enable plugins --revocation-authority second.pub"
    Then the project exit code is not zero
    And the project output contains "--revocation-list"
    And the generated "internal/trustkeys/plugin-revocation/authority.pub" file contains "RWRWR1qnVGNHTAOhB7"

  Scenario: Generating a host with no key warns and says how to make one
    When I generate a gtb project with features "init,update,docs,plugins"
    Then the project exit code is 0
    And the project output contains "sigillum keys mint --backend aws-kms"
    And the project output contains "gtb enable plugins --public-key plugin-key.asc"

  Scenario: A plugin key needs the plugins feature
    When I generate a gtb project with the flags "--features init,update,docs --plugin-key plugin-key.asc"
    Then the project exit code is not zero
    And the project output contains "--plugin-key needs the plugins feature"
