package pluginhost_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	minisign "gitlab.com/phpboyscout/go/signing-minisign"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
	trust "gitlab.com/phpboyscout/go/signing-trust"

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

// list is a plugin revocation list at epoch revoking keys, valid around now.
func (a authority) list(t *testing.T, from string, epoch uint64, now time.Time, revoke ...testKey) pluginhost.RevocationList {
	t.Helper()

	m := trust.RotationManifest{
		Schema:   trust.RotationSchema,
		IssuedAt: now.Add(-time.Hour),
		NotAfter: now.Add(24 * time.Hour),
		Reason:   trust.RotationReasonCompromise,
		Epoch:    epoch,
	}
	for _, k := range revoke {
		m.Revoke = append(m.Revoke, trust.RotationRevoke{Fingerprint: k.fingerprint(), Since: revokedSince})
	}

	manifest, sig, err := trust.SignRotationManifest(a.signer, m)
	require.NoError(t, err)

	return pluginhost.RevocationList{From: from, Manifest: manifest, Signature: sig}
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
	store *trust.MemoryRotationStore
	log   *syncBuffer
	now   time.Time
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
		store: trust.NewMemoryRotationStore(),
		log:   &syncBuffer{},
		now:   time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC),
		keys:  hostKeys(t, acme),
	}
}

func (f *revocationFixture) revocations(authorityKeys ...string) pluginhost.Revocations {
	return pluginhost.Revocations{
		AuthorityKeys: authorityKeys,
		Store:         f.store,
		Logger:        slog.New(slog.NewTextHandler(f.log, nil)),
		Now:           func() time.Time { return f.now },
	}
}

func (f *revocationFixture) apply(t *testing.T, carried ...pluginhost.RevocationList) *pluginhost.Keys {
	t.Helper()

	k, err := f.revocations(f.auth.public).Apply(t.Context(), f.keys, carried...)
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
	k := f.apply(t, f.auth.list(t, "embedded", 1, f.now, partnerKey))

	err := refusesPartner(t, k)
	require.ErrorIs(t, err, verify.ErrSignerRevoked)
	assert.Contains(t, err.Error(), "revoked on 2026-11-30", "the refusal gives the revoke date")

	binary := []byte("own plugin")
	_, err = k.Verify(binary, pluginKey.sign(t, binary))
	require.NoError(t, err, "the plugin key is untouched")

	stored, err := f.store.Load(t.Context())
	require.NoError(t, err)
	assert.Equal(t, uint64(1), stored.Epoch)
}

func TestRevocations_TheStoredListAppliesWithNothingCarried(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	f.apply(t, f.auth.list(t, "keys site", 1, f.now, partnerKey))

	k := f.apply(t)
	assert.ErrorIs(t, refusesPartner(t, k), verify.ErrSignerRevoked)
}

func TestRevocations_TheHighestEpochWinsWhicheverCarriesIt(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	newer := f.auth.list(t, "beside the plugin", 2, f.now, partnerKey)
	older := f.auth.list(t, "embedded", 1, f.now)

	k := f.apply(t, newer, older)
	require.ErrorIs(t, refusesPartner(t, k), verify.ErrSignerRevoked)

	stored, err := f.store.Load(t.Context())
	require.NoError(t, err)
	assert.Equal(t, uint64(2), stored.Epoch)
	assert.Contains(t, f.log.String(), "embedded", "the older list is logged")
}

func TestRevocations_ABadCarriedListIsLoggedAndIgnored(t *testing.T) {
	t.Parallel()

	for name, build := range map[string]func(f *revocationFixture, t *testing.T) pluginhost.RevocationList{
		"older than the stored list": func(f *revocationFixture, t *testing.T) pluginhost.RevocationList {
			f.apply(t, f.auth.list(t, "earlier", 3, f.now))

			return f.auth.list(t, "the plugin", 2, f.now, partnerKey)
		},
		"expired": func(f *revocationFixture, t *testing.T) pluginhost.RevocationList {
			return f.auth.list(t, "the plugin", 1, f.now.Add(-72*time.Hour), partnerKey)
		},
		"signed by another authority": func(f *revocationFixture, t *testing.T) pluginhost.RevocationList {
			return newAuthority(t).list(t, "the plugin", 1, f.now, partnerKey)
		},
		"not a list": func(_ *revocationFixture, _ *testing.T) pluginhost.RevocationList {
			return pluginhost.RevocationList{From: "the plugin", Manifest: []byte("{"), Signature: []byte("junk")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRevocationFixture(t)
			k := f.apply(t, build(f, t))

			require.NoError(t, refusesPartner(t, k), "an ignored list revokes nothing")
			assert.Contains(t, f.log.String(), "the plugin")
		})
	}
}

