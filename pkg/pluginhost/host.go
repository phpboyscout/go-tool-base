package pluginhost

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/spf13/pflag"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/httpclient"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/pluginkeys"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// The system trust file is world-readable because every user reads it, and
// one they cannot read refuses all their plugins (spec 0223 D62).
const (
	userDirPerm    = 0o700
	userFilePerm   = 0o600
	systemDirPerm  = 0o755
	systemFilePerm = 0o644
)

// ErrPluginDownloaded is a plugin carrying the downloaded-file mark, on a
// host built with verification off (spec 0223 D47).
var ErrPluginDownloaded = errors.NewSentinel("gtb.pluginhost.plugin_downloaded",
	"the plugin was downloaded and this tool does not verify plugins")

// ErrSystemTrustUnsupported is --system where the host keeps no system trust
// file (spec 0223 D54).
var ErrSystemTrustUnsupported = errors.NewSentinel("gtb.pluginhost.system_trust_unsupported",
	"there is no system plugin trust file on this platform")

// Host is the plugin host for one tool: where its plugins and trust files are,
// and the keys it was built with. It works on the operating system's
// filesystem, since it runs plugins, checks owners and takes locks.
type Host struct {
	Tool       props.Tool
	Logger     *slog.Logger
	HTTPClient *http.Client
	// UserDir is the tool's config directory, holding the plugin directory
	// and the user's trust file.
	UserDir string
	// SystemDir holds the system trust file, or is empty where there is none.
	SystemDir string
	// Euid is the effective user ID, which --system requires to be root.
	// Nil means the process's own.
	Euid func() int
	// Version is the host's own version, declared to each plugin (D66).
	Version string
	// Config pins a view of the tool's config, for plugin_host.* settings.
	// Nil, or a nil result, means every setting's default.
	Config func() config.Reader
	// UntrustedConfig is the project config file nobody has trusted, whose
	// values no plugin receives. Nil or "" means none.
	UntrustedConfig func() string
	// HasConfigTrust is whether the tool has the config trust command, which a
	// warning about an untrusted project file then names.
	HasConfigTrust bool
	// Getenv reads the host's environment. Nil means os.Getenv.
	Getenv func(string) string
	// ForceQuit is where a run registers the plugin's kill, which the root
	// runs before a second signal ends the process (spec 0223 D39).
	ForceQuit *props.ForceQuit
	// RunRoot holds each launch's private directory. Empty means the system's
	// temporary directory.
	RunRoot string
	// IO is where a system trust asks the administrator to agree. Nil means
	// the process's own streams.
	IO props.IO

	// toolFlags are the flags the tool adds to every command, once a command
	// is running. Nil means none are known.
	toolFlags *pflag.FlagSet

	// signals replaces the process's own signals in tests.
	signals <-chan os.Signal
	// downloadedMark replaces the platform's downloaded-file check in tests.
	downloadedMark func(path string) (bool, error)
	// describer replaces launching the plugin to describe it, in tests whose
	// plugin is bytes that cannot run.
	describer func(context.Context, Prepared) (*pluginv1.DescribeResponse, error)
}

// NewHost is the plugin host for p's tool.
func NewHost(p *props.Props) *Host {
	return &Host{
		Tool:            p.Tool,
		Logger:          props.SlogLogger(p),
		HTTPClient:      httpclient.NewClient(),
		UserDir:         setup.ConfigDir(p.Tool),
		SystemDir:       systemDir(p.Tool.Name),
		Euid:            os.Geteuid,
		Version:         p.Version.Version,
		Config:          func() config.Reader { return props.ViewOrNil(p) },
		UntrustedConfig: func() string { return p.UntrustedProjectConfig },
		HasConfigTrust:  p.GetFeatures().Enabled(props.ConfigCmd),
		Getenv:          os.Getenv,
		ForceQuit:       p.ForceQuit,
		IO:              p.GetIO(),
	}
}

func (h *Host) euid() int {
	if h.Euid == nil {
		return os.Geteuid()
	}

	return h.Euid()
}

// systemDir is /etc/<tool>. Windows has none: the framework's equivalent is on
// the current drive's root, where ordinary users can create directories.
func systemDir(tool string) string {
	if runtime.GOOS == "windows" {
		return ""
	}

	return filepath.Join("/etc", tool)
}

