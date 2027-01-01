package root

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	forgetest "gitlab.com/phpboyscout/go/forge/test"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	ver "gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// TestCheckForUpdates_UpToDate exercises the happy path where the running
// binary already matches the latest release: no error, no exit, and the latest
// version is reported via the logger.
func TestCheckForUpdates_UpToDate(t *testing.T) {
	t.Setenv("CI", "")

	provider := forgetest.New(forgetest.WithRelease("v1.0.0"))
	props := newUpdateProps(t, "v1.0.0", provider)
	props.IO = promptIO("")
	state := newRootState()
	result := checkForUpdates(context.Background(), mkUpdateCmd(t), props, state)

	require.NotNil(t, result)
	require.NoError(t, result.Error)
	assert.False(t, result.ShouldExit)
	assert.False(t, result.HasUpdated)
	assert.True(t, checkRan(props), "the check ran")
}

// TestCheckForUpdates_OutdatedDeclines covers the outdated branch under the
// default (disabled) policy: the latest version is newer than the running
// binary, so handleOutdatedVersion runs, logs availability, and records the
// cached version — but does not block or exit.
func TestCheckForUpdates_OutdatedDeclines(t *testing.T) {
	t.Setenv("CI", "")

	provider := forgetest.New(forgetest.WithRelease("v2.0.0"))
	props := newUpdateProps(t, "v1.0.0", provider)
	props.IO = promptIO("")
	state := newRootState()
	result := checkForUpdates(context.Background(), mkUpdateCmd(t), props, state)

	require.NotNil(t, result)
	// Default policy is "disabled": available update is logged, not blocked.
	require.NoError(t, result.Error)
	assert.False(t, result.ShouldExit)
	assert.True(t, checkRan(props), "the check ran")
}

// A build made before its release is published, or one whose release was
// withdrawn, is ahead of the latest. No policy asks or blocks.
func TestCheckForUpdates_AheadOfTheLatestRelease(t *testing.T) {
	t.Setenv("CI", "")

	for _, policy := range []p.UpdatePolicy{p.UpdatePolicyDisabled, p.UpdatePolicyPrompt, p.UpdatePolicyEnabled} {
		t.Run(string(policy), func(t *testing.T) {
			props := throttledProps(t, policy, "v3.0.0")

			for _, run := range []string{"checked", "throttled"} {
				log := logger.NewBuffer()
				props.Logger = log

				result := checkForUpdates(context.Background(), mkUpdateCmd(t), props, newRootState())

				require.NoError(t, result.Error, run)
				assert.False(t, result.ShouldExit, run)
				assert.False(t, log.Contains("a newer"), run)
				assert.False(t, log.Contains("out of date"), run)
				assert.Equal(t, "v2.0.0", setup.GetCheckedVersion(props.FS, props.Tool), run)
				assert.Equal(t, run == "checked", log.Contains("reports v2.0.0 as latest but you are running v3.0.0"), run)
			}
		})
	}
}

// A binary known not to be the latest counts as behind when the latest version
// can't be read.
func TestReportVersionCheck_BehindWhenTheLatestIsUnreadable(t *testing.T) {
	t.Parallel()

	props := newUpdateProps(t, "v3.0.0", forgetest.New())

	updater, err := setup.NewUpdater(t.Context(), props, "", false)
	require.NoError(t, err)

	_, err = updater.GetLatestVersionString(t.Context())
	require.Error(t, err)

	assert.True(t, reportVersionCheck(t.Context(), props, updater, false, "not the latest"))
}

// TestCheckForUpdates_SkippedWhenDevelopment proves the skip path: a
// development version short-circuits before any provider call.
func TestCheckForUpdates_SkippedWhenDevelopment(t *testing.T) {
	t.Parallel()

	provider := forgetest.New(forgetest.WithRelease("v2.0.0"))
	props := newUpdateProps(t, "v0.0.0-dev", provider)
	state := newRootState()
	result := checkForUpdates(context.Background(), mkUpdateCmd(t), props, state)

	require.NotNil(t, result)
	require.NoError(t, result.Error)
	assert.False(t, result.ShouldExit)
}

// TestWarnIfBehindCached covers the cached-version reminder path.
func TestWarnIfBehindCached(t *testing.T) {
	testutil.EachConfigDir(t, testWarnIfBehindCached)
}

func testWarnIfBehindCached(t *testing.T, style p.ConfigDir) {
	// Not parallel: writes the cached-version marker via HOME-derived dir.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	log := logger.NewBuffer()
	fs := afero.NewOsFs()
	props := &p.Props{
		Logger:  log,
		FS:      fs,
		Config:  testutil.StoreFromYAML(t, "{}\n"),
		Version: ver.NewInfo("v1.0.0", "", ""),
		Tool:    p.Tool{Name: "covcachetool", Config: p.ConfigSpec{Dir: style}},
	}

	// No cached version yet -> no warning.
	warnIfBehindCached(context.Background(), props, newRootState())
	assert.False(t, log.Contains("a newer"))

	// Record a newer cached version, then warn.
	require.NoError(t, setup.SetCheckedVersion(fs, props.Tool, "v2.0.0"))
	warnIfBehindCached(context.Background(), props, newRootState())
	assert.True(t, log.Contains("a newer"), "must warn when cached latest is newer than running binary")
}

