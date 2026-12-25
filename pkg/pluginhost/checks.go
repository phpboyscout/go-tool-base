package pluginhost

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

const (
	checkPass = "pass"
	checkWarn = "warn"
	checkFail = "fail"
)

// Checks are doctor's plugin checks: the preview, verification off or no
// plugin key, partner keys left out, a key source with no WKD address, the
// trust files, every plugin that would be refused, and the stored revocation
// list (spec 0223 D26, D30, D53, D56, D62, D67, D68, D69, D71, D76).
func (h *Host) Checks() []setup.CheckFunc {
	return []setup.CheckFunc{
		func(context.Context, *props.Props) setup.CheckResult { return checkPreview() },
		func(context.Context, *props.Props) setup.CheckResult { return h.checkVerification() },
		func(context.Context, *props.Props) setup.CheckResult { return h.checkTrustFiles() },
		func(ctx context.Context, _ *props.Props) setup.CheckResult { return h.checkPlugins(ctx) },
		func(ctx context.Context, _ *props.Props) setup.CheckResult { return h.checkRevocation(ctx) },
	}
}

func (h *Host) checkVerification() setup.CheckResult {
	const name = "Plugin verification"

	if h.Tool.Plugins.Unverified {
		return setup.CheckResult{Name: name, Status: checkFail, Message: UnverifiedWarning(h.Tool.Name)}
	}

	keys, err := LoadKeys(h.Tool.Plugins)
	if err != nil {
		return setup.CheckResult{Name: name, Status: checkFail, Message: err.Error()}
	}

	if source := h.Tool.Plugins.KeySource; source != "" && source != props.PluginKeySourceDefault {
		if _, err := h.KeyEmail(); err != nil {
			return setup.CheckResult{Name: name, Status: checkFail, Message: "key source " + source + " has no WKD address: " + err.Error()}
		}
	}

	if refused := keys.Refused(); len(refused) > 0 {
		return setup.CheckResult{
			Name: name, Status: checkFail,
			Message: fmt.Sprintf("%d partner key(s) built into the tool are ignored", len(refused)),
			Details: joinErrors(refused),
		}
	}

	return setup.CheckResult{Name: name, Status: checkPass, Message: "plugins are checked against the keys the tool was built with"}
}

func checkPreview() setup.CheckResult {
	return setup.CheckResult{Name: "Plugin host", Status: checkWarn, Message: PreviewNotice}
}

func (h *Host) checkTrustFiles() setup.CheckResult {
	const name = "Plugin trust files"

	files, err := h.TrustFiles()
	if err != nil {
		return setup.CheckResult{Name: name, Status: checkFail, Message: err.Error()}
	}

	if overrides := files.Overrides(); len(overrides) > 0 {
		return setup.CheckResult{
			Name: name, Status: checkWarn,
			Message: "trusted in both files: " + strings.Join(overrides, ", "),
			Details: "The record whose digest matches the plugin's build applies, and your own when both match.",
		}
	}

	return setup.CheckResult{Name: name, Status: checkPass, Message: "readable"}
}

func (h *Host) checkPlugins(ctx context.Context) setup.CheckResult {
	const name = "Plugins"

	found, err := h.Discover()
	if err != nil {
		return setup.CheckResult{Name: name, Status: checkFail, Message: err.Error()}
	}

	if len(found.Plugins) == 0 {
		return setup.CheckResult{Name: name, Status: checkPass, Message: "none installed in " + h.PluginDir()}
	}

	var refused []error

	for _, plugin := range found.Plugins {
		if _, err := h.Prepare(ctx, plugin.Name); err != nil {
			refused = append(refused, err)
		}
	}

	if len(refused) > 0 {
		return setup.CheckResult{
			Name: name, Status: checkFail,
			Message: fmt.Sprintf("%d of %d plugin(s) would be refused", len(refused), len(found.Plugins)),
			Details: joinErrors(refused),
		}
	}

	return setup.CheckResult{Name: name, Status: checkPass, Message: fmt.Sprintf("%d plugin(s) trusted", len(found.Plugins))}
}