// PluginDir is where the tool's plugins are found.
func (h *Host) PluginDir() string {
	return filepath.Join(h.UserDir, DirName)
}

// Discover lists the tool's plugins.
func (h *Host) Discover() (Found, error) {
	return Discover(h.PluginDir(), h.Tool.Name)
}

// Find is the plugin called name.
func (h *Host) Find(name string) (Plugin, error) {
	found, err := h.Discover()
	if err != nil {
		return Plugin{}, err
	}

	for _, p := range found.Plugins {
		if p.Name == name {
			return p, nil
		}
	}

	return Plugin{}, errors.WithHintf(errors.Wrapf(ErrPluginMissing, "no plugin %s in %s", name, h.PluginDir()),
		"Put %s-%s in %s, or an entry file %s-%s%s naming it.", h.Tool.Name, name, h.PluginDir(), h.Tool.Name, name, EntrySuffix)
}

// TrustFilePath is the trust file of scope, or empty where there is none.
func (h *Host) TrustFilePath(scope Scope) string {
	switch scope {
	case ScopeUser:
		return filepath.Join(h.UserDir, TrustFileName)
	case ScopeSystem:
		if h.SystemDir == "" {
			return ""
		}

		return filepath.Join(h.SystemDir, TrustFileName)
	default:
		return ""
	}
}

// TrustFiles reads both trust files. A file that cannot be read refuses every
// plugin and never falls back to the other (spec 0223 D62).
func (h *Host) TrustFiles() (TrustFiles, error) {
	user, err := h.readTrustFile(ScopeUser)
	if err != nil {
		return TrustFiles{}, err
	}

	system, err := h.readTrustFile(ScopeSystem)
	if err != nil {
		return TrustFiles{}, err
	}

	return TrustFiles{User: user, System: system}, nil
}

func (h *Host) readTrustFile(scope Scope) (TrustFile, error) {
	path := h.TrustFilePath(scope)
	if path == "" {
		return TrustFile{}, nil
	}

	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return TrustFile{}, nil
	}

	if err := checkOwnership(path, os.Getuid()); err != nil {
		return TrustFile{}, errors.WithHint(errors.Wrapf(ErrTrustFileInvalid, "%v", err),
			"A trust file, and every directory above it, must be owned by you or root and writable by nobody else.")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return TrustFile{}, errors.Wrapf(ErrTrustFileInvalid, "%s: %v", path, err)
	}

	f, err := ParseTrustFile(data)
	if err != nil {
		return TrustFile{}, errors.WithHintf(errors.Wrap(err, path),
			"Fix %s, or remove it and trust your plugins again.", path)
	}

	return f, nil
}

// Prepared is a plugin build ready to launch: the bytes that will run, and
// the record that applies to them.
type Prepared struct {
	Plugin    Plugin
	Binary    []byte
	Digest    string
	Signer    Signer
	Selection Selection
	// RunAs is the user the plugin runs as, or nil for the host's own.
	RunAs *RunAs
}

// Prepare reads the plugin once and checks what it read: its signature
// against the keys the tool was built with, less every revoked key, then its
// digest against the trust files (spec 0223 D15, D48, D56, D62, D65). It makes
// no network call. On a host built with verification off it checks nothing
// but still picks the record that applies, and warns.
func (h *Host) Prepare(ctx context.Context, name string) (Prepared, error) {
	plugin, binary, err := h.read(name)
	if err != nil {
		return Prepared{}, err
	}

	files, err := h.TrustFiles()
	if err != nil {
		return Prepared{}, err
	}

	prepared := Prepared{Plugin: plugin, Binary: binary, Digest: Digest(binary)}

	if h.Tool.Plugins.Unverified {
		h.Logger.Warn(UnverifiedWarning(h.Tool.Name), slog.String("plugin", name))

		if err := h.refuseDownloaded(plugin); err != nil {
			return Prepared{}, err
		}

		prepared.Selection, err = files.Select(name, prepared.Digest, false)

		return prepared, err
	}

	if prepared.Signer, err = h.verify(ctx, plugin, binary); err != nil {
		return Prepared{}, err
	}

	prepared.Selection, err = files.Select(name, prepared.Digest, true)
	if err != nil {
		return Prepared{}, err
	}

	return prepared, nil
}

