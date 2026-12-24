package pluginhost_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	minisign "gitlab.com/phpboyscout/go/signing-minisign"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

type authority struct {
	signer ed25519.PrivateKey
	public string
}

func newAuthority(t *testing.T) authority {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	key, err := minisign.NewPublicKey(pub)
	require.NoError(t, err)

	return authority{signer: priv, public: key.Encode()}
}

var revokedSince = time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

// list is a list for mytool at epoch revoking keys.
func (a authority) list(t *testing.T, from string, epoch uint64, revoke ...testKey) pluginhost.RevocationList {
	t.Helper()

	l := revocation.List{Tool: "mytool"}
	for _, k := range revoke {
		l.Keys = append(l.Keys, revocation.Key{Fingerprint: k.fingerprint(), Since: revokedSince})
	}

	return a.sign(t, from, epoch, l)
}

// sign issues l at every epoch up to epoch, as a list must follow the one
// before it.
func (a authority) sign(t *testing.T, from string, epoch uint64, l revocation.List) pluginhost.RevocationList {
	t.Helper()

	authority, err := revocation.NewAuthority(a.public)
	require.NoError(t, err)

	var (
		previous        *revocation.List
		list, signature []byte
	)

	for e := uint64(1); e <= epoch; e++ {
		l.Schema, l.Epoch, l.IssuedAt = revocation.Schema, e, revokedSince

		list, signature, err = revocation.Sign(a.signer, l, previous)
		require.NoError(t, err)

		previous, err = authority.Verify(l.Tool, list, signature)
		require.NoError(t, err)
	}

	return pluginhost.RevocationList{From: from, List: list, Signature: signature}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

type revocationFixture struct {
	auth  authority
	store revocation.Store
	log   *syncBuffer
	keys  *pluginhost.Keys
}

func newRevocationFixture(t *testing.T) *revocationFixture {
	t.Helper()
	keys(t)

	acme := props.PluginPartner{
		Name: "acme", Key: partnerKey.pub,
		Endorsement: pluginKey.sign(t, []byte(partnerKey.fingerprint())),
	}

	return &revocationFixture{
		auth:  newAuthority(t),
		store: revocation.NewMemoryStore(),
		log:   &syncBuffer{},
		keys:  hostKeys(t, acme),
	}
}

func (f *revocationFixture) revocations(authority string) pluginhost.Revocations {
	return pluginhost.Revocations{
		Tool:      "mytool",
		Authority: authority,
		Store:     f.store,
		Logger:    slog.New(slog.NewTextHandler(f.log, nil)),
	}
}

// apply is the fixture's keys once the carried lists are learned.
func (f *revocationFixture) apply(t *testing.T, carried ...pluginhost.RevocationList) *pluginhost.Keys {
	t.Helper()

	return f.applyWith(t, f.revocations(f.auth.public), carried...)
}

func (f *revocationFixture) applyWith(t *testing.T, r pluginhost.Revocations, carried ...pluginhost.RevocationList) *pluginhost.Keys {
	t.Helper()

	record, err := r.Learn(t.Context(), carried...)
	require.NoError(t, err)

	k, err := pluginhost.RevokeKeys(f.keys, record)
	require.NoError(t, err)

	return k
}

func refusesPartner(t *testing.T, k *pluginhost.Keys) error {
	t.Helper()

	binary := []byte("partner plugin")
	_, err := k.Verify(binary, partnerKey.sign(t, binary))

	return err
}

func TestRevocations_ACarriedListRevokesAPartnerKey(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	k := f.apply(t, f.auth.list(t, "embedded", 1, partnerKey))

	err := refusesPartner(t, k)
	require.ErrorIs(t, err, verify.ErrSignerRevoked)
	assert.Contains(t, err.Error(), "revoked on 2026-11-30", "the refusal gives the revoke date")

	binary := []byte("own plugin")
	_, err = k.Verify(binary, pluginKey.sign(t, binary))
	require.NoError(t, err, "the plugin key is untouched")

	assert.ErrorIs(t, refusesPartner(t, f.apply(t)), verify.ErrSignerRevoked, "the stored record applies with nothing carried")
}

func TestRevocations_NoOrderOrAgeStopsARevoke(t *testing.T) {
	t.Parallel()

	for name, epochs := range map[string][2]uint64{
		"a lower epoch arriving late": {5, 1},
		"an equal epoch":              {2, 2},
		"a later list without it":     {1, 5},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRevocationFixture(t)
			with, without := f.auth.list(t, "with", epochs[1], partnerKey), f.auth.list(t, "without", epochs[0], strayKey)

			f.apply(t, without)
			require.ErrorIs(t, refusesPartner(t, f.apply(t, with)), verify.ErrSignerRevoked, "learned after")
			require.ErrorIs(t, refusesPartner(t, f.apply(t, without)), verify.ErrSignerRevoked, "and never forgotten")
		})
	}
}