func joinErrors(errs []error) string {
	lines := make([]string, 0, len(errs))
	for _, err := range errs {
		lines = append(lines, err.Error())
	}

	return strings.Join(lines, "\n")
}

func noAuthorityRevocation(name string, configured bool) setup.CheckResult {
	if !configured {
		return setup.CheckResult{
			Name: name, Status: checkPass,
			Message: "this tool has no revocation authority, so it reads no plugin revocation list",
		}
	}

	return setup.CheckResult{
		Name: name, Status: checkWarn,
		Message: "this tool has no revocation authority, so it cannot verify a plugin revocation list",
		Details: "The tool's author sets one with gtb enable plugins --revocation-authority.",
	}
}

func unverifiedRevocation(name string, configured bool) setup.CheckResult {
	status := checkPass
	if configured {
		status = checkWarn
	}

	return setup.CheckResult{
		Name: name, Status: status,
		Message: "plugin verification is off, so this tool reads no plugin revocation list",
	}
}

// checkRevocation reports what the plugin revocation record revokes. A tool that
// embeds a list or names a keys site but has no revocation authority is warned,
// since it can verify neither (spec 0223 D76).
func (h *Host) checkRevocation(ctx context.Context) setup.CheckResult {
	const name = "Plugin revocation"

	configured := len(h.Tool.Plugins.RevocationList) > 0 || h.Tool.Plugins.RevocationListURL != ""
	if h.Tool.Plugins.Unverified {
		return unverifiedRevocation(name, configured)
	}

	if h.Tool.Plugins.RevocationAuthority == "" {
		return noAuthorityRevocation(name, configured)
	}

	recordFile, err := revocationRecordFile(h.Tool.Plugins.RevocationAuthority)
	if err != nil {
		return setup.CheckResult{Name: name, Status: checkFail, Message: err.Error()}
	}

	record, err := h.revocations().Store.Load(ctx)
	if err != nil {
		return setup.CheckResult{Name: name, Status: checkFail, Message: err.Error()}
	}

	if message := h.ownVersionRevoked(record); message != "" {
		return setup.CheckResult{Name: name, Status: checkFail, Message: message}
	}

	if other := h.embeddedListTool(); other != "" && other != h.Tool.Name {
		return setup.CheckResult{
			Name: name, Status: checkWarn,
			Message: fmt.Sprintf("the plugin revocation list built into %s is for %s, so it is ignored; issue one for %s",
				h.Tool.Name, other, h.Tool.Name),
		}
	}

	if record.Epoch() == 0 {
		return setup.CheckResult{Name: name, Status: checkPass, Message: "no plugin revocation list has been applied yet"}
	}

	return setup.CheckResult{Name: name, Status: checkPass, Message: h.recordSummary(record, recordFile)}
}

// ownVersionRevoked says that record revokes the running version, or is "". A
// version that is not a release's, such as "dev", is in no list.
func (h *Host) ownVersionRevoked(record revocation.Record) string {
	since, revoked, err := record.HostVersionRevoked(h.Version)
	if err != nil || !revoked {
		return ""
	}

	return fmt.Sprintf("this version of %s, %s, was revoked on %s; update %s",
		h.Tool.Name, h.Version, since.UTC().Format(time.DateOnly), h.Tool.Name)
}

func (h *Host) recordSummary(record revocation.Record, recordFile string) string {
	message := fmt.Sprintf("%d key(s), %d build(s) and %d version(s) of this tool revoked, epoch %d",
		len(record.Keys()), len(record.Builds()), len(record.HostVersions()), record.Epoch())
	if info, err := os.Stat(filepath.Join(h.UserDir, recordFile)); err == nil {
		message += ", stored " + info.ModTime().UTC().Format(time.DateOnly)
	}

	return message
}

// embeddedListTool is the tool the embedded list says it is for, "" when there
// is no list to read. A renamed tool still carries its old name here.
func (h *Host) embeddedListTool() string {
	tool, err := listTool(h.Tool.Plugins.RevocationList)
	if err != nil {
		return ""
	}

	return tool
}
