package generator

// Input validation for the fields that flow from user input (CLI
// flags, interactive wizard, regenerate manifest) into the skeleton
// templates. Validation is the primary defence against the template
// injection class catalogued in
// https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0055-generator-template-escaping:
// most injection vectors collapse if the input character class is
// constrained. The template_escape.go helpers provide defence-in-depth
// on top.
//
// Every exported Validate* function:
//
//   - Normalises the input to Unicode NFC before validating. Homoglyph
//     attacks and combining-mark tricks fail fast this way.
//   - Returns a wrapped [ErrInvalidInput] sentinel on rejection so
//     callers can discriminate validation errors via errors.Is.
//   - Never echoes the offending value above DEBUG — callers may log
//     the field name and the rule that failed, not the input.

import (
	"cmp"
	"fmt"
	"maps"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"

	gochat "gitlab.com/phpboyscout/go/chat"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/forge"

	"golang.org/x/mod/modfile"
	"golang.org/x/net/idna"
	"golang.org/x/text/unicode/norm"
)

const (
	maxDescriptionLen       = 500
	maxLongDescriptionLen   = 4000
	maxFlagDefaultCodeLen   = 128
	maxRepoNameLen          = 255
	maxSigningEmailLen      = 254
	maxOrgLenGitHub         = 39
	maxGitLabSubgroupDepth  = 4
	maxGitLabNamespaceLen   = 255
	maxTeamsLen             = 100
	maxTelemetryEndpointLen = 2048
	maxCIComponentSourceLen = 255
	maxUpdateIntervalLen    = 32
	truncatedInputLen       = 32
)

// ErrInvalidInput is the sentinel wrapped by every Validate* failure.
// Discriminate with errors.Is in callers that need to distinguish
// validation failures from other error shapes.
var ErrInvalidInput = errors.NewSentinel("gtb.generator.invalid_input", "invalid generator input")

