// Package doctor provides a diagnostic command that validates configuration,
// checks environment health, and reports runtime details.
package doctor

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/credentials"
	"gitlab.com/phpboyscout/go/output"

	"gitlab.com/phpboyscout/go/features"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// CheckStatus is the outcome of a diagnostic check.
type CheckStatus = string

const (
	CheckPass CheckStatus = "pass"
	CheckWarn CheckStatus = "warn"
	CheckFail CheckStatus = "fail"
	CheckSkip CheckStatus = "skip"
)

// CheckResult is an alias for the registry's CheckResult type.
type CheckResult = setup.CheckResult

// CheckFunc is an alias for the registry's CheckFunc type.
type CheckFunc = setup.CheckFunc

// DoctorReport contains all check results.
type DoctorReport struct {
	Tool    string        `json:"tool"`
	Version string        `json:"version"`
	Checks  []CheckResult `json:"checks"`
}

// NewCmdDoctor creates the doctor command.
func NewCmdDoctor(props *p.Props) *setup.Command {
	var failOnFlag string

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check environment and configuration health",
		Long: `Run diagnostic checks that validate the Go runtime, configuration,
credentials, Git availability, and feature-specific health, then print a
per-check pass/warn/fail/skip report. Run it when a tool misbehaves to
pinpoint a misconfigured or missing dependency.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			threshold := DefaultFailThreshold(credentials.IsCI())

			if failOnFlag != "" {
				parsed, err := ParseFailThreshold(failOnFlag)
				if err != nil {
					return err
				}

				threshold = parsed
			}

			format, _ := cmd.Flags().GetString("output")
			out := output.New(output.WithWriter(props.GetIO().Out()), output.WithFormat(output.Format(format)))

			report := RunChecks(cmd.Context(), props)
			if skipped := checkSkippedCommands(cmd.Root()); skipped != nil {
				report.Checks = append(report.Checks, *skipped)
			}

			// The report is printed whatever the verdict — a gate that
			// suppresses the diagnosis it is gating on would be useless.
			if err := out.Write(output.Response{
				Status:  output.StatusSuccess,
				Command: "doctor",
				Data:    report,
			}, func(w io.Writer) {
				PrintReport(w, report)
			}); err != nil {
				return err
			}

			if threshold.Exceeded(report) {
				return ErrDoctorFoundProblems
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&failOnFlag, "fail-on", "",
		"exit non-zero when a check is this bad or worse: none, fail, warn "+
			"(default: warn under CI, fail otherwise)")

	// A diagnostics run inspects the install it has; a pre-run network update
	// check (and its spinner) would only obscure the report. The stamp covers
	// the whole doctor subtree via SkipUpdateCheck's parent-chain walk.
	setup.MarkSkipUpdateCheck(cmd)

	// A missing config file is one of the things doctor diagnoses, so the
	// root's missing-config gate must not refuse the run before it starts.
	setup.SkipConfigCheck(cmd)

	doctorCmd := setup.IncludeInMCPByDefault(setup.AnnotateMCP(setup.Wrap(p.DoctorCmd, cmd), setup.MCPReadOnly()))

	// `doctor report` — the paste-ready, redacted support bundle that wraps the
	// health verdict with a config/paths/flags state dump. Registered (not raw
	// AddCommand'd) so it inherits the global middleware chain — timing,
	// telemetry, panic recovery — exactly like every other subcommand.
	doctorCmd.Register(setup.Wrap(p.DoctorCmd, NewCmdReport(props)))

	return doctorCmd
}

// RunChecks executes all diagnostic checks and returns a report.
func RunChecks(ctx context.Context, props *p.Props) *DoctorReport {
	report := &DoctorReport{
		Tool: props.Tool.Name,
	}

	report.Version = props.Version.GetVersion()

	// Run built-in checks
	for _, check := range DefaultChecks(props) {
		report.Checks = append(report.Checks, check(ctx, props))
	}

	// Run registered checks from the feature registry
	for _, check := range discoverChecks(props) {
		report.Checks = append(report.Checks, check(ctx, props))
	}

	return report
}

// checkSkippedCommands fails when the root left off a command a feature found
// at run time because its name was taken (spec 0223 D26). It reports nothing
// when every one was attached.
func checkSkippedCommands(root *cobra.Command) *CheckResult {
	notes := setup.SkippedCommands(root)
	if len(notes) == 0 {
		return nil
	}

	return &CheckResult{
		Name:    "Command names",
		Status:  CheckFail,
		Message: fmt.Sprintf("%d command(s) found at run time were left off because the name is taken", len(notes)),
		Details: strings.Join(notes, "\n"),
	}
}

// discoverChecks returns the check functions the enabled features contributed,
// in feature order.
func discoverChecks(props *p.Props) []CheckFunc {
	var checks []CheckFunc

	for _, d := range props.GetFeatures().EnabledDescriptors() {
		providers, _ := features.ContributionsOf[setup.CheckProvider](props.GetFeatures(), d.FeatureID(), setup.SlotCheck)
		for _, provider := range providers {
			checks = append(checks, provider(props)...)
		}
	}

	return checks
}

// DefaultChecks returns the standard set of diagnostic checks, tailored to the
// tool's enabled features. The always-on checks validate state every tool has
// (the Go runtime, configuration presence, credential hygiene, config-dir
// permissions). Feature-specific checks skip themselves when their feature is
// disabled, so a default-features tool has nothing said to it about chat
// providers. The parameter is kept for callers and downstream check lists.
//
// Git availability is deliberately NOT a built-in check: it is only meaningful
// to a tool with a git-consuming feature, so such tools register their own via
// setup.RegisterChecks rather than every tool warning about a missing git.
func DefaultChecks(_ *p.Props) []CheckFunc {
	checks := []CheckFunc{
		checkGoVersion,
		checkConfig,
		checkStrayEnvVariables,
		checkFileOnlyKeys,
		checkNotFromProjectKeys,
		checkConfigStack,
		checkURLValues,
		checkNoLiteralCredentials,
		checkCredentialResolution,
		checkPermissions,
		checkForgeAdapters,
		checkReleaseSource,
		checkRequireSignature,
		checkKeyRotation,
		checkChatProviders,
	}

	return checks
}

// PrintReport writes a human-readable report to the given writer.
func PrintReport(w io.Writer, report *DoctorReport) {
	_, _ = fmt.Fprintf(w, "%s %s\n\n", report.Tool, report.Version)

	for _, check := range report.Checks {
		var icon string

		switch check.Status {
		case CheckPass:
			icon = "[OK]"
		case CheckWarn:
			icon = "[!!]"
		case CheckFail:
			icon = "[FAIL]"
		case CheckSkip:
			icon = "[SKIP]"
		}

		_, _ = fmt.Fprintf(w, "  %s %s: %s\n", icon, check.Name, check.Message)

		if check.Details != "" {
			_, _ = fmt.Fprintf(w, "       %s\n", strings.ReplaceAll(check.Details, "\n", "\n       "))
		}
	}
}
