package pluginhost

import (
	"context"
	"log/slog"
	"time"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"
)

// SkipDescribe makes Trust record no description, for a plugin that is bytes
// which cannot run.
func SkipDescribe(h *Host) {
	h.describer = func(context.Context, Prepared) (*pluginv1.DescribeResponse, error) { return nil, nil }
}

// DescribeAs makes Trust record desc, as if the plugin had described itself.
func DescribeAs(h *Host, desc *pluginv1.DescribeResponse) {
	h.describer = func(context.Context, Prepared) (*pluginv1.DescribeResponse, error) { return desc, nil }
}

// PutRecord adds record to the trust file of scope as a trust would.
func PutRecord(h *Host, scope Scope, name string, record Record) error {
	return h.updateTrustFile(scope, func(f *TrustFile) bool {
		f.Put(name, record)

		return true
	})
}

// RevokeSince revokes fingerprints with their revoke dates, as an applied
// revocation list does.
func RevokeSince(k *Keys, fingerprints []string, since map[string]time.Time) (*Keys, error) {
	return k.revoke(fingerprints, since)
}

// DescribedAs records the user each describe would have run the plugin as.
func DescribedAs(h *Host) *[]*RunAs {
	var users []*RunAs

	h.describer = func(_ context.Context, p Prepared) (*pluginv1.DescribeResponse, error) {
		users = append(users, p.RunAs)

		return nil, nil
	}

	return &users
}

// RevokeKeys is revokeKeys, for the external tests.
var RevokeKeys = revokeKeys

// RevocationRecordFile is revocationRecordFile, for the external tests.
var RevocationRecordFile = revocationRecordFile

// NewRevocationStore is newRevocationStore, for the external tests.
var NewRevocationStore = newRevocationStore

// NewRunStore is the store a new process opens over dir.
func NewRunStore(dir, authority string, logger *slog.Logger) revocation.Store {
	return &runStore{Store: newRevocationStore(dir, authority, logger)}
}
