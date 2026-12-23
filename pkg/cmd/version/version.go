package version

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/output"

	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	ver "gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

const (
	// explicitCheckTimeout is the maximum time allowed for the opt-in
	// `--check` probe, which the caller runs precisely to test whether
	// the release source is reachable, so it keeps the previous generous
	// budget. The passive default check uses the much shorter shared
	// setup.VersionCheckTimeout: there it only bounds a courtesy
	// annotation on an otherwise-local command.
	explicitCheckTimeout = 60 * time.Second
)

// VersionInfo holds version details for structured output.
type VersionInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
	Date    string `json:"date,omitempty"`
	Latest  string `json:"latest,omitempty"`
	Current bool   `json:"current"`
	// CheckFailed marks a degraded response: the latest-version check was
	// attempted but the release source could not be reached, so Latest is
	// absent and Current is false because the answer is unknown — scripts
	// must not read this as "up to date" or "behind".
	CheckFailed bool `json:"check_failed,omitempty"`
	// CheckSkipped marks a response that made no release-source call because
	// the tool is running in CI (the --ci flag, the ci config key, or
	// CI=true). Latest is absent and Current is unknown, as for CheckFailed.
	CheckSkipped bool `json:"check_skipped,omitempty"`
	// ManagedBy is the manager the environment says installed the binary,
	// and Upgrade its upgrade command (spec 0217 D3).
	ManagedBy string `json:"managed_by,omitempty"`
	Upgrade   string `json:"upgrade,omitempty"`
	// PluginsUnverified marks a build whose plugin host runs plugins without
	// checking who signed them (spec 0223 D68).
	PluginsUnverified bool `json:"plugins_unverified,omitempty"`
	// PluginsPreview marks a build that hosts plugins while the feature is a
	// preview (spec 0223 D69).
	PluginsPreview bool `json:"plugins_preview,omitempty"`
	// PluginsNoKey marks a host built with verification on and no plugin key,
	// which refuses every plugin (spec 0223 D71).
	PluginsNoKey bool `json:"plugins_no_key,omitempty"`
}

// markPluginHost says what version reports of a build that hosts plugins.
func markPluginHost(props *p.Props, info *VersionInfo) {
	if !props.GetFeatures().Enabled(p.PluginsCmd) {
		return
	}

	info.PluginsPreview = true
	info.PluginsNoKey = !props.Tool.Plugins.Unverified && len(props.Tool.Plugins.Keys) == 0
}

// inCI agrees with the root's gate: the --ci flag or ci config key through the
// config layers, and the bare CI=true variable.
func inCI(props *p.Props) bool {
	if props.Config != nil && props.Config.View().GetBool("ci") {
		return true
	}

	return os.Getenv("CI") == "true"
}