// refuseDownloaded refuses a plugin that carries the downloaded-file mark
// while verification is off: the private copy loses the mark, so nothing
// would have checked it (spec 0223 D47).
func (h *Host) refuseDownloaded(plugin Plugin) error {
	check := h.downloadedMark
	if check == nil {
		check = hasDownloadedMark
	}

	marked, err := check(plugin.checked)
	if err != nil {
		return errors.Wrapf(ErrPluginRefused, "reading the downloaded-file mark on %s: %v", plugin.checked, err)
	}

	if !marked {
		return nil
	}

	return errors.WithHint(errors.Wrapf(ErrPluginDownloaded, "%s", plugin.checked), clearMarkHint(plugin.checked))
}

func (h *Host) read(name string) (Plugin, []byte, error) {
	plugin, err := h.Find(name)
	if err != nil {
		return Plugin{}, nil, err
	}

	if plugin.Problem != nil {
		return plugin, nil, plugin.Problem
	}

	binary, err := readChecked(plugin)

	return plugin, binary, err
}

// maxPluginSize caps a plugin binary, which the host holds whole to run the
// bytes it verified (spec 0223 D48).
const maxPluginSize = 1 << 30

// readChecked reads the file discovery checked, not the path it was named by.
func readChecked(plugin Plugin) ([]byte, error) {
	binary, err := readBounded(plugin.checked, maxPluginSize)
	if err != nil {
		return nil, errors.Wrapf(ErrPluginRefused, "reading %s: %v", plugin.Target, err)
	}

	return binary, nil
}

// PreviewNotice is what a host says in doctor while plugins are a preview.
const PreviewNotice = "plugins are a preview feature: " + feature.PreviewReason

// UnverifiedWarning is what a host built with verification off says on every
// launch, in doctor and in version (spec 0223 D68).
func UnverifiedWarning(tool string) string {
	return tool + " was built with plugin verification off: it runs plugins without checking who signed them"
}

func (h *Host) verify(ctx context.Context, plugin Plugin, binary []byte, carried ...RevocationList) (Signer, error) {
	keys, err := LoadKeys(h.Tool.Plugins)
	if err != nil {
		return Signer{}, err
	}

	for _, refused := range keys.Refused() {
		h.Logger.Warn("an embedded partner key is ignored", slog.String("reason", refused.Error()))
	}

	record, err := h.revocations().Learn(ctx, append(h.carriedLists(plugin), carried...)...)
	if err != nil {
		return Signer{}, err
	}

	if err := h.refuseRevokedBuild(plugin.Name, Digest(binary), record); err != nil {
		return Signer{}, err
	}

	if keys, err = revokeKeys(keys, record); err != nil {
		return Signer{}, err
	}

	sig, err := readSignature(plugin.Target + ".sig")
	if err != nil {
		return Signer{}, err
	}

	signer, err := keys.Verify(binary, sig)
	if err != nil {
		return Signer{}, errors.Wrap(err, plugin.Name)
	}

	return signer, nil
}

func (h *Host) revocations() Revocations {
	return Revocations{
		Tool:      h.Tool.Name,
		Authority: h.Tool.Plugins.RevocationAuthority,
		Store:     revocationStore(h.Tool.Name, h.UserDir, h.Tool.Plugins.RevocationAuthority, h.Logger),
		Logger:    h.Logger,
	}
}

// carriedLists are the lists the host carries offline: the one it was built
// with and the one beside the plugin.
func (h *Host) carriedLists(plugin Plugin) []RevocationList {
	var lists []RevocationList

	if len(h.Tool.Plugins.RevocationList) > 0 {
		lists = append(lists, RevocationList{
			From:      "the list " + h.Tool.Name + " was built with",
			List:      h.Tool.Plugins.RevocationList,
			Signature: h.Tool.Plugins.RevocationListSignature,
		})
	}

	listPath, signaturePath := RevocationFiles(plugin.Target)

	list, err := readBounded(listPath, revocation.MaxListSize)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			h.Logger.Warn("ignoring the plugin revocation list beside the plugin", slog.String("reason", err.Error()))
		}

		return lists
	}

	signature, err := readBounded(signaturePath, revocation.MaxSignatureSize)
	if err != nil {
		h.Logger.Warn("ignoring the plugin revocation list beside the plugin", slog.String("reason", err.Error()))

		return lists
	}

	return append(lists, RevocationList{From: listPath, List: list, Signature: signature})
}