var (
	nameRe         = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	commandNameRe  = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	envPrefixRe    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,31}$`)
	slackChannelRe = regexp.MustCompile(`^[a-z0-9-]{1,80}$`)
	slackTeamRe    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,20}$`)
	ghOrgRe        = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}$`)
	glSegmentRe    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)
	// Go module path segment: letters, digits, ., _, ~, -. Path
	// components are separated by "/"; a leading domain component may
	// contain ":" when a port is appended.
	repoSegmentRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._~-]*$`)
	// signingBackendRe matches registered `sigillum sign` backend names
	// (e.g. "aws-kms", "local"): lowercase alphanumeric with hyphens.
	signingBackendRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	// kmsRegionRe matches AWS region identifiers (e.g. "eu-west-2",
	// "us-gov-west-1"): lowercase alphanumeric with hyphens.
	kmsRegionRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	// signingKeyIDRe matches KMS key ids, ARNs
	// (arn:aws:kms:region:account:key/uuid), aliases (alias/name), and
	// the local backend's PEM paths (./release.pem). The class excludes
	// quotes, whitespace, and control characters, so a value can never
	// break out of the double-quoted YAML scalar it is rendered into.
	signingKeyIDRe = regexp.MustCompile(`^[a-zA-Z0-9:/_.=+,@-]{1,256}$`)
	// publicKeySegmentRe matches one path segment of the armored
	// public-key path. A leading alphanumeric forecloses "." and ".."
	// segments.
	publicKeySegmentRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,254}$`)
	// flagNameRe matches a generated command's flag name (the long form
	// passed to cobra's Flags().XxxVar): kebab-case, a lowercase letter
	// first, at most 64 characters. The name flows into a generated Go
	// identifier (pascalCase) and a cobra flag registration, so the class
	// is constrained the same way command names are.
	flagNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	// flagDefaultCodeRe matches the only shapes `default_is_code: true`
	// legitimately renders through jen.Id: a bare Go identifier
	// (defaultTimeout) or a dot-joined selector (time.Second,
	// pkg.sub.Const). Everything else — calls, operators, literals,
	// statements — is rejected at the gate, because the sink emits the
	// value verbatim as Go source. Empirically no manifest, template, or
	// fixture uses expression defaults, so the strict grammar is
	// sufficient (see the 2026-07-23 hardening spec).
	flagDefaultCodeRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)
	// signingEmailRe is an email-shaped character class (single `@`
	// guaranteed by construction, no whitespace or control characters)
	// consistent with the space-separated KV encoding of the generated
	// provenance annotation, which the value is written into.
	signingEmailRe = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)
)

// signingKeySources is the trust-anchor enum recorded in the manifest and
// the provenance annotation; empty selects the framework default ("both").
var signingKeySources = map[string]bool{
	"":         true,
	"embedded": true,
	"external": true,
	"both":     true,
}

// releaseSourceTypes is every type a generated tool can release from: each
// forge the generator can host a project on (spec 0195 D4) plus the static
// channel (spec 0203 D1). Empty is a project that is not hosted and does not
// self-update. The withdrawn direct type is refused with its own message.
var releaseSourceTypes = func() map[string]bool {
	types := map[string]bool{"": true, props.ReleaseSourceStatic: true}
	for _, id := range ForgeBackends() {
		types[string(id)] = true
	}

	return types
}()

// validFlagTypes is the set of flag types the command generator renders,
// derived from the templates' one flag-type table so the two cannot drift;
// the empty type means string. A type outside this set is refused before
// generation rather than rendered as a string flag.
var validFlagTypes = func() map[string]bool {
	valid := map[string]bool{"": true}
	for _, t := range templates.FlagTypes() {
		valid[t] = true
	}

	return valid
}()

// reservedCommandNames are command names the generator claims for itself:
// "root" is the scaffolded root command package and "options" collides with
// the generated options struct file.
var reservedCommandNames = map[string]bool{
	"options": true,
	"root":    true,
	// external is reserved for the external-command adapter package
	// (pkg/cmd/external/attach.go) — it is framework-structural, never a
	// generated command. See the external-command-attachment spec.
	"external": true,
}

// ValidateCommandName enforces the naming rule for generated commands —
// kebab-case plus underscore, a lowercase letter first, at most 64
// characters: ^[a-z][a-z0-9_-]{0,63}$. Path separators and dots are
// rejected explicitly (before the character-class check) because the name
// flows into filepath.Join(path, "pkg", "cmd", name) and FS.RemoveAll —
// this rule is the gate that forecloses path traversal from CLI flags and
// tampered manifests alike.
func ValidateCommandName(name string) error {
	n := norm.NFC.String(name)
	if n == "" {
		return rejectf("CommandName", "command name must not be empty", "")
	}

	if strings.ContainsAny(n, `/\`) || strings.Contains(n, ".") {
		return rejectf("CommandName",
			"command name must not contain path separators (`/`, `\\`) or dots (`.`, `..`)",
			n)
	}

	if reservedCommandNames[n] {
		return rejectf("CommandName", fmt.Sprintf("command name %q is reserved", n), n)
	}

	if !commandNameRe.MatchString(n) {
		return rejectf("CommandName",
			"command name must match ^[a-z][a-z0-9_-]{0,63}$ — lowercase letter first, then lowercase letters, digits, hyphens, or underscores, max 64 chars",
			n)
	}

	return nil
}

// ValidateParentPath validates a `/`-separated parent command path as
// supplied via --parent. The literal "root" (and the empty string) mean
// the root command and are accepted as-is; every other segment must be a
// valid command name.
func ValidateParentPath(parent string) error {
	p := strings.TrimSpace(parent)
	if p == "" || p == "root" {
		return nil
	}

	for _, seg := range strings.Split(strings.Trim(p, "/"), "/") {
		if err := ValidateCommandName(seg); err != nil {
			return err
		}
	}

	return nil
}

// validateOptionalPattern accepts an empty value (these fields are all
// optional in the manifest schema) and otherwise requires the
// NFC-normalised value to match the given anchored pattern.
func validateOptionalPattern(field, value string, re *regexp.Regexp, rule string) error {
	if value == "" {
		return nil
	}

	v := norm.NFC.String(value)
	if !re.MatchString(v) {
		return rejectf(field, rule, v)
	}

	return nil
}

// ValidateSigningBackend accepts an empty string (meaning "default") and
// otherwise enforces the registered-backend-name character class.
func ValidateSigningBackend(backend string) error {
	return validateOptionalPattern("SigningBackend", backend, signingBackendRe,
		"signing backend must match ^[a-z][a-z0-9-]{0,31}$")
}

// ValidateSigningKMSRegion accepts an empty string and otherwise enforces
// the AWS region character class.
func ValidateSigningKMSRegion(region string) error {
	return validateOptionalPattern("SigningKMSRegion", region, kmsRegionRe,
		"KMS region must match ^[a-z][a-z0-9-]{0,31}$")
}

// ValidateSigningKeyID accepts an empty string and otherwise enforces the
// KMS key-id / ARN / alias character class (which also admits the local
// backend's PEM paths). The value is rendered into the generated
// .goreleaser.yaml, so quotes, whitespace, and control characters are all
// outside the class. A literal `..` substring is rejected as
// defence-in-depth: legitimate KMS ids, ARNs, aliases, and the local
// backend's relative PEM paths never contain it, mirroring how
// ValidateCommandName forecloses traversal.
func ValidateSigningKeyID(keyID string) error {
	if keyID == "" {
		return nil
	}

	if strings.Contains(keyID, "..") {
		return rejectf("SigningKeyID",
			"signing key id must not contain `..`",
			keyID)
	}

	return validateOptionalPattern("SigningKeyID", keyID, signingKeyIDRe,
		"signing key id must match ^[a-zA-Z0-9:/_.=+,@-]{1,256}$ (a KMS id/ARN/alias, or a PEM path for the local backend)")
}

// ValidateSigningPublicKey accepts an empty string and otherwise requires a
// clean, slash-separated path relative to the project root (the manifest
// documents the field as the path to the armored public-key file, e.g.
// internal/trustkeys/keys/signing-key-v1.asc). A single leading `./` is
// normalised away as a friendliness affordance, so `./key.asc` is treated
// as `key.asc`. Absolute paths, `..` escapes, backslashes, and any other
// unclean forms are still rejected — the path must resolve inside the
// project root.
func ValidateSigningPublicKey(publicKey string) error {
	if publicKey == "" {
		return nil
	}

	p := norm.NFC.String(publicKey)
	if strings.HasPrefix(p, "/") || strings.Contains(p, `\`) {
		return rejectf("SigningPublicKey",
			"public key must be a `/`-separated path relative to the project root",
			p)
	}

	// Normalise a single leading `./` before the cleanliness check so that
	// the friendly `./key.asc` form is accepted. Anything beyond the one
	// leading `./` (e.g. `././`, `./../`) remains unclean and is rejected
	// by the path.Clean comparison below.
	p = strings.TrimPrefix(p, "./")

	if p == "" || path.Clean(p) != p {
		return rejectf("SigningPublicKey",
			"public key must be a clean relative path (no `.`, `..`, doubled, or trailing slashes)",
			p)
	}

	for _, seg := range strings.Split(p, "/") {
		if !publicKeySegmentRe.MatchString(seg) {
			return rejectf("SigningPublicKey",
				fmt.Sprintf("public key path segment %q must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,254}$", seg),
				p)
		}
	}

	return nil
}

// ValidatePackagePath validates the `--package` argument to `generate docs`: it
// must be a clean, `/`-separated path relative to the project root, with no
// absolute prefix and no `..` traversal. This forecloses writing the generated
// doc outside docs/ (the value flows verbatim into filepath.Join for both the
// source dir and the output path). Segments share the public-key character class.
func ValidatePackagePath(pkgPath string) error {
	if pkgPath == "" {
		return rejectf("PackagePath", "package path must not be empty", "")
	}

	p := norm.NFC.String(pkgPath)
	if strings.HasPrefix(p, "/") || strings.Contains(p, `\`) {
		return rejectf("PackagePath",
			"package path must be a `/`-separated path relative to the project root",
			p)
	}

	// Accept a single friendly leading `./`; anything beyond it stays unclean.
	p = strings.TrimPrefix(p, "./")

	if p == "" || path.Clean(p) != p {
		return rejectf("PackagePath",
			"package path must be a clean relative path (no `.`, `..`, doubled, or trailing slashes)",
			p)
	}

	for _, seg := range strings.Split(p, "/") {
		if !publicKeySegmentRe.MatchString(seg) {
			return rejectf("PackagePath",
				fmt.Sprintf("package path segment %q must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,254}$", seg),
				p)
		}
	}

	return nil
}

// ValidateName enforces the naming rule for the scaffolded tool —
// lowercase alphanumeric with optional hyphens, a letter first, and
// at most 64 characters. This tight rule simultaneously forecloses
// path traversal, Unicode spoofing, and YAML/TOML/Markdown/shell
// injection because none of the dangerous characters are in the class.
func ValidateName(name string) error {
	n := norm.NFC.String(name)
	if n == "" {
		return rejectf("Name", "name must not be empty", "")
	}

	if !nameRe.MatchString(n) {
		return rejectf("Name",
			"name must match ^[a-z][a-z0-9-]{0,63}$ — lowercase letter first, then lowercase letters, digits, or hyphens, max 64 chars",
			n)
	}

	return nil
}

// ValidateFlagName enforces the naming rule for a generated command's
// flag: kebab-case, a lowercase letter first, at most 64 characters
// (^[a-z][a-z0-9-]{0,63}$). The name becomes a Go identifier in the
// generated options struct and a cobra flag registration, so the same
// constraint as command names applies.
func ValidateFlagName(name string) error {
	n := norm.NFC.String(name)
	if n == "" {
		return rejectf("FlagName", "flag name must not be empty", "")
	}

	if !flagNameRe.MatchString(n) {
		return rejectf("FlagName",
			"flag name must match ^[a-z][a-z0-9-]{0,63}$ — lowercase letter first, then lowercase letters, digits, or hyphens, max 64 chars",
			n)
	}

	return nil
}

// ValidateFlagShorthand accepts an empty string (meaning "no shorthand") and
// otherwise requires exactly one ASCII letter, which becomes cobra's single-rune
// shorthand (the `-x` form). Anything longer or non-letter is rejected before it
// reaches the StringVarP registration in the generated code.
func ValidateFlagShorthand(shorthand string) error {
	if shorthand == "" {
		return nil
	}

	if len(shorthand) != 1 || !isASCIILetter(rune(shorthand[0])) {
		return rejectf("FlagShorthand",
			"flag shorthand must be a single ASCII letter (e.g. v for -v)",
			shorthand)
	}

	return nil
}

func isASCIILetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// ValidateFlagType rejects a flag type the command generator can't
// render. The empty string and "string" are accepted (both map to a
// string flag); every other value must be one the generator's
// flagFuncMap knows. Without this gate an unknown type silently
// degrades to a string flag in the generated code.
func ValidateFlagType(flagType string) error {
	t := norm.NFC.String(flagType)
	if !validFlagTypes[t] {
		return rejectf("FlagType",
			"flag type must be one of: string, bool, int, int32, int64, uint, uint32, uint64, float64, duration, stringSlice, stringArray, intSlice",
			t)
	}

	return nil
}

// ValidateDescription enforces a bounded-length, control-character-free
// description that is safe to interpolate into YAML/TOML string values
// and Markdown prose. The rule explicitly forbids `{{` / `}}` as a
// belt-and-braces guard: text/template does not re-parse interpolated
// data, so this is not exploitable today, but matching the pattern
// lets a future change (e.g. switching to html/template with its
// `{{`-as-action reparsing) remain safe.
func ValidateDescription(desc string) error {
	d := norm.NFC.String(desc)

	if len(d) > maxDescriptionLen {
		return rejectf("Description",
			fmt.Sprintf("description must be at most %d bytes after NFC normalisation", maxDescriptionLen),
			d)
	}

	if strings.Contains(d, "{{") || strings.Contains(d, "}}") {
		return rejectf("Description",
			"description must not contain `{{` or `}}` (template-directive lookalikes)",
			d)
	}

	if err := rejectControlChars(d, "Description", []rune{'\t'}); err != nil {
		return err
	}

	return nil
}

// ValidateMCPTitle applies the description rule to an MCP display title: it
// reaches an MCP client verbatim and is interpolated into generated Go, so the
// same bound, control-character and template-lookalike rules hold.
func ValidateMCPTitle(title string) error {
	if title == "" {
		return nil
	}

	return ValidateDescription(title)
}

// ValidateLongDescription enforces a bounded-length, control-character-free
// long description. Unlike [ValidateDescription], newlines are permitted —
// multi-line long descriptions are legitimate — and `|` need not be banned
// because the Markdown table sink escapes it (escapeMarkdownTableCell).
func ValidateLongDescription(desc string) error {
	d := norm.NFC.String(desc)

	if len(d) > maxLongDescriptionLen {
		return rejectf("LongDescription",
			fmt.Sprintf("long description must be at most %d bytes after NFC normalisation", maxLongDescriptionLen),
			d)
	}

	return rejectControlChars(d, "LongDescription", []rune{'\t', '\n'})
}

// ValidateGoVersion accepts an empty string or a version go.mod's go line takes.
func ValidateGoVersion(version string) error {
	if version == "" || modfile.GoVersionRE.MatchString(version) {
		return nil
	}

	return rejectf("GoVersion", "Go version must be one go.mod accepts, such as 1.27 or 1.27.1", version)
}

// ValidateArgs accepts an empty string or one of cobra's own argument validators.
func ValidateArgs(args string) error {
	if args == "" {
		return nil
	}

	if _, ok := templates.ParseArgsValidator(args); !ok {
		return rejectf("Args", "positional arguments must be "+templates.ArgsValidatorForms, args)
	}

	return nil
}

var (
	argNameRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

	// reservedArgNameRe matches the words the generic placeholders and cobra
	// put in a usage line, so a label can be told from one when it is read back.
	reservedArgNameRe = regexp.MustCompile(`^(?:arg[0-9]*|args|more|flags|command)$`)
)

// ValidateArgNames accepts labels for the positional arguments the validator
// args leaves room for: one per slot, and one for an open tail.
func ValidateArgNames(names []string, args string) error {
	if len(names) == 0 {
		return nil
	}

	for i, name := range names {
		switch {
		case !argNameRe.MatchString(name):
			return rejectf("ArgNames", "an argument name must be lower-case letters, digits, '-' and '_', starting with a letter", name)
		case reservedArgNameRe.MatchString(name):
			return rejectf("ArgNames", "an argument can't be named arg, args, more, flags or command, or arg and a number: usage lines already use those words", name)
		case slices.Contains(names[:i], name):
			return rejectf("ArgNames", "two arguments have the same name", name)
		}
	}

	if slots := len(templates.UsageWords(args, nil)); len(names) > slots {
		return rejectf("ArgNames", fmt.Sprintf("there are more argument names than arguments: %s has room for %d", cmp.Or(args, "a command with no --args"), slots), strings.Join(names, ", "))
	}

	return nil
}

// ValidateFlagDefaultCode gates a flag default that renders as Go source
// (`default_is_code: true` emits the value verbatim via jen.Id). Only a
// bare identifier or a dot-joined selector (`defaultTimeout`,
// `time.Second`) is accepted — the shapes jen.Id is legitimately used
// for. Calls, operators, literals, and anything statement-like are
// rejected so a tampered manifest cannot compile arbitrary Go into a
// regenerated tool. Empty means "zero value" and is accepted.
func ValidateFlagDefaultCode(def string) error {
	if def == "" {
		return nil
	}

	d := norm.NFC.String(def)
	if len(d) > maxFlagDefaultCodeLen {
		return rejectf("FlagDefaultCode",
			fmt.Sprintf("code default must be at most %d bytes after NFC normalisation", maxFlagDefaultCodeLen),
			d)
	}

	if !flagDefaultCodeRe.MatchString(d) {
		return rejectf("FlagDefaultCode",
			"code default must be a Go identifier or dot-joined selector (e.g. defaultTimeout, time.Second)",
			d)
	}

	return nil
}

// ValidateSigningExternalKeyEmail accepts an empty string and otherwise
// enforces an email-shaped character class: single `@`, no whitespace, no
// control characters. The value is written raw into the `// gtb:signing`
// annotation of the generated provenance file, so a newline could
// otherwise break out of the comment line.
func ValidateSigningExternalKeyEmail(email string) error {
	if email == "" {
		return nil
	}

	e := norm.NFC.String(email)
	if len(e) > maxSigningEmailLen {
		return rejectf("SigningExternalKeyEmail",
			fmt.Sprintf("external key email must be at most %d bytes", maxSigningEmailLen),
			e)
	}

	if !signingEmailRe.MatchString(e) {
		return rejectf("SigningExternalKeyEmail",
			"external key email must be email-shaped: local part, a single `@`, and a domain, with no whitespace or control characters",
			e)
	}

	return nil
}

// helpTypes is the help-channel enum the root template renders; "none" and
// empty both mean no channel.
var helpTypes = map[string]bool{
	"":      true,
	"none":  true,
	"slack": true,
	"teams": true,
}

// ValidateHelpType restricts the help channel to the known enum: "slack",
// "teams", "none", or empty.
func ValidateHelpType(helpType string) error {
	if !helpTypes[norm.NFC.String(helpType)] {
		return rejectf("HelpType", "help type must be one of: slack, teams, none (or empty)", helpType)
	}

	return nil
}

// ValidateSigningKeySource restricts the trust-anchor source to the known
// enum: "embedded", "external", "both", or empty for the framework default.
func ValidateSigningKeySource(source string) error {
	if !signingKeySources[norm.NFC.String(source)] {
		return rejectf("SigningKeySource",
			"signing key source must be one of: embedded, external, both (or empty for the default)",
			source)
	}

	return nil
}

// ValidateReleaseSourceType restricts the manifest release-source provider
// to releaseSourceTypes, refusing the withdrawn direct channel by name.
func ValidateReleaseSourceType(sourceType string) error {
	if norm.NFC.String(sourceType) == releaseChannelDirect {
		return rejectf("ReleaseSourceType",
			"the direct release channel was withdrawn (spec 0203 D9); set release_source.type to static with release_source.static.base_url, or to the forge",
			sourceType)
	}

	if !releaseSourceTypes[norm.NFC.String(sourceType)] {
		return rejectf("ReleaseSourceType",
			"release source type must be a forge backend ("+joinFeatureIDs(ForgeBackends())+"), static, or empty",
			sourceType)
	}

	return nil
}

// ValidateReleaseBaseURL accepts the static channel's base URL the way a
// chat provider endpoint is accepted (spec 0203 D1): absolute https, no
// userinfo, no placeholder host. Plain http is refused, not warned; a tool
// downloads executables from here. Each refusal is worded for the release
// store and quotes nothing of the URL, because a malformed one can still hold
// a credential the parser didn't recognise as userinfo (#192).
func ValidateReleaseBaseURL(baseURL string) error {
	if rule := releaseBaseURLRefusal(baseURL); rule != "" {
		return rejectf("ReleaseBaseURL", rule, "")
	}

	return nil
}

// releaseBaseURLRefusal is why baseURL can't be a release base URL, or "" when
// it can.
func releaseBaseURLRefusal(baseURL string) string {
	if baseURL == "" {
		return "release base URL must not be empty"
	}

	if len(baseURL) > gochat.MaxBaseURLLength {
		return fmt.Sprintf("release base URL is %d bytes, more than the %d allowed", len(baseURL), gochat.MaxBaseURLLength)
	}

	if strings.ContainsFunc(baseURL, func(r rune) bool { return r < 0x20 || r == 0x7F }) {
		return "release base URL must not contain control characters"
	}

	u, err := url.Parse(baseURL)
	if err != nil {
		return "release base URL is not a valid URL"
	}

	if u.User != nil {
		return "release base URL must not carry credentials: a tool reads its releases anonymously"
	}

	if rule := releaseBaseURLShape(u); rule != "" {
		return rule
	}

	if gochat.ValidateBaseURL(baseURL, false) != nil {
		return "release base URL names a host releases can't be served from, such as a placeholder or reserved one; use the host your releases are uploaded to"
	}

	return ""
}

// releaseBaseURLShape is why u can't be a release base URL, or "" when it can.
func releaseBaseURLShape(u *url.URL) string {
	switch {
	case !strings.EqualFold(u.Scheme, "https"):
		return "release base URL must use https, because a tool downloads its executables from it"
	case u.Host == "":
		return "release base URL must name the release store's host"
	case u.RawQuery != "" || u.Fragment != "":
		return "release base URL must carry no query or fragment"
	}

	return ""
}

// HomebrewForge reports whether a project on backend can publish to a tap:
// GitLab and GitHub, the forges with a CI skeleton to push from.
func HomebrewForge(backend props.FeatureID) bool {
	return backend == forge.GitlabFeature || backend == forge.GithubFeature
}

// ValidateHomebrewTap accepts a tap on the project's own forge (spec 0212):
// a GitLab or GitHub project, a path in that forge's namespace class, and a
// release Homebrew can download without credentials. An empty tap publishes
// nothing and is always valid.
func ValidateHomebrewTap(tap string, backend props.FeatureID, private, static bool) error {
	if tap == "" {
		return nil
	}

	if !HomebrewForge(backend) {
		return rejectf("HomebrewTap", "a Homebrew tap needs a project hosted on GitLab or GitHub", tap)
	}

	owner, name, err := splitRepoPath(tap)
	if err != nil {
		return rejectf("HomebrewTap", "a Homebrew tap is <owner>/<name> on the project's forge", tap)
	}

	if err := ValidateOrg(owner, string(backend)); err != nil {
		return err
	}

	if err := ValidateRepoName(name); err != nil {
		return err
	}

	if private && !static {
		return rejectf("HomebrewTap",
			"a private project's releases need credentials Homebrew does not send; publish on the static channel to use a tap", tap)
	}

	return nil
}

// ValidateRepoName enforces the shape of the manifest's bare repository
// name (release_source.repo — a single path segment, unlike the CLI
// --repo module path handled by [ValidateRepo]). The value is joined
// into `{{ .Repo }}` / `{{ .ModulePath }}` and rendered raw into
// CI-executed files (.gitlab-ci.yml, .goreleaser.yaml), so quotes,
// whitespace, brackets, and separators are all outside the class.
func ValidateRepoName(name string) error {
	n := norm.NFC.String(name)
	if n == "" {
		return rejectf("RepoName", "repository name must not be empty", "")
	}

	if len(n) > maxRepoNameLen {
		return rejectf("RepoName",
			fmt.Sprintf("repository name must be at most %d bytes after NFC normalisation", maxRepoNameLen),
			n)
	}

	if !repoSegmentRe.MatchString(n) {
		return rejectf("RepoName",
			"repository name must match ^[a-zA-Z0-9][a-zA-Z0-9._~-]*$",
			n)
	}

	return nil
}

// ValidateRepo enforces Go module path rules: a domain-style first
// component followed by one or more `[a-zA-Z0-9._~-]+` path segments,
// no leading/trailing `/`, and no `..` segments. `go mod tidy` would
// also reject invalid paths, but failing early surfaces a useful
// error at generation time rather than at first build.
func ValidateRepo(repo string) error {
	r := norm.NFC.String(repo)
	if r == "" {
		return rejectf("Repo", "repository must not be empty", "")
	}

	if strings.HasPrefix(r, "/") || strings.HasSuffix(r, "/") {
		return rejectf("Repo", "repository must not start or end with `/`", r)
	}

	const minRepoSegments = 2

	segments := strings.Split(r, "/")
	if len(segments) < minRepoSegments {
		return rejectf("Repo", "repository must contain at least one `/` (e.g. github.com/org/repo)", r)
	}

	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return rejectf("Repo", fmt.Sprintf("repository segment %q is not permitted", seg), r)
		}

		if !repoSegmentRe.MatchString(seg) {
			return rejectf("Repo",
				fmt.Sprintf("repository segment %q must match ^[a-zA-Z0-9][a-zA-Z0-9._~-]*$", seg),
				r)
		}
	}

	return nil
}