// TestWarnIfBehindCached_DevelopmentSkips proves a development build never
// emits the cached reminder.
func TestWarnIfBehindCached_DevelopmentSkips(t *testing.T) {
	t.Parallel()

	log := logger.NewBuffer()
	props := &p.Props{
		Logger:  log,
		FS:      afero.NewMemMapFs(),
		Version: ver.NewInfo("v0.0.0-dev", "", ""),
		Tool:    p.Tool{Name: "covdevtool"},
	}

	warnIfBehindCached(context.Background(), props, newRootState())
	assert.False(t, log.Contains("a newer"))
}

// TestWarnIfBehindCached_NilVersion proves the nil-Version guard.
func TestWarnIfBehindCached_NilVersion(t *testing.T) {
	t.Parallel()

	log := logger.NewBuffer()
	props := &p.Props{
		Logger: log,
		FS:     afero.NewMemMapFs(),
		Tool:   p.Tool{Name: "covniltool"},
	}

	assert.NotPanics(t, func() { warnIfBehindCached(context.Background(), props, newRootState()) })
}

// TestRecordCheckedVersion_Outdated stores the latest version in the marker
// body when the binary is behind.
func TestRecordCheckedVersion_Outdated(t *testing.T) {
	// Not parallel: writes the marker via HOME-derived dir.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	provider := forgetest.New(forgetest.WithRelease("v2.0.0"))
	fs := afero.NewOsFs()
	props := &p.Props{
		Logger:  logger.NewBuffer(),
		FS:      fs,
		Config:  testutil.StoreFromYAML(t, "{}\n"),
		Version: ver.NewInfo("v1.0.0", "", ""),
		Tool:    updateTool(provider),
	}

	updater, err := setup.NewUpdater(context.Background(), props, "", false)
	require.NoError(t, err)

	recordCheckedVersion(context.Background(), props, updater, false)

	assert.Equal(t, "v2.0.0", setup.GetCheckedVersion(fs, props.Tool),
		"outdated check must cache the latest version in the marker body")
}

// TestRecordCheckedVersion_UpToDate clears the marker body when current.
func TestRecordCheckedVersion_UpToDate(t *testing.T) {
	testutil.EachConfigDir(t, testRecordCheckedVersion_UpToDate)
}

func testRecordCheckedVersion_UpToDate(t *testing.T, style p.ConfigDir) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	provider := forgetest.New(forgetest.WithRelease("v1.0.0"))
	fs := afero.NewOsFs()
	props := &p.Props{
		Logger:  logger.NewBuffer(),
		FS:      fs,
		Config:  testutil.StoreFromYAML(t, "{}\n"),
		Version: ver.NewInfo("v1.0.0", "", ""),
		Tool:    updateTool(provider),
	}

	props.Tool.Config.Dir = style

	// Seed a stale cached version that must be cleared.
	require.NoError(t, setup.SetCheckedVersion(fs, props.Tool, "v9.9.9"))

	updater, err := setup.NewUpdater(context.Background(), props, "", false)
	require.NoError(t, err)

	recordCheckedVersion(context.Background(), props, updater, true)

	assert.Empty(t, setup.GetCheckedVersion(fs, props.Tool),
		"up-to-date check must clear the cached version body")
}

// TestPerformUpdate_Success drives the self-update accept path entirely from
// the in-memory release source: a tar.gz binary asset is served and extracted,
// and the result flags exit-and-rerun. The install targets os.Executable, so a
// real filesystem here would overwrite the test binary (#114).
func TestPerformUpdate_Success(t *testing.T) {
	t.Parallel()

	const tool = "covupdtool"

	asset := forgetest.TarGzAsset(tool, tool, "#!/bin/sh\necho updated\n")
	provider := forgetest.New(forgetest.WithRelease("v2.0.0", asset))

	fs := afero.NewMemMapFs()
	props := &p.Props{
		Logger:  logger.NewBuffer(),
		FS:      fs,
		Config:  testutil.StoreFromYAML(t, "{}\n"),
		Version: ver.NewInfo("v1.0.0", "", ""),
		Tool: p.Tool{
			Name: tool,
			ReleaseSource: p.ReleaseSource{
				Type:  "github",
				Owner: "example",
				Repo:  tool,
			},
			ReleaseProvider: provider,
			Features: p.SetFeatures(
				p.Disable(p.InitCmd),
				p.Disable(p.McpCmd),
				p.Disable(p.DocsCmd),
				p.Disable(p.DoctorCmd),
				p.Disable(p.TelemetryCmd),
				p.Disable(p.ChangelogCmd),
			),
		},
	}

	state := newRootState()
	result := &UpdateCheckResult{}

	performUpdate(context.Background(), props, result, state)

	require.NoError(t, result.Error)
	assert.True(t, state.redirectingToUpdate)
	assert.True(t, result.HasUpdated)
	assert.True(t, result.ShouldExit)
}

