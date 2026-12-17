package root

import (
	"context"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	forgetest "gitlab.com/phpboyscout/go/forge/test"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// msgContainer is satisfied by the buffer logger (logger.NewBuffer), exposing
// its captured-message search so a test can assert whether a given log line was
// emitted — i.e. whether a code path was entered.
type msgContainer interface {
	Contains(string) bool
}

func consentBuffer(t *testing.T, props *p.Props) msgContainer {
	t.Helper()

	c, ok := props.Logger.(msgContainer)
	require.True(t, ok, "test props must use logger.NewBuffer")

	return c
}

// TestPromptTelemetryConsent_CIEnvVarSkipsPrompt proves the consent prompt is
// skipped when CI=true is set in the environment (parity with the --ci flag /
// `ci` config key). On unmodified origin/main only the `ci` config key is
// consulted, so a bare CI env var does not suppress the prompt: the form is
// attempted and, on a non-TTY, logs "telemetry consent prompt skipped" — which
// this test asserts must NOT happen.
func TestPromptTelemetryConsent_CIEnvVarSkipsPrompt(t *testing.T) {
	// Not parallel: mutates the CI env var.
	t.Setenv("CI", "true")

	props := consentProps(t, "", true)
	buf := consentBuffer(t, props)

	promptTelemetryConsent(t.Context(), props)

	assert.False(t, buf.Contains("telemetry consent prompt skipped"),
		"CI=true env must skip the consent prompt without ever attempting the form")
}

// TestPromptTelemetryConsent_NonInteractiveSkipsPrompt proves the consent
// prompt is skipped when stdin is not a terminal (the IO is not a terminal
// under `go test`). CI is neutralised so this isolates the interactivity gate.
// On origin/main there is no such gate, so the form is attempted and logs
// "telemetry consent prompt skipped" on the non-TTY error path.
func TestPromptTelemetryConsent_NonInteractiveSkipsPrompt(t *testing.T) {
	// Not parallel: neutralises any ambient CI so only interactivity gates.
	t.Setenv("CI", "")

	props := consentProps(t, "", true)
	props.IO = nonInteractiveIO()
	buf := consentBuffer(t, props)

	promptTelemetryConsent(t.Context(), props)

	assert.False(t, buf.Contains("telemetry consent prompt skipped"),
		"non-interactive stdin must skip the consent prompt without attempting the form")
	assert.True(t, buf.Contains("telemetry consent deferred: no terminal"))
}

// TestHandleOutdatedVersion_NonInteractiveSkipsPrompt proves the update prompt
// is not attempted when stdin is not a terminal: a non-interactive run skips
// the form entirely and, under the prompt policy, warns and continues.
func TestHandleOutdatedVersion_NonInteractiveSkipsPrompt(t *testing.T) {
	// Not parallel: neutralises any ambient CI.
	t.Setenv("CI", "")

	props := newUpdateProps(t, "v1.0.0", forgetest.New(forgetest.WithRelease("v2.0.0")))
	props.IO = nonInteractiveIO()
	buf := consentBuffer(t, props)
	result := &UpdateCheckResult{}
	state := newRootState()

	handleOutdatedVersion(context.Background(), props, "v2 available", result, state, p.UpdatePolicyPrompt)

	assert.True(t, buf.Contains("update prompt skipped: non-interactive stdin"),
		"non-interactive stdin must not attempt the update prompt")
	assert.NoError(t, result.Error, "prompt policy continues (warn only) when non-interactive")
}

// TestShouldSkipUpdateCheck_CIEnvVar proves the pre-run update check is skipped
// when CI=true is in the environment (parity with the `ci` config key). On
// origin/main only the config key is consulted, so the bare env var does not
// skip the check.
func TestShouldSkipUpdateCheck_CIEnvVar(t *testing.T) {
	// Not parallel: mutates the CI env var.
	t.Setenv("CI", "true")

	props := newUpdateProps(t, "v1.0.0", forgetest.New(forgetest.WithRelease("v2.0.0")))
	state := newRootState()

	skip := shouldSkipUpdateCheck(props, props.Config.View(), mkUpdateCmd(t), state)

	assert.True(t, skip, "CI=true env must skip the pre-run update check")
}

// TestCheckForUpdates_CIEnvSuppressesBehindReminder proves the persistent
// out-of-date reminder (warnIfBehindCached) is suppressed under CI=true in the
// environment, for full parity with the --ci flag. On origin/main the reminder
// is gated only on the `ci` config key, so a bare env var does not suppress it
// and the "a newer …" warning is emitted.
func TestCheckForUpdates_CIEnvSuppressesBehindReminder(t *testing.T) {
	// Not parallel: mutates CI and HOME (marker path is HOME-derived).
	t.Setenv("CI", "true")
	t.Setenv("HOME", t.TempDir())

	props := newUpdateProps(t, "v1.0.0", forgetest.New(forgetest.WithRelease("v2.0.0")))
	buf := consentBuffer(t, props)

	// Pre-seed a newer cached latest version so warnIfBehindCached WOULD warn
	// absent the CI suppression.
	require.NoError(t, setup.SetCheckedVersion(props.FS, props.Tool, "v2.0.0"))

	checkForUpdates(context.Background(), mkUpdateCmd(t), props, newRootState())

	assert.False(t, buf.Contains("a newer"),
		"CI=true env must suppress the persistent behind reminder")
}

// --- green: interactive paths and mcp exemption preserved ------------------

// TestHandleOutdatedVersion_InteractiveAttemptsPrompt proves the update prompt
// is still attempted on an interactive terminal: the answer at the prompt is
// what decides.
func TestHandleOutdatedVersion_InteractiveAttemptsPrompt(t *testing.T) {
	t.Parallel()

	props := newUpdateProps(t, "v1.0.0", forgetest.New(forgetest.WithRelease("v2.0.0")))
	props.IO = promptIO("n")
	buf := consentBuffer(t, props)
	result := &UpdateCheckResult{}
	state := newRootState()

	handleOutdatedVersion(context.Background(), props, "v2 available", result, state, p.UpdatePolicyPrompt)

	assert.False(t, buf.Contains("update prompt skipped"), "interactive stdin must still attempt the update prompt")
	assert.True(t, buf.Contains("Continuing with an out of date version"), "the answer was no")
	assert.NoError(t, result.Error)
}

// TestPromptTelemetryConsent_InteractiveReachesForm proves the consent form is
// reached on an interactive terminal: the answer goes on to the persistence
// step (the fixture's in-memory store cannot take the write, which is the
// step's own debug line; the file write is covered in pkg/cmd/telemetry).
func TestPromptTelemetryConsent_InteractiveReachesForm(t *testing.T) {
	// Not parallel: neutralises CI.
	t.Setenv("CI", "")

	props := consentProps(t, "", true)
	props.IO = promptIO("y")
	buf := consentBuffer(t, props)

	promptTelemetryConsent(t.Context(), props)

	assert.False(t, buf.Contains("telemetry consent deferred"), "a terminal reaches the form")
	assert.False(t, buf.Contains("telemetry consent prompt skipped"), "the answer was read")
	assert.True(t, buf.Contains("failed to persist telemetry consent"), "the answer reached the persistence step")
}

// TestPromptTelemetryConsent_NonInteractiveDoesNotPersist proves a deferred
// (non-interactive) consent prompt persists nothing: absence of consent is not
// refusal, so telemetry.enabled stays unset and the opt-in reappears later.
func TestPromptTelemetryConsent_NonInteractiveDoesNotPersist(t *testing.T) {
	t.Setenv("CI", "")

	props := consentProps(t, "", true)
	props.IO = nonInteractiveIO()
	require.False(t, props.Config.View().IsSet("telemetry.enabled"))

	promptTelemetryConsent(t.Context(), props)

	assert.False(t, props.Config.View().IsSet("telemetry.enabled"),
		"a deferred prompt must not auto-persist a telemetry choice")
}

// TestConsentGuardReadsTheProtocolStdoutMarker proves the prompt exemption is
// the setup.MarkProtocolStdout stamp, across the subtree, and no longer the
// mcp feature: a tree wrapped for McpCmd without the stamp is prompted like
// any other, so the root has nothing to know about which features own a
// protocol command (spec 0202 D5).
func TestConsentGuardReadsTheProtocolStdoutMarker(t *testing.T) {
	t.Parallel()

	server := setup.MarkProtocolStdout(&cobra.Command{Use: "serve"})
	start := &cobra.Command{Use: "start"}
	server.AddCommand(start)

	featureOnly := &cobra.Command{Use: "mcp"}
	setup.Wrap(p.McpCmd, featureOnly)

	assert.True(t, setup.IsProtocolStdout(server), "the stamped command")
	assert.True(t, setup.IsProtocolStdout(start), "a descendant of it (parent walk)")
	assert.False(t, setup.IsProtocolStdout(featureOnly), "the mcp feature stamp alone is not the exemption")
}

// TestConsentPromptDeferred_FileOnlyKeyIgnoresTelemetryEnabled proves
// TELEMETRY_ENABLED pre-answers consent only while telemetry.enabled may come
// from the environment (spec 0214 D11).
func TestConsentPromptDeferred_FileOnlyKeyIgnoresTelemetryEnabled(t *testing.T) {
	// Not parallel: sets TELEMETRY_ENABLED and neutralises CI.
	t.Setenv("CI", "")
	t.Setenv("TELEMETRY_ENABLED", "true")

	props := consentProps(t, "", true)
	props.IO = promptIO("y")
	require.True(t, consentPromptDeferred(props, props.Config.View()), "the variable pre-answers consent")

	props.Tool.Config.FileOnly = []string{"telemetry.enabled"}
	assert.False(t, consentPromptDeferred(props, props.Config.View()), "a file-only key is asked, whatever the variable says")
}