// ValidateHost enforces an RFC 1123 hostname (optionally with `:port`).
// Punycode labels (`xn--...`) are accepted; raw Unicode labels are
// rejected — callers that need an internationalised host must supply
// the punycode form explicitly so homoglyph attacks fail visibly at
// input time rather than in a rendered URL.
func ValidateHost(host string) error {
	h := norm.NFC.String(host)
	if h == "" {
		return rejectf("Host", "host must not be empty", "")
	}

	hostname, port, hasPort := splitHostPort(h)
	if hasPort {
		if err := validatePort(port, h); err != nil {
			return err
		}
	}

	if !isASCII(hostname) {
		return rejectf("Host",
			"host must be ASCII (use the punycode form for internationalised domains)",
			h)
	}

	if _, err := idna.Lookup.ToASCII(hostname); err != nil {
		return rejectf("Host",
			"host must be a valid RFC 1123 hostname: "+err.Error(),
			h)
	}

	return nil
}

// isGitHubDotCom reports whether a host ValidateHost accepts is github.com,
// however it is spelled: any case, a trailing dot, or the https port.
func isGitHubDotCom(host string) bool {
	hostname, port, hasPort := splitHostPort(host)
	if n, err := strconv.Atoi(port); hasPort && (err != nil || n != httpsPort) {
		return false
	}

	return strings.EqualFold(strings.TrimSuffix(hostname, "."), "github.com")
}

