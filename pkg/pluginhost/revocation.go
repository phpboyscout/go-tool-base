package pluginhost

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"
)

// ErrPluginRevoked is a plugin build a revocation list withdraws.
var ErrPluginRevoked = errors.NewSentinel("gtb.pluginhost.plugin_revoked", "the plugin has been revoked")

// RevocationList is a signed plugin revocation list as one carrier delivered
// it: embedded in the host, beside a plugin, or from the keys site (spec 0223
// D65).
type RevocationList struct {
	// From names the carrier, for the log.
	From      string
	List      []byte
	Signature []byte
}

// RevocationFiles are the paths of the list carried beside the plugin at
// target, next to its .sig.
func RevocationFiles(target string) (list, signature string) {
	return target + "." + revocation.ListFile, target + "." + revocation.SignatureFile
}

// Revocations keeps every revoke the tool's signed lists have named (spec 0223
// D82).
type Revocations struct {
	// Tool is the name a list must carry.
	Tool string
	// Authority is the minisign key that signs a list. With none, no carried
	// list is read.
	Authority string
	Store     revocation.Store
	Logger    *slog.Logger
}

// Learn adds what the carried lists revoke to the stored record, and returns
// the result. A list that cannot be verified is logged and ignored. A record
// that cannot be read is an error, because an empty one forgets every revoke.
func (r Revocations) Learn(ctx context.Context, carried ...RevocationList) (revocation.Record, error) {
	record, err := r.Store.Load(ctx)
	if err != nil {
		return revocation.Record{}, err
	}

	next, changed := r.merge(record, carried)
	if !changed {
		return record, nil
	}

	stored, err := r.Store.Add(ctx, next)
	if err != nil {
		r.Logger.Warn("the plugin revocation list was applied for this run but not stored", slog.String("error", err.Error()))
	}

	if stored.SpareUsed() {
		r.Logger.Warn("not every plugin revocation list can be passed to a plugin, " +
			"so a plugin may miss a revoked version of this tool")
	}

	return stored, nil
}

func (r Revocations) merge(record revocation.Record, carried []RevocationList) (revocation.Record, bool) {
	if len(carried) == 0 {
		return record, false
	}

	if r.Authority == "" {
		r.Logger.Debug("this tool has no revocation authority, so carried plugin revocation lists are not read")

		return record, false
	}

	authority, err := revocation.NewAuthority(r.Authority)
	if err != nil {
		r.Logger.Warn("the revocation authority cannot be read, so carried plugin revocation lists are ignored",
			slog.String("error", err.Error()))

		return record, false
	}

	var learned bool

	for _, list := range carried {
		next, changed, err := mergeOne(authority, r.Tool, record, list)
		if err != nil {
			r.Logger.Warn("ignoring a plugin revocation list", slog.String("from", list.From), slog.String("reason", err.Error()))

			continue
		}

		record, learned = next, learned || changed
	}

	return record, learned
}

// ErrEmbeddedRevocationList is a plugin revocation list built into a tool that
// the tool's own revocation authority did not sign.
var ErrEmbeddedRevocationList = errors.NewSentinel("gtb.pluginhost.embedded_revocation_list",
	"the embedded plugin revocation list is not signed by the embedded revocation authority")

// CheckEmbeddedRevocationList is the check a generated project's own test runs
// on the list it embeds. It passes when there is no list, and says nothing
// about one made for another tool, which is how a renamed tool starts out.
func CheckEmbeddedRevocationList(authority string, list, signature []byte) error {
	if len(list) == 0 && len(signature) == 0 {
		return nil
	}

	refuse := func(err error) error {
		return errors.Wrap(errors.Join(ErrEmbeddedRevocationList, err),
			"restore the plugin-revocation directory from version control, then run gtb enable plugins again")
	}

	key, err := revocation.NewAuthority(authority)
	if err != nil {
		return refuse(err)
	}

	tool, err := listTool(list)
	if err != nil {
		return refuse(err)
	}

	if _, err := key.Verify(tool, list, signature); err != nil {
		return refuse(err)
	}

	return nil
}

// listTool is the tool an unverified list says it is for.
func listTool(list []byte) (string, error) {
	var named struct {
		Tool string `json:"tool"`
	}

	err := json.Unmarshal(list, &named)

	return named.Tool, err
}

func mergeOne(authority *revocation.Authority, tool string, record revocation.Record, list RevocationList) (revocation.Record, bool, error) {
	verified, err := authority.Verify(tool, list.List, list.Signature)
	if err != nil {
		return record, false, err
	}

	return record.Merge(verified)
}

// revokeKeys returns keys less every key record revokes.
func revokeKeys(keys *Keys, record revocation.Record) (*Keys, error) {
	revoked := record.Keys()
	fingerprints := make([]string, 0, len(revoked))
	since := make(map[string]time.Time, len(revoked))

	for _, key := range revoked {
		fingerprints = append(fingerprints, key.Fingerprint)
		since[key.Fingerprint] = key.Since
	}

	return keys.revoke(fingerprints, since)
}

// refuseRevokedBuild refuses the plugin build with digest when record revokes
// it (spec 0223 D83).
func (h *Host) refuseRevokedBuild(name, digest string, record revocation.Record) error {
	since, revoked, err := record.BuildRevoked(digest)
	if err != nil {
		return errors.Wrapf(err, "checking whether the plugin %s is revoked", name)
	}

	if !revoked {
		return nil
	}

	return errors.WithHintf(
		errors.Wrapf(ErrPluginRevoked, "%s: build %s (since %s)", name, digest, since.UTC().Format(time.DateOnly)),
		"Install a newer build of the plugin, then run: %s plugin trust %s", h.Tool.Name, name)
}

// revokeCount is how many keys, builds and host versions record revokes.
func revokeCount(record revocation.Record) int {
	return len(record.Keys()) + len(record.Builds()) + len(record.HostVersions())
}