func TestRevocations_ABadCarriedListIsLoggedAndIgnored(t *testing.T) {
	t.Parallel()

	for name, build := range map[string]func(f *revocationFixture, t *testing.T) pluginhost.RevocationList{
		"for another tool": func(f *revocationFixture, t *testing.T) pluginhost.RevocationList {
			return f.auth.sign(t, "the plugin", 1, revocation.List{
				Tool: "othertool", Keys: []revocation.Key{{Fingerprint: partnerKey.fingerprint(), Since: revokedSince}},
			})
		},
		"signed by another authority": func(_ *revocationFixture, t *testing.T) pluginhost.RevocationList {
			return newAuthority(t).list(t, "the plugin", 1, partnerKey)
		},
		"not a list": func(_ *revocationFixture, _ *testing.T) pluginhost.RevocationList {
			return pluginhost.RevocationList{From: "the plugin", List: []byte("{"), Signature: []byte("junk")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRevocationFixture(t)
			k := f.apply(t, build(f, t), f.auth.list(t, "embedded", 1, strayKey))

			require.NoError(t, refusesPartner(t, k), "an ignored list revokes nothing")
			assert.Contains(t, f.log.String(), "the plugin")

			record, err := f.store.Load(t.Context())
			require.NoError(t, err)
			assert.Len(t, record.Keys(), 1, "the good list beside it still counts")
		})
	}
}

func TestRevocations_WithoutAnAuthorityNoListIsLearned(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	f.apply(t, f.auth.list(t, "earlier", 1, partnerKey))

	k := f.applyWith(t, f.revocations(""), f.auth.list(t, "the plugin", 2, pluginKey))
	require.ErrorIs(t, refusesPartner(t, k), verify.ErrSignerRevoked)

	record, err := f.store.Load(t.Context())
	require.NoError(t, err)
	assert.Len(t, record.Keys(), 1, "a list nobody can verify is not learned")
}

func TestCheckEmbeddedRevocationList(t *testing.T) {
	t.Parallel()
	keys(t)

	auth := newAuthority(t)
	list := auth.list(t, "", 1, pluginKey)
	later := auth.list(t, "", 2, pluginKey)

	for name, tc := range map[string]struct {
		authority       string
		list, signature []byte
		refused         bool
	}{
		"nothing embedded":            {},
		"an authority and no list":    {authority: auth.public},
		"a matching pair":             {authority: auth.public, list: list.List, signature: list.Signature},
		"another key's list":          {authority: newAuthority(t).public, list: list.List, signature: list.Signature, refused: true},
		"another list's signature":    {authority: auth.public, list: list.List, signature: later.Signature, refused: true},
		"a list with no authority":    {list: list.List, signature: list.Signature, refused: true},
		"a signature with no list":    {authority: auth.public, signature: list.Signature, refused: true},
		"a list with no signature":    {authority: auth.public, list: list.List, refused: true},
		"a file that is not any list": {authority: auth.public, list: []byte("x"), signature: list.Signature, refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := pluginhost.CheckEmbeddedRevocationList(tc.authority, tc.list, tc.signature)
			if !tc.refused {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, pluginhost.ErrEmbeddedRevocationList)
			assert.Contains(t, err.Error(), "from version control")
		})
	}
}

type brokenStore struct {
	revocation.Store

	load, add error
}

func (s brokenStore) Load(ctx context.Context) (revocation.Record, error) {
	if s.load != nil {
		return revocation.Record{}, s.load
	}

	return s.Store.Load(ctx)
}

func (s brokenStore) Add(_ context.Context, revokes revocation.Record) (revocation.Record, error) {
	return revokes, s.add
}

func TestRevocations_AnUnreadableRecordRefuses(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	r := f.revocations(f.auth.public)
	r.Store = brokenStore{Store: f.store, load: assert.AnError}

	_, err := r.Learn(t.Context(), f.auth.list(t, "embedded", 1, partnerKey))
	require.ErrorIs(t, err, assert.AnError, "forgetting a revoke is never the fallback")
}

func TestRevocations_AFailedSaveStillRevokes(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	r := f.revocations(f.auth.public)
	r.Store = brokenStore{Store: f.store, add: assert.AnError}

	k := f.applyWith(t, r, f.auth.list(t, "embedded", 1, partnerKey))
	require.ErrorIs(t, refusesPartner(t, k), verify.ErrSignerRevoked)
	assert.Contains(t, f.log.String(), "not stored")
}

func TestRevocations_WarnsWhenAPluginMayMissAVersion(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)

	var lists []pluginhost.RevocationList
	for i := range revocation.MaxSignedLists {
		lists = append(lists, f.auth.sign(t, "carrier", 1, revocation.List{
			Tool: "mytool", HostVersions: []revocation.HostVersion{{Version: fmt.Sprintf("0.%d.0", i+1), Since: revokedSince}},
		}))
	}

	f.apply(t, lists[:revocation.MaxSignedLists-1]...)
	require.NotContains(t, f.log.String(), "may miss")

	f.apply(t, lists...)
	assert.Contains(t, f.log.String(), "a plugin may miss a revoked version of this tool")
}

func TestRevocationFileNamesMatchTheModules(t *testing.T) {
	t.Parallel()

	assert.Equal(t, revocation.ListFile, feature.RevocationListFile)
	assert.Equal(t, revocation.SignatureFile, feature.RevocationSignatureFile)
}