const httpsPort = 443

// validatePort enforces a non-empty, numeric TCP port bounded to 1–65535.
// Checking digits alone let `host:99999` and `host:0` through — outside the
// valid port range — so the value is parsed and range-checked, not just
// character-classed. h is the full host[:port] value, for the error message.
func validatePort(port, h string) error {
	if port == "" {
		return rejectf("Host", "port must not be empty when `:` is present", h)
	}

	for _, r := range port {
		if r < '0' || r > '9' {
			return rejectf("Host", "port must be numeric", h)
		}
	}

	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return rejectf("Host", "port must be in the range 1-65535", h)
	}

	return nil
}

// ValidateOrg enforces the owner syntax of the forge the project is hosted
// on: GitLab allows `/`-separated nested namespaces (the one profile that
// declares NestedNamespaces), the others a single owner segment. CODEOWNERS
// silently drops invalid `@`-mentions, so catching bad input early prevents
// the scaffolded project from shipping broken ownership rules.
func ValidateOrg(org, forge string) error {
	o := norm.NFC.String(org)
	if o == "" {
		return rejectf("Org", "org must not be empty", "")
	}

	switch forge {
	case "gitlab":
		return validateGitLabOrg(o)
	case "github", "gitea", "codeberg", "bitbucket", "":
		return validateGitHubOrg(o)
	default:
		return rejectf("Org", fmt.Sprintf("unknown forge %q", forge), o)
	}
}

