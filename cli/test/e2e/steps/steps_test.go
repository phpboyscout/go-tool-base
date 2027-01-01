package steps_test

import (
	"os"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"gitlab.com/phpboyscout/go-tool-base/cli/test/e2e/support"
	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
)

func TestFeatures(t *testing.T) {
	skipUnlessRequested(t)
	t.Cleanup(support.CleanupBinary)

	opts := &godog.Options{
		Format:   "pretty",
		Strict:   true,
		Paths:    []string{"../../../../features"},
		TestingT: t,
	}

	opts.Tags = buildTagExpression()

	suite := godog.TestSuite{
		ScenarioInitializer: initializeScenario,
		Options:             opts,
	}

	if suite.Run() != 0 {
		t.Fatal("non-zero status returned, failed to run feature tests")
	}
}

func initializeScenario(ctx *godog.ScenarioContext) {
	initControlsSteps(ctx)
	initCLISteps(ctx)
	initStaticChannelSteps(ctx)
	initRotationSteps(ctx)
	initPluginSteps(ctx)
	initChatSteps(ctx)
	initSignalSteps(ctx)
	initGeneratorSteps(ctx)
	initMCPSteps(ctx)
}

// filters run part of the suite. Each one also turns the suite on by itself.
var filters = []struct{ tag, expression string }{
	{"e2e_smoke", "@smoke"},
	{"e2e_controls", "@controls"},
	{"e2e_cli", "@cli"},
	{"e2e_chat", "@chat"},
	{"e2e_generator", "@generator"},
}

func skipUnlessRequested(t *testing.T) {
	t.Helper()

	tags := []string{"e2e", "e2e_tags"}
	for _, f := range filters {
		tags = append(tags, f.tag)
	}

	testutil.SkipIfNotIntegration(t, tags...)
}

func buildTagExpression() string {
	// An explicit tag expression always wins, e.g. INT_TEST_E2E_TAGS="@man"
	// to run a single feature in isolation.
	if tags := os.Getenv("INT_TEST_E2E_TAGS"); tags != "" {
		return tags
	}

	for _, f := range filters {
		if os.Getenv("INT_TEST_"+strings.ToUpper(f.tag)) != "" {
			return f.expression
		}
	}

	// Default: run everything
	return ""
}
