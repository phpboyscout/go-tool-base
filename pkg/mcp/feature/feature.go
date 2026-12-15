// Package feature describes the mcp link to the generator without linking it:
// importing it reaches neither go/mcp nor the MCP SDK (spec 0227 D3).
package feature

import (
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// ID is the mcp feature.
const ID = props.McpCmd

// PackagePath is the package a project blank-imports to link MCP.
const PackagePath = "gitlab.com/phpboyscout/go-tool-base/pkg/mcp"

// Descriptor is the mcp link, as pkg/mcp registers it and the generator reads
// it. A link on by default: a project says mcp: false to leave it out.
var Descriptor = props.FeatureDescriptor{
	ID:           ID,
	ConstName:    "Feature",
	ConstPackage: PackagePath,
	Kind:         props.KindLink,
	Default:      true,
}

// Feature is the mcp link as a scaffold.Feature.
type Feature struct{}

var _ scaffold.Feature = Feature{}

// Descriptor returns [Descriptor].
func (Feature) Descriptor() props.FeatureDescriptor { return Descriptor }

// Options is the publication mode (spec 0201 D3).
func (Feature) Options() []scaffold.Option {
	return []scaffold.Option{{
		Name:    "mode",
		Usage:   "how the MCP server publishes commands: compact (three discovery tools) or direct (one tool per command)",
		Default: string(props.MCPCompact),
		Choices: []string{string(props.MCPCompact), string(props.MCPDirect)},
	}}
}

// Spec names the mcp command and, for direct, sets props.Tool.MCP.Mode.
// Compact is the zero value, so it sets nothing.
func (f Feature) Spec(values map[string]string) (scaffold.Spec, error) {
	if err := scaffold.CheckValues(f, values); err != nil {
		return scaffold.Spec{}, err
	}

	spec := scaffold.Spec{Commands: []string{"mcp"}}

	if values["mode"] == string(props.MCPDirect) {
		spec.ToolFields = []scaffold.ToolField{{
			Field:  "MCP",
			Type:   "MCPConfig",
			Values: []scaffold.FieldValue{{Name: "Mode", PropsConst: "MCPDirect"}},
		}}
	}

	return spec, nil
}