func validateGitHubOrg(o string) error {
	if len(o) > maxOrgLenGitHub {
		return rejectf("Org", fmt.Sprintf("GitHub org must be at most %d characters", maxOrgLenGitHub), o)
	}

	if !ghOrgRe.MatchString(o) {
		return rejectf("Org",
			"GitHub org must match ^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}$",
			o)
	}

	return nil
}

func validateGitLabOrg(o string) error {
	if len(o) > maxGitLabNamespaceLen {
		return rejectf("Org", fmt.Sprintf("GitLab namespace must be at most %d characters", maxGitLabNamespaceLen), o)
	}

	segments := strings.Split(o, "/")
	if len(segments) > maxGitLabSubgroupDepth {
		return rejectf("Org",
			fmt.Sprintf("GitLab namespace depth must be at most %d", maxGitLabSubgroupDepth),
			o)
	}

	for _, seg := range segments {
		if !glSegmentRe.MatchString(seg) {
			return rejectf("Org",
				fmt.Sprintf("GitLab namespace segment %q must match ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$", seg),
				o)
		}
	}

	return nil
}

// ValidateEnvPrefix accepts an empty string (meaning "no prefix")
// and otherwise requires an upper-snake-case prefix matching
// `^[A-Z][A-Z0-9_]{0,31}$`. Shell metacharacters are excluded by the
// class; length is bounded so the rendered env-var name stays below
// POSIX limits.
func ValidateEnvPrefix(prefix string) error {
	if prefix == "" {
		return nil
	}

	p := norm.NFC.String(prefix)
	if !envPrefixRe.MatchString(p) {
		return rejectf("EnvPrefix",
			"env prefix must match ^[A-Z][A-Z0-9_]{0,31}$",
			p)
	}

	return nil
}

// ValidateUpdatePolicy accepts an empty string (meaning "use the framework
// default of disabled") and otherwise requires one of the three known
// posture values: disabled, prompt, or enabled. The value selects a typed
// props.UpdatePolicy constant rendered into the generated tool, so an
// unknown value is rejected rather than silently treated as disabled.
func ValidateUpdatePolicy(policy string) error {
	switch policy {
	case "", "disabled", "prompt", "enabled":
		return nil
	default:
		return rejectf("UpdatePolicy",
			"update policy must be one of: disabled, prompt, enabled",
			policy)
	}
}

// ValidateConfigDir accepts an empty string (home, the default) and the two
// user directory styles.
func ValidateConfigDir(dir string) error {
	if props.ValidateConfigDir(props.ConfigDir(dir)) != nil {
		return rejectf("ConfigDir", "config directory must be one of: home, xdg", dir)
	}

	return nil
}

// normaliseConfigDir drops the default, so a manifest or root that says home
// and one that says nothing are the same.
func normaliseConfigDir(dir string) string {
	if dir == string(props.ConfigDirHome) {
		return ""
	}

	return dir
}

// ValidateConfigKeyCase accepts an empty string (folded, the default) and the
// two key modes props.ConfigSpec understands.
func ValidateConfigKeyCase(keyCase string) error {
	switch keyCase {
	case "", string(props.KeyCaseFolded), string(props.KeyCaseExact):
		return nil
	default:
		return rejectf("ConfigKeyCase", "config key case must be one of: folded, exact", keyCase)
	}
}

// normaliseKeyCase drops the default, so a manifest or root that says folded
// matches one that says nothing.
func normaliseKeyCase(keyCase string) string {
	if keyCase == string(props.KeyCaseFolded) {
		return ""
	}

	return keyCase
}

// ValidateMCPWithholdPath accepts a slash-separated command path for
// properties.mcp.withhold. Reserved words pass: the path may name a built-in
// or attached command, which gtb's own naming rules never bound. The built
// tool accepts more (props.MCPConfig refuses only an empty or spaced segment),
// so a command named outside this rule cannot be listed through gtb.
func ValidateMCPWithholdPath(path string) error {
	const rule = "a withheld MCP path is command names separated by /, each lowercase letters, digits, - or _ and starting with a letter"

	for _, segment := range strings.Split(path, "/") {
		if !commandNameRe.MatchString(segment) {
			return rejectf("MCPWithhold", rule, path)
		}
	}

	return nil
}

func validateMCPWithholdPaths(paths []string) error {
	for _, path := range paths {
		if err := ValidateMCPWithholdPath(path); err != nil {
			return err
		}
	}

	return nil
}

// ValidateFeatureName rejects any name that is not one of the toggleable
// built-in features (see ToggleableFeatures). Used by `gtb enable <feature>` /
// `gtb disable <feature>` so an unknown name fails fast with the valid set
// listed, rather than silently writing a junk manifest entry.
func ValidateFeatureName(name string) error {
	return validateFeatureNameIn(name, ToggleableFeatures)
}

// ValidateSelectableFeatureName rejects any name that `gtb generate project
// --features` cannot act on: the toggleable features, forges excluded (a forge
// is chosen with --forge-backend).
//
// Without it an unknown name was written verbatim into the manifest and then
// silently dropped at emission, so the generated tool quietly lacked the feature
// the operator asked for.
func ValidateSelectableFeatureName(name string) error {
	if slices.Contains(ForgeBackends(), props.FeatureID(name)) {
		return errors.WithHint(rejectf("Feature", "a forge is not a feature to select", name),
			"The forge is chosen with --forge-backend; credentials for further forges with --forge-credentials.")
	}

	return validateFeatureNameIn(name, SelectableFeatures)
}

func validateFeatureNameIn(name string, valid []string) error {
	if slices.Contains(valid, name) {
		return nil
	}

	return rejectf("Feature",
		"unknown feature (valid: "+strings.Join(valid, ", ")+")",
		name)
}

// ValidateConfigLayers refuses what the tool would refuse at startup: an
// unknown or repeated layer, or an order breaking spec 0204 D1.
//
// An unknown name would otherwise reach the emitter and render a props constant
// that does not exist, failing the generated project's build with an error
// pointing at generated source rather than at the manifest that caused it.
func ValidateConfigLayers(layers []string) error {
	declared := make([]props.ConfigLayer, len(layers))
	for i, l := range layers {
		declared[i] = props.ConfigLayer(l)
	}

	if err := props.ValidateConfigLayers(declared); err != nil {
		rule := err.Error()
		if why := errors.FlattenHints(err); why != "" {
			rule += ": " + why
		}

		return rejectf("ConfigLayers", rule, strings.Join(layers, ", "))
	}

	return nil
}