func readSignature(path string) ([]byte, error) {
	sig, err := readBounded(path, verify.MaxSignatureSize)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.WithHint(errors.Wrapf(ErrPluginSignature, "%s is missing", path),
			"A plugin is signed: its .sig sits beside it.")
	}

	if err != nil {
		return nil, errors.Wrapf(ErrPluginSignature, "reading %s: %v", path, err)
	}

	return sig, nil
}

func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}

	if info.Size() > limit {
		return nil, errors.Newf("%s is %d bytes, larger than %d", path, info.Size(), limit)
	}

	// Sized up front: a plugin is tens of megabytes, and a buffer that grows
	// allocates several times that.
	var data bytes.Buffer
	data.Grow(int(info.Size()) + bytes.MinRead)

	if _, err := data.ReadFrom(io.LimitReader(f, limit+1)); err != nil {
		return nil, err
	}

	if int64(data.Len()) > limit {
		return nil, errors.Newf("%s gave more than %d bytes when read", path, limit)
	}

	return data.Bytes(), nil
}

// TrustOptions are how a plugin is trusted.
type TrustOptions struct {
	// Scope is the trust file written.
	Scope Scope
	// As is the user the plugin is described as. A system trust requires one,
	// so root never runs the plugin (spec 0223 D55); a user trust takes none
	// and describes it as the calling user.
	As *RunAs
}

// check refuses a user named for a user trust, none for a system trust, and
// root for either, so root never runs the plugin (spec 0223 D55).
func (o TrustOptions) check() error {
	switch {
	case (o.Scope == ScopeSystem) != (o.As != nil):
		return errors.Wrap(ErrSystemTrustRefused, "a system trust, and only a system trust, describes the plugin as a named user")
	case o.As != nil && o.As.UID == 0:
		return errors.WithHint(errors.Wrapf(ErrSystemTrustRefused, "describing the plugin as %s would run it as root", o.As.Name),
			"Name the unprivileged user who will run it.")
	default:
		return nil
	}
}

// Examined is a plugin verified and described, and not yet recorded: what
// trusting it would record, for the administrator to agree to first (spec
// 0223 D55).
type Examined struct {
	Name   string
	Scope  Scope
	Record Record
	// Previous is the plugin's record before, when it was already trusted
	// there.
	Previous *Record
}

// Trust examines the plugin called name and records it in the trust file of
// opts.Scope at once.
func (h *Host) Trust(ctx context.Context, name string, opts TrustOptions) (Record, error) {
	examined, err := h.Examine(ctx, name, opts)
	if err != nil {
		return Record{}, err
	}

	return h.Record(examined)
}

// Examine verifies the plugin called name and launches it to describe itself,
// collecting the digest, signer, command tree and what it asks for that
// trusting it would record (spec 0223 D29, D35, D45, D56). It writes nothing.
// Unlike a launch, it may use the network: it fetches the keys site's
// revocation list, and for a key source of "external" or "both" it requires
// the plugin key's WKD copy to hold the key that signed.
func (h *Host) Examine(ctx context.Context, name string, opts TrustOptions) (Examined, error) {
	if h.TrustFilePath(opts.Scope) == "" {
		return Examined{}, ErrSystemTrustUnsupported
	}

	if err := opts.check(); err != nil {
		return Examined{}, err
	}

	plugin, binary, err := h.read(name)
	if err != nil {
		return Examined{}, err
	}

	signer, err := h.signerToTrust(ctx, plugin, binary)
	if err != nil {
		return Examined{}, err
	}

	record := Record{Digest: Digest(binary), Signer: signer}

	file, err := h.readTrustFile(opts.Scope)
	if err != nil {
		return Examined{}, err
	}

	var previous *Record
	if before, ok := file.Plugins[name]; ok {
		previous = &before
		record.Transport = before.Transport
	}

	prepared := Prepared{
		Plugin: plugin, Binary: binary, Digest: record.Digest, RunAs: opts.As,
		Selection: Selection{Record: record, Scope: opts.Scope, Matched: true},
	}
	if err := h.describeInto(ctx, &record, prepared); err != nil {
		return Examined{}, err
	}

	return Examined{Name: name, Scope: opts.Scope, Record: record, Previous: previous}, nil
}

