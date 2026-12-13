package steps_test

import (
	"os"
	"testing"

	"github.com/cucumber/godog"

	"gitlab.com/phpboyscout/go-tool-base/cli/test/e2e/support"
	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
)

func TestFeatures(t *testing.T) {
	testutil.SkipIfNotIntegration(t, "e2e")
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

func buildTagExpression() string {
	// An explicit tag expression always wins, e.g. INT_TEST_E2E_TAGS="@man"
	// to run a single feature in isolation.
	if tags := os.Getenv("INT_TEST_E2E_TAGS"); tags != "" {
		return tags
	}

	// If a specific subsystem is requested, filter to that
	if os.Getenv("INT_TEST_E2E_SMOKE") != "" {
		return "@smoke"
	}

	if os.Getenv("INT_TEST_E2E_CONTROLS") != "" {
		return "@controls"
	}

	if os.Getenv("INT_TEST_E2E_CLI") != "" {
		return "@cli"
	}

	if os.Getenv("INT_TEST_E2E_CHAT") != "" {
		return "@chat"
	}

	if os.Getenv("INT_TEST_E2E_GENERATOR") != "" {
		return "@generator"
	}

	// Default: run everything
	return ""
}