// validateManifestConfig checks the declared stack, and a legacy
// config_layers list in the order the first regenerate will move it to.
func validateManifestConfig(p *ManifestProperties) error {
	if err := ValidateConfigStack(p.Config.Layers, p.Config.Sources, p.Features); err != nil {
		return err
	}

	if err := ValidateConfigFormats(p.Config.Formats, p.Config.Format); err != nil {
		return err
	}

	if err := ValidateConfigDir(p.Config.Dir); err != nil {
		return err
	}

	if err := ValidateConfigKeyCase(p.Config.KeyCase); err != nil {
		return err
	}

	if err := props.ValidateConfigSpec(props.ConfigSpec{FileOnly: p.Config.FileOnly, NotFromProject: p.Config.NotFromProject}); err != nil {
		return err
	}

	return ValidateConfigLayers(canonicalConfigLayers(p.LegacyConfigLayers))
}

// ValidateUpdateCheckInterval accepts an empty string (meaning "use the
// framework default of 24h") and otherwise requires a valid, non-negative Go
// duration (as understood by time.ParseDuration, e.g. "24h", "168h", "30m").
// The value is rendered into the generated tool's props.Tool.UpdateCheckInterval
// as a time.Duration expression, so a malformed or negative value is rejected
// rather than silently falling back. A length cap bounds the parse input.
func ValidateUpdateCheckInterval(interval string) error {
	if interval == "" {
		return nil
	}

	if len(interval) > maxUpdateIntervalLen {
		return rejectf("UpdateCheckInterval",
			fmt.Sprintf("update check interval must be at most %d characters", maxUpdateIntervalLen),
			interval)
	}

	d, err := time.ParseDuration(interval)
	if err != nil {
		return rejectf("UpdateCheckInterval",
			"update check interval must be a Go duration, e.g. 24h or 168h",
			interval)
	}

	if d < 0 {
		return rejectf("UpdateCheckInterval",
			"update check interval must not be negative",
			interval)
	}

	return nil
}

// ValidateSlackChannel accepts an empty string and otherwise enforces
// Slack's own channel-name rules — lowercase, alphanumeric, hyphens,
// 1–80 characters.
func ValidateSlackChannel(channel string) error {
	if channel == "" {
		return nil
	}

	c := norm.NFC.String(strings.TrimPrefix(channel, "#"))
	if !slackChannelRe.MatchString(c) {
		return rejectf("SlackChannel",
			"slack channel must match ^[a-z0-9-]{1,80}$ (leading `#` is stripped)",
			c)
	}

	return nil
}

// ValidateSlackTeam accepts an empty string and otherwise enforces
// Slack's workspace-name rules.
func ValidateSlackTeam(team string) error {
	if team == "" {
		return nil
	}

	t := norm.NFC.String(team)
	if !slackTeamRe.MatchString(t) {
		return rejectf("SlackTeam",
			"slack team must match ^[a-zA-Z0-9][a-zA-Z0-9-]{0,20}$",
			t)
	}

	return nil
}

// ValidateTeamsChannel accepts an empty string and otherwise enforces
// generic "safe for YAML and Markdown" rules: bounded length, no
// control characters, no template-brace sequences.
func ValidateTeamsChannel(channel string) error {
	return validateTeamsValue(channel, "TeamsChannel")
}

// ValidateTeamsTeam mirrors [ValidateTeamsChannel].
func ValidateTeamsTeam(team string) error {
	return validateTeamsValue(team, "TeamsTeam")
}

func validateTeamsValue(v, field string) error {
	if v == "" {
		return nil
	}

	n := norm.NFC.String(v)

	if len(n) > maxTeamsLen {
		return rejectf(field, fmt.Sprintf("%s must be at most %d bytes", field, maxTeamsLen), n)
	}

	if strings.Contains(n, "{{") || strings.Contains(n, "}}") {
		return rejectf(field, fmt.Sprintf("%s must not contain `{{` or `}}`", field), n)
	}

	return rejectControlChars(n, field, nil)
}

// ValidateTelemetryEndpoint accepts an empty string (meaning "no
// endpoint") and otherwise requires a syntactically valid HTTP or
// HTTPS URL, bounded in length and free of control characters.
func ValidateTelemetryEndpoint(endpoint string) error {
	if endpoint == "" {
		return nil
	}

	e := norm.NFC.String(endpoint)

	if len(e) > maxTelemetryEndpointLen {
		return rejectf("TelemetryEndpoint",
			fmt.Sprintf("endpoint must be at most %d bytes", maxTelemetryEndpointLen),
			e)
	}

	if err := rejectControlChars(e, "TelemetryEndpoint", nil); err != nil {
		return err
	}

	u, err := url.Parse(e)
	if err != nil {
		return rejectf("TelemetryEndpoint", "endpoint must parse as a URL", e)
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return rejectf("TelemetryEndpoint", "endpoint scheme must be http or https", e)
	}

	if u.Host == "" {
		return rejectf("TelemetryEndpoint", "endpoint must include a host", e)
	}

	return nil
}

// ValidateCIComponentSource accepts an empty string (meaning "use the
// framework default") and otherwise requires a bare host/path component
// source such as `gitlab.com/phpboyscout/cicd`. The value is interpolated
// verbatim into an unquoted YAML include path in the scaffolded
// .gitlab-ci.yml, so it is restricted to a strict character class
// (alphanumerics, `.`, `-`, `_`, `/`) and rejected if it carries a URL
// scheme, whitespace, control characters, or template delimiters.
func ValidateCIComponentSource(source string) error {
	if source == "" {
		return nil
	}

	s := norm.NFC.String(source)

	const field = "CIComponentSource"

	if len(s) > maxCIComponentSourceLen {
		return rejectf(field,
			fmt.Sprintf("component source must be at most %d bytes", maxCIComponentSourceLen),
			s)
	}

	if err := rejectControlChars(s, field, nil); err != nil {
		return err
	}

	if strings.Contains(s, "{{") || strings.Contains(s, "}}") {
		return rejectf(field, "component source must not contain `{{` or `}}`", s)
	}

	for _, r := range s {
		if !isComponentSourceRune(r) {
			return rejectf(field,
				"component source must be a bare host/path (letters, digits, `.`, `-`, `_`, `/`)",
				s)
		}
	}

	return nil
}

// componentSourcePunct is the set of non-alphanumeric ASCII runes permitted in
// a CI component source (a bare host/path).
const componentSourcePunct = "._-/"

// isComponentSourceRune reports whether r is allowed in a CI component source:
// ASCII letters, digits, and the path punctuation in componentSourcePunct.
func isComponentSourceRune(r rune) bool {
	if r > unicode.MaxASCII {
		return false
	}

	return isASCIIAlphanumeric(r) || strings.ContainsRune(componentSourcePunct, r)
}