// signerToTrust is the fingerprint of the key that signed the plugin, or ""
// on a build with verification off, which trusts only a plugin not
// downloaded.
func (h *Host) signerToTrust(ctx context.Context, plugin Plugin, binary []byte) (string, error) {
	if h.Tool.Plugins.Unverified {
		return "", h.refuseDownloaded(plugin)
	}

	fetchCtx, cancel := context.WithTimeout(ctx, setup.VersionCheckTimeout)
	defer cancel()

	signer, err := h.verify(ctx, plugin, binary, h.fetchRevocationList(fetchCtx)...)
	if err != nil {
		return "", err
	}

	if err := h.checkKeySource(ctx, signer); err != nil {
		return "", err
	}

	return signer.Fingerprint, nil
}

// Record writes what Examine found to the trust file of its scope. Trusting
// a plugin again keeps the transport its record pinned.
func (h *Host) Record(e Examined) (Record, error) {
	var stored Record

	record := e.Record

	err := h.updateTrustFile(e.Scope, func(file *TrustFile) bool {
		record.Transport = file.Plugins[e.Name].Transport
		file.Put(e.Name, record)
		stored = file.Plugins[e.Name]

		return true
	})

	return stored, err
}

// Forget removes name's record from the trust file of scope, reporting whether
// there was one.
func (h *Host) Forget(name string, scope Scope) (bool, error) {
	if h.TrustFilePath(scope) == "" {
		return false, ErrSystemTrustUnsupported
	}

	var forgot bool

	err := h.updateTrustFile(scope, func(file *TrustFile) bool {
		forgot = file.Forget(name)

		return forgot
	})

	return forgot && err == nil, err
}

// updateTrustFile applies change to the trust file of scope under its lock,
// so two trust commands at once cannot lose each other's records. change
// reports whether it changed anything worth writing.
func (h *Host) updateTrustFile(scope Scope, change func(*TrustFile) bool) error {
	path := h.TrustFilePath(scope)
	if path == "" {
		return ErrSystemTrustUnsupported
	}

	dirPerm, filePerm := trustPerms(scope)

	if err := makeTrustDir(filepath.Dir(path), dirPerm); err != nil {
		return err
	}

	unlock, err := lockFile(path+".lock", filePerm)
	if err != nil {
		return errors.Wrapf(err, "locking %s", path)
	}
	defer unlock()

	file, err := h.readTrustFile(scope)
	if err != nil {
		return err
	}

	if !change(&file) {
		return nil
	}

	return writeTrustFile(path, &file, scope)
}

func trustPerms(scope Scope) (dir, file os.FileMode) {
	if scope == ScopeSystem {
		return systemDirPerm, systemFilePerm
	}

	return userDirPerm, userFilePerm
}

// KeyEmail is the plugin key's WKD address: the tool's KeyEmail where it sets
// one, and otherwise the one email the plugin keys share (spec 0223 D56).
func (h *Host) KeyEmail() (string, error) {
	if h.Tool.Plugins.KeyEmail != "" {
		return h.Tool.Plugins.KeyEmail, nil
	}

	return pluginkeys.Email(h.Tool.Plugins.Keys)
}

// checkKeySource applies the build's key source to the plugin key that
// signed. A partner key is always the embedded one (spec 0223 D56, D67).
func (h *Host) checkKeySource(ctx context.Context, signer Signer) error {
	source := h.Tool.Plugins.KeySource
	if source == "" || source == props.PluginKeySourceDefault || signer.Partner != "" {
		return nil
	}

	email, err := h.KeyEmail()
	if err != nil {
		return err
	}

	resolver, err := verify.BuildKeyResolver(verify.KeyResolverConfig{
		KeySource:                 source,
		ExternalKeyEmail:          email,
		RequireExternalCrosscheck: true,
		HTTPClient:                h.HTTPClient,
		Logger:                    h.Logger,
	}, h.Tool.Plugins.Keys...)
	if err != nil {
		return errors.Wrap(err, "configuring the plugin key source")
	}

	set, err := resolver.Resolve(ctx)
	if err != nil {
		return errors.Wrapf(err, "checking the plugin key at %s", email)
	}

	if !slices.Contains(set.Fingerprints(), signer.Fingerprint) {
		return errors.Wrapf(ErrPluginSignature, "the key that signed, %s, is not the plugin key published for %s",
			signer.Fingerprint, email)
	}

	return nil
}

