package config

import (
	"fmt"
	"regexp"
	"strings"

	"gitlab.com/phpboyscout/go/redact"

	"gitlab.com/phpboyscout/go-tool-base/internal/secretname"
)

var defaultValuePatterns = []*regexp.Regexp{
	regexp.MustCompile(`ghp_[A-Za-z0-9]{36}`),
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{82}`),
}

// Masker detects and masks sensitive configuration values using two independent
// strategies: key-name pattern matching and value content regular expressions.
// The zero value is not useful; construct with NewMasker.
type Masker struct {
	keyPatterns   []string
	literalKeys   map[string]struct{}
	valuePatterns []*regexp.Regexp
}

// MaskerOption configures a Masker.
type MaskerOption func(*Masker)

// WithKeyPattern registers an additional key-name substring (case-insensitive)
// that marks a key as sensitive. Extends the built-in list; does not replace it.
func WithKeyPattern(pattern string) MaskerOption {
	return func(m *Masker) {
		m.keyPatterns = append(m.keyPatterns, strings.ToLower(pattern))
	}
}

// WithLiteralKeys marks whole config keys (case-insensitive) as holding a
// secret regardless of their name. NewCmdConfig passes the credential
// registry's literal keys for the tool's enabled features, so GTB's own
// credentials are masked by declaration rather than by the shape of their name.
func WithLiteralKeys(keys ...string) MaskerOption {
	return func(m *Masker) {
		for _, k := range keys {
			if k != "" {
				m.literalKeys[strings.ToLower(k)] = struct{}{}
			}
		}
	}
}

// WithValuePattern registers an additional compiled regexp that, when matched
// against a value, marks it as sensitive regardless of the key name.
func WithValuePattern(re *regexp.Regexp) MaskerOption {
	return func(m *Masker) {
		m.valuePatterns = append(m.valuePatterns, re)
	}
}

// NewMasker constructs a Masker with built-in key patterns and value regexes,
// extended by any provided options. Built-in defaults are never mutated.
func NewMasker(opts ...MaskerOption) *Masker {
	m := &Masker{
		literalKeys:   map[string]struct{}{},
		valuePatterns: append([]*regexp.Regexp(nil), defaultValuePatterns...),
	}

	for _, opt := range opts {
		opt(m)
	}

	return m
}

// IsSensitive reports whether key names a declared literal or a secret, or
// whether value matches a known token shape or names a secret of its own. The
// value is checked whatever the key, so a token pasted into a pointer key is
// still masked.
func (m *Masker) IsSensitive(key, value string) bool {
	lowerKey := strings.ToLower(key)
	if _, ok := m.literalKeys[lowerKey]; ok || secretname.IsKey(key) {
		return true
	}

	leaf := lowerKey
	if i := strings.LastIndex(lowerKey, "."); i >= 0 {
		leaf = lowerKey[i+1:]
	}

	for _, pat := range m.keyPatterns {
		if strings.Contains(leaf, pat) {
			return true
		}
	}

	for _, re := range m.valuePatterns {
		if re.MatchString(value) {
			return true
		}
	}

	return namesSecret(value)
}

// namesSecret leaves out a part that redact hides by itself, so the rest of a
// URL stays readable.
func namesSecret(value string) bool { return secretname.InValue(redact.String(value)) }

// maskTailLen is the number of trailing characters kept visible when masking.
const maskTailLen = 4

// Mask returns the value with all but the last 4 characters replaced by
// asterisks. Returns a fully asterisked string if the value is 4 characters
// or fewer.
func (m *Masker) Mask(value string) string {
	if len(value) == 0 {
		return ""
	}

	if len(value) <= maskTailLen {
		return strings.Repeat("*", len(value))
	}

	return strings.Repeat("*", len(value)-maskTailLen) + value[len(value)-maskTailLen:]
}

// MaskIfSensitive applies Mask only when IsSensitive returns true for the
// given key/value pair; otherwise returns the value unchanged.
func (m *Masker) MaskIfSensitive(key, value string) string {
	if m.IsSensitive(key, value) {
		return m.Mask(value)
	}

	return value
}

// MaskTree returns value ready to print, with each leaf of a section or a list
// masked by its own full key. Any other leaf goes through [redact.String], so a
// credential inside a URL is hidden too. A sensitive key masks all it holds.
func (m *Masker) MaskTree(key string, value any) any {
	return m.maskTree(key, value, m.IsSensitive(key, ""))
}

func (m *Masker) maskTree(key string, value any, sensitive bool) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for name, child := range v {
			out[name] = m.maskTree(key+"."+name, child, sensitive)
		}

		return out
	case []any:
		return maskList(m, key, v, sensitive)
	case []string:
		return maskList(m, key, v, sensitive)
	}

	text := fmt.Sprintf("%v", value)
	if sensitive || m.IsSensitive(key, text) {
		return m.Mask(text)
	}

	return redact.String(text)
}

func maskList[T any](m *Masker, key string, list []T, sensitive bool) []any {
	sensitive = sensitive || m.IsSensitive(key, "")

	out := make([]any, len(list))
	for i, item := range list {
		out[i] = m.maskTree(key, item, sensitive)
	}

	return out
}
