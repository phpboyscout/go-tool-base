package generate

import (
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// optionsFromManifest loads a project's manifest into the wizard's options,
// marked as a revisit: the inverse of skeletonConfig, kept beside it so the
// two cannot drift (spec 0197 D13). TestOptionsFromManifest_RoundTrip holds
// them together through the manifest.
// keepUnsetMCPMode undoes the form spelling out the default: a manifest with
// no MCP mode already means compact, and a revisit that left it alone must
// not write it.
func (o *SkeletonOptions) keepUnsetMCPMode(m generator.Manifest) {
	if m.Properties.MCP.Mode == "" && o.MCPMode == string(props.MCPCompact) {
		o.MCPMode = ""
	}
}

func optionsFromManifest(m generator.Manifest) *SkeletonOptions {
	cfg := generator.SkeletonConfigFromManifest(m)

	o := &SkeletonOptions{
		Name:                  cfg.Name,
		Description:           cfg.Description,
		GoVersion:             cfg.GoVersion,
		Features:              selectedFeatureNames(cfg.Features),
		Repo:                  cfg.Repo,
		Host:                  cfg.Host,
		Private:               cfg.Private,
		ForgeBackend:          string(cfg.ForgeBackend),
		Module:                cfg.ModulePath,
		ReleaseChannel:        cfg.ReleaseChannel,
		ReleaseBaseURL:        cfg.ReleaseBaseURL,
		HelpType:              cfg.HelpType,
		SlackChannel:          cfg.SlackChannel,
		SlackTeam:             cfg.SlackTeam,
		TeamsChannel:          cfg.TeamsChannel,
		TeamsTeam:             cfg.TeamsTeam,
		EnvPrefix:             cfg.EnvPrefix,
		UpdatePolicy:          cfg.UpdatePolicy,
		MCPMode:               cfg.MCPMode,
		UpdateCheckInterval:   cfg.UpdateCheckInterval,
		TelemetryEndpoint:     cfg.TelemetryEndpoint,
		TelemetryOTelEndpoint: cfg.TelemetryOTelEndpoint,
		Bootstrap:             cfg.Bootstrap,
		ConfigLayers:          cfg.ConfigLayers,
		ConfigFormats:         cfg.ConfigFormats,
		ConfigFormat:          cfg.ConfigFormat,
		ConfigKeyCase:         cfg.ConfigKeyCase,
		ConfigDir:             cfg.ConfigDir,
		CIComponentSource:     cfg.CIComponentSource,
		ChatProviders:         cfg.Chat.Providers,
		ChatDefault:           cfg.Chat.Default,
		ChatToolBridge:        cfg.Chat.ToolBridge,
		GeneratorAI:           cfg.Generator.AI,
		HomebrewTap:           cfg.Homebrew.Tap,
		revisit:               true,
	}

	o.FeatureOptions = generator.FeatureOptionsOf(cfg.Features)

	o.ConfigSources, o.ConfigSourcesOptional, o.ConfigSourcesWritable, o.readOnlySources = sourceFlags(cfg.ConfigSources)

	o.mcpCommands = mcpCommandChoices(m.Commands)
	for _, c := range o.mcpCommands {
		if c.Exposed {
			o.MCPExposed = append(o.MCPExposed, c.Path)
		}
	}

	o.envPrefixChoice = envPrefixChoiceFor(cfg.Name, cfg.EnvPrefix)
	o.hosted = cfg.ForgeBackend != ""
	o.NoForge = !o.hosted

	if o.hosted {
		// A hosted project derives its module path; the wizard asks it only
		// when not hosted.
		o.Module = ""
	}

	if o.HelpType == "" {
		o.HelpType = "none"
	}

	for _, id := range cfg.ForgeCredentials {
		o.ForgeCredentials = append(o.ForgeCredentials, string(id))
	}

	o.Signing = cfg.Signing.Enabled
	o.SigningEmail = cfg.Signing.ExternalKeyEmail
	o.SigningKeySource = cfg.Signing.KeySource
	o.SigningKeyID = cfg.Signing.KeyID
	o.SigningBackend = cfg.Signing.Backend
	o.SigningKMSRegion = cfg.Signing.KMSRegion
	o.SigningPublicKey = cfg.Signing.PublicKey
	o.SigningRequireExternalCrosscheck = cfg.Signing.RequireExternalCrosscheck
	o.SigningRequireSignature = cfg.Signing.RequireSignature
	o.SigningRequireChecksum = cfg.Signing.RequireChecksum

	return o
}

// selectedFeatureNames is the wizard's feature list (the selectable ones that
// are effectively enabled) from a manifest's delta-normalised entries. The
// forges are implied by the backend and never selected.
func selectedFeatureNames(features []generator.ManifestFeature) []string {
	var out []string

	for _, name := range generator.SelectableFeatures {
		if generator.FeatureEnabledIn(features, name) {
			out = append(out, name)
		}
	}

	return out
}