// TestPerformUpdate_DownloadError covers the failure tail: a provider that
// errors on download surfaces result.Error without HasUpdated/ShouldExit.
func TestPerformUpdate_DownloadError(t *testing.T) {
	t.Parallel()

	const tool = "covupderrtool"

	asset := forgetest.TarGzAsset(tool, tool, "binary")
	provider := forgetest.New(
		forgetest.WithRelease("v2.0.0", asset),
		forgetest.WithDownloadError(assertErr{}),
	)

	fs := afero.NewMemMapFs()
	props := &p.Props{
		Logger:  logger.NewBuffer(),
		FS:      fs,
		Config:  testutil.StoreFromYAML(t, "{}\n"),
		Version: ver.NewInfo("v1.0.0", "", ""),
		Tool: p.Tool{
			Name: tool,
			ReleaseSource: p.ReleaseSource{
				Type:  "github",
				Owner: "example",
				Repo:  tool,
			},
			ReleaseProvider: provider,
			Features:        p.SetFeatures(p.Disable(p.InitCmd), p.Disable(p.TelemetryCmd)),
		},
	}

	state := newRootState()
	result := &UpdateCheckResult{}

	performUpdate(context.Background(), props, result, state)

	require.Error(t, result.Error, "a failed download must surface result.Error")
	assert.False(t, result.HasUpdated)
	assert.False(t, result.ShouldExit)
}

// updateTool returns Tool metadata wired for hermetic self-update tests: a
// release source the injected provider satisfies, with the update command
// enabled and other prompt/network features off.
func updateTool(provider *forgetest.Source) p.Tool {
	return p.Tool{
		Name:   "covtool",
		Config: p.ConfigSpec{Dir: p.ConfigDirXDG},
		ReleaseSource: p.ReleaseSource{
			Type:  "github",
			Owner: "example",
			Repo:  "covtool",
		},
		ReleaseProvider: provider,
		Features: p.SetFeatures(
			p.Disable(p.InitCmd),
			p.Disable(p.McpCmd),
			p.Disable(p.DocsCmd),
			p.Disable(p.DoctorCmd),
			p.Disable(p.TelemetryCmd),
		),
	}
}

// TestCheckForUpdates_FailureStampsTheThrottle: a check that fails still
// records that it ran, so a broken release source is retried at the check
// interval rather than on every invocation. Before the stamp, every command
// re-ran the failing check, and with it re-resolved the credential, a
// keychain read per command for a keychain-backed configuration.
func TestCheckForUpdates_FailureStampsTheThrottle(t *testing.T) {
	// Not parallel: the marker lives under the HOME-derived config dir.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CI", "")

	provider := forgetest.New() // no release to report: the check fails
	props := newUpdateProps(t, "v1.0.0", provider)
	props.IO = promptIO("")
	cmd := mkUpdateCmd(t)

	require.False(t, setup.SkipUpdateCheck(props.FS, props.Tool, cmd, 24*time.Hour), "no marker yet")

	result := checkForUpdates(context.Background(), cmd, props, newRootState())
	require.NotNil(t, result)
	require.NoError(t, result.Error, "a failed passive check never fails the command")

	assert.True(t, setup.SkipUpdateCheck(props.FS, props.Tool, cmd, 24*time.Hour),
		"the failed check is stamped, so the next invocation inside the interval skips it")
}

// TestCheckForUpdates_FailureKeepsTheCachedVersion: the stamp on failure must
// not lose the latest version an earlier check cached, or a transient failure
// would silence the out-of-date reminder.
func TestCheckForUpdates_FailureKeepsTheCachedVersion(t *testing.T) {
	testutil.EachConfigDir(t, testCheckForUpdates_FailureKeepsTheCachedVersion)
}

func testCheckForUpdates_FailureKeepsTheCachedVersion(t *testing.T, style p.ConfigDir) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CI", "")

	provider := forgetest.New()
	props := newUpdateProps(t, "v1.0.0", provider)
	props.Tool.Config.Dir = style
	props.IO = promptIO("")
	cmd := mkUpdateCmd(t)

	// An old marker carrying a cached version: old enough that the check runs.
	require.NoError(t, setup.SetCheckedVersion(props.FS, props.Tool, "v2.0.0"))
	marker := filepath.Join(setup.ConfigDir(props.Tool), "last_checked")
	stale := time.Now().Add(-48 * time.Hour)
	require.NoError(t, props.FS.Chtimes(marker, stale, stale))
	require.False(t, setup.SkipUpdateCheck(props.FS, props.Tool, cmd, 24*time.Hour), "the marker is stale, so the check runs")

	checkForUpdates(context.Background(), cmd, props, newRootState())

	assert.Equal(t, "v2.0.0", setup.GetCheckedVersion(props.FS, props.Tool), "the cached version survives a failed check")
	assert.True(t, setup.SkipUpdateCheck(props.FS, props.Tool, cmd, 24*time.Hour), "and the marker is fresh")
}
