package pluginhost

import (
	"bytes"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go/errors"
)

// TrustFileName is the plugin trust file, in the tool's user directory and
// /etc/<tool> (spec 0223 D54).
const TrustFileName = "plugins.yaml"

const trustFileVersion = 1

var (
	// ErrTrustFileInvalid is a trust file that does not decode as a known
	// version. It refuses every plugin and never falls back to the other file
	// (spec 0223 D62).
	ErrTrustFileInvalid = errors.NewSentinel("gtb.pluginhost.trust_file_invalid",
		"the plugin trust file cannot be read")
	// ErrTrustFileVersion is a trust file written by a newer host.
	ErrTrustFileVersion = errors.NewSentinel("gtb.pluginhost.trust_file_version",
		"the plugin trust file was written by a newer version")
	// ErrPluginNotTrusted is a plugin with no record in either trust file.
	ErrPluginNotTrusted = errors.NewSentinel("gtb.pluginhost.plugin_not_trusted",
		"the plugin is not trusted")
	// ErrPluginChanged is a plugin whose bytes match no record that trusts it.
	ErrPluginChanged = errors.NewSentinel("gtb.pluginhost.plugin_changed",
		"the plugin has changed since it was trusted")
)

var (
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	goTypePattern = regexp.MustCompile(` in type [\w.\[\]*]+`)
)

// ValidName reports whether name can name a plugin: it becomes a root
// command and a file name, so it is lower-case letters, digits and hyphens.
func ValidName(name string) bool {
	return namePattern.MatchString(name)
}

// Transport is the transport a plugin's record pins (spec 0223 D13, D44).
type Transport string

// The transports a record may pin. Empty means TransportAuto.
const (
	TransportAuto  Transport = "auto"
	TransportUnix  Transport = "unix"
	TransportTCP   Transport = "tcp"
	TransportStdio Transport = "stdio"
)

// Record is what trusting one plugin build recorded (spec 0223 D62).
type Record struct {
	Digest          string         `yaml:"digest"`
	Signer          string         `yaml:"signer,omitempty"`
	ApprovedKeys    []string       `yaml:"approved_keys,omitempty"`
	ApprovedSecrets []string       `yaml:"approved_secrets,omitempty"`
	Transport       Transport      `yaml:"transport,omitempty"`
	Tree            map[string]any `yaml:"tree,omitempty"`
	Source          map[string]any `yaml:"source,omitempty"`
}

// TrustFile is one plugins.yaml.
type TrustFile struct {
	Version int               `yaml:"version"`
	Plugins map[string]Record `yaml:"plugins,omitempty"`
}

// ParseTrustFile decodes a trust file strictly. An empty file, or one holding
// only comments, trusts nothing.
func ParseTrustFile(data []byte) (TrustFile, error) {
	version, err := trustFileVersionOf(data)
	if err != nil || version == 0 {
		return TrustFile{}, err
	}

	var f TrustFile

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	if err := dec.Decode(&f); err != nil {
		return TrustFile{}, errors.Wrap(ErrTrustFileInvalid, decodeProblem(err))
	}

	if err := f.validate(); err != nil {
		return TrustFile{}, err
	}

	return f, nil
}

// trustFileVersionOf reads the version before the strict decode, so a newer
// file's fields are reported as a newer file rather than as unknown fields.
// It returns 0 for an empty file.
func trustFileVersionOf(data []byte) (int, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))

	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return 0, nil
		}

		return 0, errors.Wrap(ErrTrustFileInvalid, err.Error())
	}

	if err := dec.Decode(&yaml.Node{}); !errors.Is(err, io.EOF) {
		return 0, errors.Wrap(ErrTrustFileInvalid, "it must hold one document")
	}

	if len(doc.Content) == 0 {
		return 0, nil
	}

	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return 0, errors.Wrapf(ErrTrustFileInvalid, "line %d: it must be a mapping", root.Line)
	}

	return versionIn(root)
}

func versionIn(root *yaml.Node) (int, error) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "version" {
			continue
		}

		value := root.Content[i+1]

		v, err := strconv.Atoi(value.Value)
		if err != nil || v < 1 {
			return 0, errors.Wrapf(ErrTrustFileInvalid, "line %d: version must be a positive whole number", value.Line)
		}

		if v > trustFileVersion {
			return 0, errors.WithHint(errors.Wrapf(ErrTrustFileVersion, "it is version %d, and this host reads up to version %d", v, trustFileVersion),
				"Update this tool, or trust the plugin again with this version.")
		}

		return v, nil
	}

	return 0, errors.Wrapf(ErrTrustFileInvalid, "line %d: it has no version", root.Line)
}

