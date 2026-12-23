package verifier

// AIResponse represents the structured response from the AI for code generation/fixing.
type AIResponse struct {
	GoCode          string   `json:"go_code" jsonschema:"description=The converted/fixed Go code (FULL FILE CONTENT)"`
	TestCode        string   `json:"test_code" jsonschema:"description=Unit tests for the converted code (FULL FILE CONTENT)"`
	Recommendations []string `json:"recommendations" jsonschema:"description=Recommendations for the converted code"`
}

// ProjectGate decides what the agent may change in a project. An error is the
// reason for a refusal, and goes back to the model.
type ProjectGate interface {
	// Repair creates or replaces a file named relative to the project root.
	Repair(relPath string, content []byte) error
	// ModuleCommand says whether go get and go mod tidy may run in a folder
	// named relative to the project root.
	ModuleCommand(relDir string) error
}