// isASCIIAlphanumeric reports whether r is an ASCII letter or digit.
func isASCIIAlphanumeric(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// validateHashPaths requires every hashes key to be a clean path inside the
// folder it is recorded for, since each one names a file gtb reads or removes.
func validateHashPaths(m *Manifest) error {
	if err := validateHashKeys("hashes", m.Hashes); err != nil {
		return err
	}

	for i := range m.Properties.Templates {
		if err := validateHashKeys("properties.templates.hashes", m.Properties.Templates[i].Hashes); err != nil {
			return err
		}
	}

	return validateCommandHashPaths(m.Commands)
}

func validateCommandHashPaths(cmds []ManifestCommand) error {
	for i := range cmds {
		if err := validateHashKeys("commands.hashes", cmds[i].Hashes); err != nil {
			return err
		}

		if err := validateCommandHashPaths(cmds[i].Commands); err != nil {
			return err
		}
	}

	return nil
}

func validateHashKeys(field string, hashes map[string]string) error {
	for _, key := range slices.Sorted(maps.Keys(hashes)) {
		if cleaned, err := cleanRelativeOutputPath(key); err != nil || cleaned != filepath.ToSlash(key) {
			return rejectf(field, "every key must be a relative path inside the project, with no `.` or `..` segment", key)
		}
	}

	return nil
}

// rejectf constructs an ErrInvalidInput-wrapped error whose hint
// identifies the failing field, the rule, and the offending input
// (truncated) so the user sees actionable context without unbounded
// log amplification.
func rejectf(field, rule, input string) error {
	hint := fmt.Sprintf("%s: %s", field, rule)
	if input != "" {
		hint += fmt.Sprintf(" (got %q)", truncateInput(input, truncatedInputLen))
	}

	return errors.WithHint(ErrInvalidInput, hint)
}

func truncateInput(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}

	rs := []rune(s)

	return string(rs[:n]) + "…"
}

// rejectControlChars returns nil if s contains no ASCII control
// characters (0x00–0x1F, 0x7F) other than those in `allow`, or a
// typed error naming the field and the offending code point.
func rejectControlChars(s, field string, allow []rune) error {
	allowed := make(map[rune]bool, len(allow))
	for _, r := range allow {
		allowed[r] = true
	}

	for _, r := range s {
		if unicode.IsControl(r) && !allowed[r] {
			return rejectf(field,
				fmt.Sprintf("must not contain control character U+%04X", r),
				s)
		}
	}

	return nil
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}

	return true
}

// splitHostPort parses host[:port] without going through net.SplitHostPort,
// which errors on bare hostnames. Returns hostname, port, and a flag
// indicating whether a port was present.
func splitHostPort(h string) (host, port string, hasPort bool) {
	i := strings.LastIndex(h, ":")
	// Ignore any `:` inside bracketed IPv6 — not supported in our
	// inputs, but we guard rather than mis-split.
	if i < 0 || strings.Contains(h, "[") {
		return h, "", false
	}

	return h[:i], h[i+1:], true
}

// ValidateManifest runs every user-influenced field of a loaded
// [Manifest] through the validators above. Used by regenerate and
// manifest-update paths so a tampered manifest fails fast before
// driving file writes.
//
// Only [Manifest.Properties.Name] is unconditionally required — a
// manifest missing the tool name is structurally broken. Other
// fields are optional in the YAML schema and are validated only when
// populated; empty fields short-circuit to nil, matching the
// forgiving behaviour of the fine-grained validators above.
// ManifestWarnings are the things a manifest is allowed to say that an author
// should still hear about: none of them stops a generate. Each is a setup that
// is legitimate somewhere and a mistake elsewhere, such as a telemetry
// endpoint over plain HTTP, or a forge goreleaser cannot release to.
func ManifestWarnings(m *Manifest) []string {
	var out []string

	// Keys are manifest paths under properties, not the tool's config keys.
	for key, endpoint := range map[string]string{
		"properties.telemetry.endpoint":      m.Properties.Telemetry.Endpoint,
		"properties.telemetry.otel_endpoint": m.Properties.Telemetry.OTelEndpoint,
	} {
		if u, err := url.Parse(endpoint); err == nil && u.Scheme == "http" {
			out = append(out, key+" uses plain HTTP ("+endpoint+"): usage events travel unencrypted; use https unless the collector is on a private network")
		}
	}

	if rs := m.ReleaseSource; rs.Type != "" && rs.Type != props.ReleaseSourceStatic && !forgeCanRelease(rs.Type) {
		out = append(out, "release_source.type is "+strconv.Quote(rs.Type)+": goreleaser cannot publish a release there, so the release config disables it; set release_source.type to static with release_source.static.base_url")
	}

	if rs := m.ReleaseSource; rs.Static.BaseURL != "" && rs.Type != props.ReleaseSourceStatic {
		out = append(out, "release_source.static.base_url is set but release_source.type is "+strconv.Quote(rs.Type)+": the location is read only on the static channel")
	}

	sort.Strings(out)

	return out
}

func ValidateManifest(m *Manifest) error {
	if m == nil {
		return rejectf("Manifest", "manifest must not be nil", "")
	}

	if err := validateManifestProperties(&m.Properties); err != nil {
		return err
	}

	if err := validateManifestSigning(&m.Properties.Signing); err != nil {
		return err
	}

	if err := ValidateForgeBackend(string(m.ReleaseSource.Backend)); err != nil {
		return err
	}

	if err := validateBackendAgreesWithType(m.ReleaseSource); err != nil {
		return err
	}

	if err := validateManifestGoModule(m); err != nil {
		return err
	}

	if err := validateManifestCommandTree(m); err != nil {
		return err
	}

	if err := validateManifestTemplates(m.Properties.Templates); err != nil {
		return err
	}

	if err := validateManifestExternalCommands(m.Properties.ExternalCommands); err != nil {
		return err
	}

	return validateManifestRelease(m)
}

func validateManifestGoModule(m *Manifest) error {
	if err := ValidateModulePath(m.Properties.ModulePath); err != nil {
		return err
	}

	return ValidateGoVersion(m.Version.Go)
}

// validateManifestRelease checks the release source and the Homebrew tap that
// publishes from it (spec 0212 D2, D4).
func validateManifestRelease(m *Manifest) error {
	if err := validateManifestReleaseSource(&m.ReleaseSource); err != nil {
		return err
	}

	rs := m.ReleaseSource

	return ValidateHomebrewTap(m.Properties.Homebrew.Tap, props.FeatureID(ciForge(rs.Backend, rs.Type)),
		rs.Private, rs.Type == props.ReleaseSourceStatic)
}

func validateManifestCommandTree(m *Manifest) error {
	if err := validateManifestCommands(m.Commands); err != nil {
		return err
	}

	return CheckFlagsHooks(m)
}

// validateManifestCommands walks the manifest command tree and validates
// every command's name, descriptions, and flags, so a tampered manifest
// cannot drive the filepath.Join / RemoveAll sinks, the generated-Go
// default_is_code sink, or the boilerplate docs builder through the
// regenerate path.
func validateManifestCommands(cmds []ManifestCommand) error {
	for i := range cmds {
		if err := validateManifestCommand(&cmds[i]); err != nil {
			return err
		}

		if err := validateManifestCommands(cmds[i].Commands); err != nil {
			return err
		}
	}

	return nil
}

// validateManifestCommand validates a single command record: name,
// descriptions (rendered into generated docs), and every flag.
func validateManifestCommand(c *ManifestCommand) error {
	if err := ValidateCommandName(c.Name); err != nil {
		return err
	}

	if err := ValidateDescription(string(c.Description)); err != nil {
		return err
	}

	if err := ValidateLongDescription(string(c.LongDescription)); err != nil {
		return err
	}

	if err := ValidateArgs(c.Args); err != nil {
		return err
	}

	if err := ValidateArgNames(c.ArgNames, c.Args); err != nil {
		return err
	}

	if c.MCPHints != nil {
		if err := ValidateMCPTitle(c.MCPHints.Title); err != nil {
			return err
		}
	}

	for i := range c.Flags {
		if err := validateManifestFlag(&c.Flags[i]); err != nil {
			return err
		}
	}

	return nil
}