func TestRevocations_WithoutAnAuthorityOnlyTheStoredListApplies(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	f.apply(t, f.auth.list(t, "earlier", 1, f.now, partnerKey))

	k, err := f.revocations().Apply(t.Context(), f.keys, f.auth.list(t, "the plugin", 2, f.now))
	require.NoError(t, err)
	require.ErrorIs(t, refusesPartner(t, k), verify.ErrSignerRevoked)

	stored, err := f.store.Load(t.Context())
	require.NoError(t, err)
	assert.Equal(t, uint64(1), stored.Epoch, "a list nobody can verify is not applied")
}

func TestRevocations_AListThatAddsAKeyIsIgnoredWhole(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)

	m := trust.RotationManifest{
		Schema:   trust.RotationSchema,
		IssuedAt: f.now.Add(-time.Hour),
		NotAfter: f.now.Add(24 * time.Hour),
		Reason:   trust.RotationReasonScheduled,
		Add:      []trust.RotationAdd{{Fingerprint: strayKey.fingerprint(), Armored: string(strayKey.pub)}},
		Epoch:    5,
	}
	manifest, sig, err := trust.SignRotationManifest(f.auth.signer, m)
	require.NoError(t, err)

	list := pluginhost.RevocationList{From: "the plugin", Manifest: manifest, Signature: sig}
	k := f.apply(t, list)
	assert.Contains(t, f.log.String(), "may only revoke")

	epoch, err := f.revocations(f.auth.public).Refresh(t.Context(), list)
	require.NoError(t, err)
	assert.Zero(t, epoch)

	stored, err := f.store.Load(t.Context())
	require.NoError(t, err)
	assert.Equal(t, trust.RotationRecord{}, stored, "nothing of it is stored")

	binary := []byte("stray plugin")
	_, err = k.Verify(binary, strayKey.sign(t, binary))
	require.ErrorIs(t, err, pluginhost.ErrPluginSignature, "only a host release adds a signer (D67)")

	k = f.apply(t, f.auth.list(t, "embedded", 1, f.now, partnerKey))
	require.ErrorIs(t, refusesPartner(t, k), verify.ErrSignerRevoked, "a list with a lower epoch still applies")
}

type failingStore struct{ trust.RotationStore }

func (failingStore) Load(_ context.Context) (trust.RotationRecord, error) {
	return trust.RotationRecord{}, assert.AnError
}

func TestRevocations_AnUnreadableStoredListRefuses(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	r := f.revocations(f.auth.public)
	r.Store = failingStore{}

	_, err := r.Apply(t.Context(), f.keys)
	require.ErrorIs(t, err, assert.AnError, "forgetting a revoke is never the fallback")
}

func TestRevocations_RefreshStoresANewerListWithoutThePluginKeys(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)

	epoch, err := f.revocations(f.auth.public).Refresh(t.Context(), f.auth.list(t, "the keys site", 2, f.now, partnerKey))
	require.NoError(t, err)
	assert.Equal(t, uint64(2), epoch)

	stored, err := f.store.Load(t.Context())
	require.NoError(t, err)
	assert.Equal(t, uint64(2), stored.Epoch)

	require.ErrorIs(t, refusesPartner(t, f.apply(t)), verify.ErrSignerRevoked, "the next launch applies the stored list")
}

func TestRevocations_RefreshReportsNothingNewForAnOlderList(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	r := f.revocations(f.auth.public)

	_, err := r.Refresh(t.Context(), f.auth.list(t, "the keys site", 3, f.now, partnerKey))
	require.NoError(t, err)

	epoch, err := r.Refresh(t.Context(), f.auth.list(t, "the keys site", 2, f.now, partnerKey))
	require.NoError(t, err)
	assert.Zero(t, epoch, "nothing newer was applied")
	assert.Contains(t, f.log.String(), "ignoring a plugin revocation list")
}

// replayingStore loses every save to another process.
type replayingStore struct{ *trust.MemoryRotationStore }

func (replayingStore) Save(context.Context, trust.RotationRecord) error {
	return trust.ErrRotationReplayed
}

func TestRevocations_RefreshTreatsALostRaceAsNothingToReport(t *testing.T) {
	t.Parallel()

	f := newRevocationFixture(t)
	r := f.revocations(f.auth.public)
	r.Store = replayingStore{trust.NewMemoryRotationStore()}
	r.Logger = slog.New(slog.NewTextHandler(f.log, &slog.HandlerOptions{Level: slog.LevelDebug}))

	epoch, err := r.Refresh(t.Context(), f.auth.list(t, "the keys site", 2, f.now, partnerKey))
	require.NoError(t, err)
	assert.Zero(t, epoch)
	assert.Contains(t, f.log.String(), "level=DEBUG")
	assert.NotContains(t, f.log.String(), "level=WARN")
}

func TestRevocationFileNamesMatchTheRotationFiles(t *testing.T) {
	t.Parallel()

	assert.Equal(t, trust.RotationManifestFile, feature.RevocationListFile)
	assert.Equal(t, trust.RotationSignatureFile, feature.RevocationSignatureFile)
}