// decodeProblem is the decoder's report without its Go type names, which
// mean nothing to the person editing the file.
func decodeProblem(err error) string {
	var typeErr *yaml.TypeError
	if !errors.As(err, &typeErr) {
		return err.Error()
	}

	problems := make([]string, len(typeErr.Errors))
	for i, e := range typeErr.Errors {
		problems[i] = goTypePattern.ReplaceAllString(e, "")
	}

	return strings.Join(problems, "; ")
}

func (f *TrustFile) validate() error {
	for name, r := range f.Plugins {
		if !ValidName(name) {
			return errors.Wrapf(ErrTrustFileInvalid, "%q is not a plugin name", name)
		}

		if !digestPattern.MatchString(r.Digest) {
			return errors.Wrapf(ErrTrustFileInvalid, "%s: digest must be sha256:<64 lower-case hex digits>", name)
		}

		switch r.Transport {
		case "", TransportAuto, TransportUnix, TransportTCP, TransportStdio:
		default:
			return errors.Wrapf(ErrTrustFileInvalid, "%s: transport %q is not auto, unix, tcp or stdio", name, r.Transport)
		}
	}

	return nil
}

// Put records a trusted build of name. Trusting a plugin again keeps the
// transport its record pinned (spec 0223 D62).
func (f *TrustFile) Put(name string, r Record) {
	if f.Plugins == nil {
		f.Plugins = map[string]Record{}
	}

	if r.Transport == "" {
		r.Transport = f.Plugins[name].Transport
	}

	f.Plugins[name] = r
}

// Forget removes name's record, reporting whether there was one.
func (f *TrustFile) Forget(name string) bool {
	_, ok := f.Plugins[name]
	delete(f.Plugins, name)

	return ok
}

// Marshal encodes the file at the version this host writes.
func (f *TrustFile) Marshal() ([]byte, error) {
	out := *f
	out.Version = trustFileVersion

	return yaml.Marshal(out)
}

// Scope is the trust file a record came from.
type Scope int

// The trust files, in the order a record is looked for.
const (
	ScopeNone Scope = iota
	ScopeUser
	ScopeSystem
)

// TrustFiles is the user's trust file and the system's.
type TrustFiles struct {
	User   TrustFile
	System TrustFile
}

// Selection is the record a launch uses.
type Selection struct {
	Record Record
	Scope  Scope
	// Matched is whether Record's digest is the build that runs.
	Matched bool
}

// Select picks name's record for the build whose digest is given (spec 0223
// D62). The first record, the user's then the system's, whose digest matches
// is used whole. With verification on, no match refuses the launch. With it
// off, the user's record, else the system's, supplies the approvals, and a
// plugin never trusted gets none (D42).
func (t TrustFiles) Select(name, digest string, verified bool) (Selection, error) {
	user, inUser := t.User.Plugins[name]
	system, inSystem := t.System.Plugins[name]

	switch {
	case inUser && user.Digest == digest:
		return Selection{Record: user, Scope: ScopeUser, Matched: true}, nil
	case inSystem && system.Digest == digest:
		return Selection{Record: system, Scope: ScopeSystem, Matched: true}, nil
	}

	if verified {
		if !inUser && !inSystem {
			return Selection{}, errors.Wrapf(ErrPluginNotTrusted, "%s: trust it with `plugin trust %s`", name, name)
		}

		return Selection{}, errors.Wrapf(ErrPluginChanged, "%s: trust this build with `plugin trust %s`", name, name)
	}

	switch {
	case inUser:
		return Selection{Record: user, Scope: ScopeUser}, nil
	case inSystem:
		return Selection{Record: system, Scope: ScopeSystem}, nil
	}

	return Selection{Scope: ScopeNone}, nil
}

// Overrides names, sorted, every plugin with a record in both files, whose
// user record wins for that user (spec 0223 D62).
func (t TrustFiles) Overrides() []string {
	var names []string

	for name := range t.User.Plugins {
		if _, ok := t.System.Plugins[name]; ok {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return names
}