// validateManifestFlag applies the CLI add-flag validators to a manifest
// flag record, plus the code-default gate: `default_is_code: true` emits
// the default verbatim as Go source (jen.Id), so it must be a plain
// identifier/selector.
func validateManifestFlag(f *ManifestFlag) error {
	if err := ValidateFlagName(f.Name); err != nil {
		return err
	}

	if err := ValidateFlagType(f.Type); err != nil {
		return err
	}

	if err := ValidateFlagShorthand(f.Shorthand); err != nil {
		return err
	}

	if err := ValidateDescription(string(f.Description)); err != nil {
		return err
	}

	if f.DefaultIsCode {
		return ValidateFlagDefaultCode(f.Default)
	}

	return nil
}

// validateManifestSigning validates every ManifestSigning field that is
// rendered into the CI-executed .goreleaser.yaml signs block or the
// `// gtb:signing` annotation of the generated provenance file.
func validateManifestSigning(s *ManifestSigning) error {
	if err := ValidateSigningBackend(s.Backend); err != nil {
		return err
	}

	if err := ValidateSigningKMSRegion(s.KMSRegion); err != nil {
		return err
	}

	if err := ValidateSigningKeyID(s.KeyID); err != nil {
		return err
	}

	if err := ValidateSigningExternalKeyEmail(s.ExternalKeyEmail); err != nil {
		return err
	}

	if err := ValidateSigningKeySource(s.KeySource); err != nil {
		return err
	}

	if err := ValidateSigningPublicKey(s.PublicKey); err != nil {
		return err
	}

	return validateOverlap(*s)
}

// validateManifestProperties groups the Properties-level validations
// so ValidateManifest stays under the cyclomatic-complexity budget.
func validateManifestProperties(p *ManifestProperties) error {
	if err := ValidateName(p.Name); err != nil {
		return err
	}

	if err := ValidateDescription(string(p.Description)); err != nil {
		return err
	}

	if err := ValidateEnvPrefix(p.EnvPrefix); err != nil {
		return err
	}

	if err := ValidateUpdatePolicy(p.UpdatePolicy); err != nil {
		return err
	}

	if err := validateFeatureOptionsAndMCP(p); err != nil {
		return err
	}

	if err := ValidateUpdateCheckInterval(p.UpdateCheckInterval); err != nil {
		return err
	}

	if err := validateManifestConfig(p); err != nil {
		return err
	}

	if err := validateManifestHelp(&p.Help); err != nil {
		return err
	}

	if err := validateManifestChat(p.Chat, p.Features); err != nil {
		return err
	}

	return validateManifestEndpoints(p)
}

// validateFeatureOptionsAndMCP checks the features' stored options and the
// withheld MCP paths.
func validateFeatureOptionsAndMCP(p *ManifestProperties) error {
	if err := validateFeatureOptions(p.Features); err != nil {
		return err
	}

	if err := validateMCPWithholdPaths(p.MCP.Withhold); err != nil {
		return err
	}

	return validateMCPWithholdPaths(p.MCP.Enable)
}

// validateManifestEndpoints validates the outbound endpoints a manifest may
// name, keeping validateManifestProperties under the complexity budget.
func validateManifestEndpoints(p *ManifestProperties) error {
	if err := ValidateTelemetryEndpoint(p.Telemetry.Endpoint); err != nil {
		return err
	}

	if err := ValidateTelemetryEndpoint(p.Telemetry.OTelEndpoint); err != nil {
		return err
	}

	return ValidateCIComponentSource(p.CI.ComponentSource)
}

// validateManifestChat refuses a provider no module registers, the same rule
// generation applies; an absent or empty list is allowed here (see
// ManifestChat), so it is not ValidateChatProviders.
func validateManifestChat(c ManifestChat, features []ManifestFeature) error {
	known := KnownChatProviders()

	for _, p := range c.Providers {
		if !slices.Contains(known, p) {
			return errors.Wrapf(ErrUnknownChatProvider, "%q (known: %s)", p, strings.Join(known, ", "))
		}
	}

	// A manifest with several providers and no default is not refused here:
	// regenerate warns and emits no author default (spec 0196 D3), because an
	// older project must keep working. The flag path is stricter.
	if c.Default.IsZero() {
		return nil
	}

	return ValidateChatDefault(c.Default, c.Providers, features)
}

// validateManifestHelp validates the Slack/Teams help-channel fields,
// keeping validateManifestProperties under the cyclomatic-complexity budget.
func validateManifestHelp(h *ManifestHelp) error {
	if err := ValidateHelpType(h.Type); err != nil {
		return err
	}

	if err := ValidateSlackChannel(h.SlackChannel); err != nil {
		return err
	}

	if err := ValidateSlackTeam(h.SlackTeam); err != nil {
		return err
	}

	if err := ValidateTeamsChannel(h.TeamsChannel); err != nil {
		return err
	}

	return ValidateTeamsTeam(h.TeamsTeam)
}

// validateManifestReleaseSource validates Type, Host, Owner, and Repo when
// populated; absent fields are permitted in the YAML schema. Owner and
// Repo are joined into `{{ .Repo }}` / `{{ .ModulePath }}` and rendered
// raw into CI-executed files, so both are gated here.
// validateBackendAgreesWithType: the backend implies the forge (spec 0195),
// so a release type that names a forge must be the backend, or the tool
// links one adapter and releases from another (F21). A type that names no
// forge (direct) constrains nothing.
func validateBackendAgreesWithType(rs ManifestReleaseSource) error {
	byType := forgeBackendNamed(rs.Type)
	if byType == "" || rs.Backend == "" || byType == rs.Backend {
		return nil
	}

	return errors.Wrapf(ErrBackendContradictsType, "backend %q, type %q", rs.Backend, rs.Type)
}

// ownerForge is the forge whose owner syntax rs.Owner follows: the backend
// the project is hosted on, or the type when it names a forge. A type that
// names a channel (static) says nothing about the owner (#143).
func ownerForge(rs ManifestReleaseSource) props.FeatureID {
	if rs.Backend != "" {
		return rs.Backend
	}

	return forgeBackendNamed(rs.Type)
}

func validateManifestReleaseSource(rs *ManifestReleaseSource) error {
	if err := ValidateReleaseSourceType(rs.Type); err != nil {
		return err
	}

	if rs.Host != "" {
		if err := ValidateHost(rs.Host); err != nil {
			return err
		}
	}

	if rs.Owner != "" {
		if err := ValidateOrg(rs.Owner, string(ownerForge(*rs))); err != nil {
			return err
		}
	}

	if rs.Repo != "" {
		if err := ValidateRepoName(rs.Repo); err != nil {
			return err
		}
	}

	return validateManifestStaticSource(rs)
}

// validateManifestStaticSource: the static channel needs its base URL, and
// a base URL that is present is a valid one whatever the channel (spec 0203
// D1). A base URL beside another channel is ignored with a warning rather
// than refused, so `set` can record the location before switching the type.
func validateManifestStaticSource(rs *ManifestReleaseSource) error {
	if rs.Type == props.ReleaseSourceStatic && rs.Static.BaseURL == "" {
		return rejectf("ReleaseBaseURL", "release_source.type static needs release_source.static.base_url (set the URL first, then the type)", "")
	}

	if rs.Static.BaseURL != "" {
		return ValidateReleaseBaseURL(rs.Static.BaseURL)
	}

	return nil
}
