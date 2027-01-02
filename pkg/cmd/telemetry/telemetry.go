// Package telemetry provides the `telemetry` command group for managing
// pseudonymous usage telemetry: enable, disable, status, and reset subcommands.
// Telemetry is opt-in; `reset` clears local state and requests deletion of
// previously sent data.
package telemetry

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/output"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	setuptelemetry "gitlab.com/phpboyscout/go-tool-base/pkg/setup/telemetry"
	"gitlab.com/phpboyscout/go-tool-base/pkg/telemetry"
)

const resetTimeout = 10 * time.Second

// NewCmdTelemetry creates the telemetry command group.
func NewCmdTelemetry(p *props.Props) *setup.Command {
	cmd := &cobra.Command{
		Use:   "telemetry",
		Short: "Manage pseudonymous usage telemetry",
		Long: `Manage opt-in pseudonymous usage analytics for this tool.

Telemetry is off unless you opt in. Use the enable, disable, status, and reset
subcommands to turn collection on or off, inspect the current state, and clear
local data while requesting remote deletion.`,
		RunE: setup.GroupRunE,
	}

	telCmd := setup.Wrap(props.TelemetryCmd, cmd)
	// Subcommands are wrapped with the parent's feature key so every
	// telemetry command carries the same middleware.
	telCmd.Register(
		setup.AnnotateMCP(setup.Wrap(props.TelemetryCmd, newEnableCmd(p)), setup.MCPLocalWrite()),
		setup.AnnotateMCP(setup.Wrap(props.TelemetryCmd, newDisableCmd(p)), setup.MCPLocalWrite()),
		setup.IncludeInMCPByDefault(setup.AnnotateMCP(setup.Wrap(props.TelemetryCmd, newStatusCmd(p)), setup.MCPReadOnly())),
		setup.Wrap(props.TelemetryCmd, newResetCmd(p)),
	)

	return telCmd
}

func newEnableCmd(p *props.Props) *cobra.Command {
	return &cobra.Command{
		Use:   "enable",
		Short: "Enable pseudonymous usage telemetry",
		Long: `Opt in to pseudonymous usage telemetry for this tool.

No personally identifiable information is collected. The setting is written to
your own config file and takes effect immediately. A project file is never
changed, so one that turns telemetry off still does.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return setTelemetryEnabled(cmd.Context(), p, true, cmd.OutOrStdout())
		},
	}
}

func newDisableCmd(p *props.Props) *cobra.Command {
	return &cobra.Command{
		Use:   "disable",
		Short: "Disable usage telemetry",
		Long: `Opt out of usage telemetry for this tool.

The setting is written to your own config file. If a project file you trust
turns telemetry on, it is turned off there too, which ends that file's trust.

Any buffered or spilled events are discarded immediately. Tools whose authors
enforce telemetry by organisation policy cannot be disabled here.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if p.Tool.Telemetry.ForceEnabled {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Telemetry is enforced by your organisation and cannot be disabled.")

				return nil
			}

			if err := setTelemetryEnabled(cmd.Context(), p, false, cmd.OutOrStdout()); err != nil {
				return err
			}

			// Immediately drop all buffered and spilled events — the user's
			// withdrawal of consent is immediate and total.
			_ = p.Collector.Drop()

			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "All pending events have been discarded.")

			return nil
		},
	}
}