// NewCmdVersion creates the version command that displays build information.
func NewCmdVersion(props *p.Props) *setup.Command {
	// Version is a nilable interface field. The root defaults it, but guard here
	// too (belt-and-braces) so a downstream constructing the version command
	// from a hand-built Props does not panic dereferencing a nil Version.
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print version, commit, and build date",
		Long: `Print the running binary's version, commit, and build date, as injected
at build time via ldflags. Unless the update command is disabled or this
is a development build, it also contacts the configured release source to
report whether a newer version is available. That check is best-effort:
when the release source is unreachable the local details are still
printed and the command exits successfully. Pass --check to make an
unreachable release source a hard error instead (useful for scripted
update probes); --check also contacts the release source on development
builds.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, _ := cmd.Flags().GetString("output")
			check, _ := cmd.Flags().GetBool("check")
			out := output.New(output.WithWriter(cmd.OutOrStdout()), output.WithFormat(output.Format(format)))

			info := &VersionInfo{
				Version: props.Version.GetVersion(),
				Commit:  props.Version.GetCommit(),
				Date:    props.Version.GetDate(),
				Current: true,

				PluginsUnverified: props.Tool.Plugins.Unverified,
			}
			markPluginHost(props, info)

			if localOnly(props, info, check) {
				return writeVersion(out, info)
			}

			// CI is the one environment the tool has agreed to make no
			// network call in (the pre-run check, telemetry consent), and
			// version was the exception; --check still asks, since it is an
			// explicit request. Not throttled by the check interval: version
			// is a diagnostic, and "live" is what it should mean.
			if !check && inCI(props) {
				props.Logger.Info("live version check skipped: CI environment detected")

				info.CheckSkipped = true

				return writeVersion(out, info)
			}

			timeout := setup.VersionCheckTimeout
			if check {
				timeout = explicitCheckTimeout
			}

			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()

			latest, err := fetchLatestVersion(ctx, props)
			if err != nil {
				if check {
					return errors.Wrap(err, "unable to fetch latest version")
				}

				// Degrade: the local details are already in hand, so an
				// unreachable release source must not turn a local
				// diagnostic command into a failure. Latest stays empty,
				// Current is false (unknown, not "behind"), and the
				// single warning below is the only trace of the failure.
				props.Logger.Warn("failed to check latest version", "error", err)

				info.Current = false
				info.CheckFailed = true

				return writeVersion(out, info)
			}

			info.Latest = latest
			// Semver precedence, not string equality: v1.0.0+dirty is v1.0.0.
			info.Current = ver.CompareVersions(info.Version, latest) >= 0

			if !info.Current {
				props.Logger.Warn("a new version is available", "version", latest)
			}

			return writeVersion(out, info)
		},
	}

	// version performs (and prints) its own latest-version lookup, so the
	// pre-run's update check would be redundant noise before it.
	setup.MarkSkipUpdateCheck(cmd)

	cmd.Flags().Bool("check", false,
		"fail with a non-zero exit when the release source is unreachable (also checks on development builds)")

	// "" feature: version is a generic built-in (no feature-specific middleware).
	return setup.IncludeInMCPByDefault(setup.AnnotateMCP(setup.Wrap("", cmd), setup.MCPReadOnly()))
}

// localOnly fills in what is known without the release source, and reports
// whether to stop there. --check bypasses the development-build and
// managed-install skips (spec 0217 D3), so a maintainer can probe the release
// source from either; the disabled-update fast path always skips the network.
func localOnly(props *p.Props, info *VersionInfo, check bool) bool {
	managed := false

	if m, ok := setup.ManagedInstallFromEnv(props.Tool.EnvPrefix); ok {
		info.ManagedBy, info.Upgrade = m.Manager, m.Upgrade
		managed = true
	}

	return !props.GetFeatures().Enabled(p.UpdateCmd) || ((managed || props.Version.IsDevelopment()) && !check)
}

// fetchLatestVersion constructs the self-updater and asks the release source
// for the latest version string. Both failure modes — cannot construct the
// updater, cannot reach the release source — are the same condition from the
// caller's point of view: the latest-version lookup is unavailable.
func fetchLatestVersion(ctx context.Context, props *p.Props) (string, error) {
	updater, err := setup.NewUpdater(ctx, props, "", false)
	if err != nil {
		return "", err
	}

	return updater.GetLatestVersionString(ctx)
}

// writeVersion emits the standard success envelope for the version command.
func writeVersion(out *output.Renderer, info *VersionInfo) error {
	return out.Write(output.Response{
		Status:  output.StatusSuccess,
		Command: "version",
		Data:    info,
	}, func(w io.Writer) {
		printVersionText(w, info)
	})
}

func printVersionText(w io.Writer, info *VersionInfo) {
	_, _ = fmt.Fprintf(w, "Version: %s\n", info.Version)

	if info.Commit != "" {
		_, _ = fmt.Fprintf(w, "Build:   %s\n", info.Commit)
	}

	if info.Date != "" {
		_, _ = fmt.Fprintf(w, "Date:    %s\n", info.Date)
	}

	if info.Latest != "" && !info.Current {
		_, _ = fmt.Fprintf(w, "Latest:  %s (update available)\n", info.Latest)
	}

	switch {
	case info.ManagedBy != "" && info.Upgrade != "":
		_, _ = fmt.Fprintf(w, "Managed: %s (upgrade with: %s)\n", info.ManagedBy, info.Upgrade)
	case info.ManagedBy != "":
		_, _ = fmt.Fprintf(w, "Managed: %s\n", info.ManagedBy)
	}

	printPluginHost(w, info)
}

func printPluginHost(w io.Writer, info *VersionInfo) {
	for _, line := range []struct {
		when bool
		text string
	}{
		{info.PluginsPreview, "a preview feature, " + pluginfeature.PreviewReason},
		{info.PluginsUnverified, "verification off, plugins run without a signature check"},
		{info.PluginsNoKey, "no plugin key, every plugin is refused"},
	} {
		if line.when {
			_, _ = fmt.Fprintln(w, "Plugins: "+line.text)
		}
	}
}