// knownRevokes is how many revokes the record holds, zero when it cannot be
// read.
func (h *Host) knownRevokes(ctx context.Context) int {
	record, err := h.revocations().Store.Load(ctx)
	if err != nil {
		return 0
	}

	return revokeCount(record)
}

// RefreshRevocations fetches the keys site's plugin revocation list and
// stores it, so a later launch has it offline. The update check runs it beside
// its version probe (spec 0223 D76). It only logs.
func (h *Host) RefreshRevocations(ctx context.Context) {
	if h.Tool.Plugins.Unverified {
		return
	}

	lists := h.fetchRevocationList(ctx)
	if len(lists) == 0 {
		return
	}

	if _, err := h.revocations().Learn(ctx, lists...); err != nil {
		h.Logger.Warn("the keys site's plugin revocation list was not read", slog.String("reason", err.Error()))
	}
}

// fetchRevocationList is the keys site's list, or nothing when the tool names
// no keys site, could verify no list, names one it refuses, or it cannot be
// fetched. Each is logged: a launch still has the lists it carries.
func (h *Host) fetchRevocationList(ctx context.Context) []RevocationList {
	url := h.Tool.Plugins.RevocationListURL
	if url == "" {
		return nil
	}

	if h.Tool.Plugins.RevocationAuthority == "" {
		h.Logger.Warn("the keys site's plugin revocation list is not fetched: this tool has no revocation authority to verify it")

		return nil
	}

	if err := feature.CheckRevocationURL(url); err != nil {
		h.Logger.Warn("the keys site's plugin revocation list is not fetched", slog.String("reason", err.Error()))

		return nil
	}

	list, err := h.fetch(ctx, url, revocation.MaxListSize)
	if err != nil {
		h.Logger.Warn("the keys site's plugin revocation list could not be fetched", slog.String("reason", err.Error()))

		return nil
	}

	signature, err := h.fetch(ctx, url+".minisig", revocation.MaxSignatureSize)
	if err != nil {
		h.Logger.Warn("the keys site's plugin revocation list could not be fetched", slog.String("reason", err.Error()))

		return nil
	}

	return []RevocationList{{From: url, List: list, Signature: signature}}
}

func (h *Host) fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := h.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, errors.Newf("%s: %s", url, resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}

	if int64(len(data)) > limit {
		return nil, errors.Newf("%s is larger than %d bytes", url, limit)
	}

	return data, nil
}

// makeTrustDir creates dir at perm whatever the umask, since a root umask of
// 027 or 077 would hide the system trust file from other users. A directory
// that already exists keeps the mode its owner gave it.
func makeTrustDir(dir string, perm os.FileMode) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}

	if err := os.MkdirAll(dir, perm); err != nil {
		return errors.Wrapf(err, "creating %s", dir)
	}

	return errors.Wrapf(os.Chmod(dir, perm), "setting the mode of %s", dir)
}

// writeTrustFile replaces path with f through a rename, so a crash leaves one
// file or the other.
func writeTrustFile(path string, f *TrustFile, scope Scope) error {
	data, err := f.Marshal()
	if err != nil {
		return errors.Wrap(err, "encoding the plugin trust file")
	}

	dirPerm, filePerm := trustPerms(scope)

	if err := makeTrustDir(filepath.Dir(path), dirPerm); err != nil {
		return err
	}

	return replaceFile(path, data, filePerm)
}

// replaceFile writes data to path through a rename, so a crash leaves the old
// file or the new one.
func replaceFile(path string, data []byte, filePerm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return errors.Wrapf(err, "writing beside %s", path)
	}

	written := false

	defer func() {
		if !written {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return errors.Wrapf(err, "writing %s", tmp.Name())
	}

	if err := tmp.Chmod(filePerm); err != nil {
		return errors.Wrapf(err, "setting the mode of %s", tmp.Name())
	}

	if err := tmp.Sync(); err != nil {
		return errors.Wrapf(err, "writing %s", tmp.Name())
	}

	if err := tmp.Close(); err != nil {
		return errors.Wrapf(err, "writing %s", tmp.Name())
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		return errors.Wrapf(err, "replacing %s", path)
	}

	written = true

	return nil
}