func newStatusCmd(p *props.Props) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show current telemetry status",
		Long: `Show whether telemetry is enabled, the hashed machine ID, and the active
backend.

Use this to confirm your opt-in state and whether collection is local-only. If
an environment variable or the tool's author decided either one, it says so.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			state := setup.ResolveTelemetry(p)
			status := statusView{
				Enabled:     state.Enabled,
				EnabledBy:   state.EnabledBy,
				LocalOnly:   state.LocalOnly,
				LocalOnlyBy: state.LocalOnlyBy,
				MachineID:   telemetry.HashedMachineID(),
				Backend:     p.Collector.BackendInfo(),
			}

			format, _ := cmd.Flags().GetString("output")
			out := output.New(output.WithWriter(cmd.OutOrStdout()), output.WithFormat(output.Format(format)))

			return out.Write(output.Response{
				Status:  output.StatusSuccess,
				Command: "telemetry status",
				Data:    status,
			}, status.writeText)
		},
	}
}

// statusView is the `telemetry status` payload for structured output.
type statusView struct {
	Enabled     bool   `json:"enabled"`
	EnabledBy   string `json:"enabled_by,omitempty"`
	LocalOnly   bool   `json:"local_only"`
	LocalOnlyBy string `json:"local_only_by,omitempty"`
	MachineID   string `json:"machine_id"`
	Backend     string `json:"backend"`
}

func (s statusView) writeText(w io.Writer) {
	switch {
	case !s.Enabled:
		_, _ = fmt.Fprintln(w, "Telemetry: disabled")
	case s.LocalOnly:
		_, _ = fmt.Fprintln(w, "Telemetry: enabled (local-only)")
	default:
		_, _ = fmt.Fprintln(w, "Telemetry: enabled")
	}

	if s.EnabledBy != "" {
		_, _ = fmt.Fprintln(w, "Turned "+onOff(s.Enabled)+" by: "+s.EnabledBy)
	}

	if s.Enabled && s.LocalOnlyBy != "" {
		_, _ = fmt.Fprintln(w, "Local-only turned "+onOff(s.LocalOnly)+" by: "+s.LocalOnlyBy)
	}

	_, _ = fmt.Fprintln(w, "Machine ID: "+s.MachineID)
	_, _ = fmt.Fprintln(w, "Backend: "+s.Backend)
}

func onOff(on bool) string {
	if on {
		return "on"
	}

	return "off"
}

func newResetCmd(p *props.Props) *cobra.Command {
	return &cobra.Command{
		Use:   "reset",
		Short: "Clear local telemetry data and request remote deletion",
		Long: "Clears all local telemetry data (buffered events, spill files, " +
			"local-only logs) and sends a data deletion request to the remote " +
			"backend. Telemetry is disabled after reset.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			machineID := telemetry.HashedMachineID()

			// 1. Drop all local data
			_ = p.Collector.Drop()

			// Clear local-only log if it exists
			if dataDir := setup.TelemetryDir(p.FS, p.Tool); dataDir != "" {
				_ = os.Remove(filepath.Join(dataDir, "telemetry.log"))
			}

			// 2. Send deletion request via configured requestor
			requestor := buildDeletionRequestor(p)

			ctx, cancel := context.WithTimeout(cmd.Context(), resetTimeout)
			defer cancel()

			out := cmd.OutOrStdout()

			if err := requestor.RequestDeletion(ctx, machineID); err != nil {
				_, _ = fmt.Fprintln(out, "Deletion request could not be sent: "+err.Error())

				if p.Tool.Help != nil {
					if msg := p.Tool.Help.SupportMessage(); msg != "" {
						_, _ = fmt.Fprintln(out, "For manual deletion: "+msg)
					}
				}
			} else {
				_, _ = fmt.Fprintln(out, "Deletion request sent for machine ID: "+machineID)
			}

			// 3. Disable telemetry (unless force-enabled by the tool author)
			if p.Tool.Telemetry.ForceEnabled {
				_, _ = fmt.Fprintln(out, "Local telemetry data cleared. Telemetry remains enabled per organisation policy.")
			} else {
				_, _ = fmt.Fprintln(out, "Local telemetry data cleared.")

				return setTelemetryEnabled(cmd.Context(), p, false, out)
			}

			return nil
		},
	}
}

// setTelemetryEnabled saves the choice and says what it did.
func setTelemetryEnabled(ctx context.Context, p *props.Props, enabled bool, out io.Writer) error {
	saved, err := setuptelemetry.SaveChoice(ctx, p, enabled)
	if err != nil {
		return err
	}

	switch {
	case saved.OverriddenBy != "" && enabled:
		_, _ = fmt.Fprintf(out, "Your choice is saved, but telemetry is still off here: %s turns it off%s.\n",
			saved.OverriddenBy, projectFileNote(p, saved.OverriddenBy))
	case saved.OverriddenBy != "":
		_, _ = fmt.Fprintf(out, "Your choice is saved, but telemetry is still on here: %s turns it on.\n", saved.OverriddenBy)
	case enabled:
		_, _ = fmt.Fprintln(out, "Telemetry enabled. Thank you for helping improve "+p.Tool.Name+"!")
		_, _ = fmt.Fprintln(out, "No personally identifiable information is collected.")
	default:
		_, _ = fmt.Fprintln(out, "Telemetry disabled.")
	}

	reportProjectFile(out, p, saved)

	return nil
}

func projectFileNote(p *props.Props, source string) string {
	if !setup.IsProjectConfigName(source, p.Tool.Name) {
		return ""
	}

	return ", and this command never changes a project file"
}

func reportProjectFile(out io.Writer, p *props.Props, saved setuptelemetry.SavedChoice) {
	if saved.ProjectFile == "" {
		return
	}

	_, _ = fmt.Fprintf(out, "%s turned telemetry on too, so it is now off there as well.\n", saved.ProjectFile)

	if !saved.TrustWithdrawn {
		return
	}

	_, _ = fmt.Fprint(out, "That file has changed, so it is no longer trusted and its security-sensitive keys are ignored.")

	if p.GetFeatures().Enabled(props.ConfigCmd) {
		_, _ = fmt.Fprintf(out, " To trust it again, run \"%s config trust\".", p.Tool.Name)
	}

	_, _ = fmt.Fprintln(out)
}

// buildDeletionRequestor constructs the appropriate DeletionRequestor.
// Uses the tool-author's custom requestor if configured, otherwise falls back
// to sending a data.deletion_request event through a noop backend (best-effort).
func buildDeletionRequestor(p *props.Props) telemetry.DeletionRequestor {
	if p.Tool.Telemetry.DeletionRequestor != nil {
		raw := p.Tool.Telemetry.DeletionRequestor(p)

		if r, ok := raw.(telemetry.DeletionRequestor); ok {
			return r
		}

		p.Logger.Warn("TelemetryConfig.DeletionRequestor did not return a telemetry.DeletionRequestor; falling back to event-based")
	}

	// Fall back to event-based deletion request.
	// Use the HTTP backend if an endpoint is configured, otherwise noop.
	var backend telemetry.Backend

	switch {
	case p.Tool.Telemetry.Endpoint != "":
		backend = telemetry.NewHTTPBackend(p.Tool.Telemetry.Endpoint, logger.ToSlog(p.Logger))
	default:
		backend = telemetry.NewNoopBackend()
	}

	return telemetry.NewEventDeletionRequestor(backend)
}
