// Package secretname is the one list of names that mark a config value as a
// secret. Everything that masks a value or warns about one reads it.
package secretname

import (
	"regexp"
	"slices"
	"strings"
)

// secretWords mark a name that contains one, with any separators removed.
var secretWords = []string{"token", "password", "passwd", "pwd", "passphrase", "secret", "apikey"}

// secretEndings mark a name only at its end: private_key_path and
// access_key_id are not secrets.
var secretEndings = []string{"privatekey", "accesskey"}

// secretNames mark a name only as the whole of it: "key" inside a name would
// also catch key types, sources and ids.
var secretNames = []string{"key", "pass", "bearer", "credential", "credentials"}

// pointerNames hold where a secret is kept, never the secret.
var pointerNames = []string{"env", "keychain"}

var (
	separators = strings.NewReplacer("_", "", "-", "")

	tokenAmount = regexp.MustCompile(`^(max|min|num|total).*tokens$|tokens?(count|limit|budget)$`)

	// authWord is "auth" in any name but author and authority.
	authWord  = regexp.MustCompile(`auth(ori[sz]|[^o]|o[^r]|o?$)`)
	bearer    = regexp.MustCompile(`(?i)^\s*["']?bearer\s+[^\s"']`)
	namedPart = regexp.MustCompile(`([A-Za-z0-9_.-]+)["']?\s*[:=]`)
)

// IsKey reports whether a dotted config key names a secret, by its last
// segment or by a section that holds secrets, such as tokens.laptop.
func IsKey(key string) bool {
	segments := strings.Split(strings.ToLower(key), ".")
	last := len(segments) - 1

	if slices.Contains(pointerNames, segments[last]) {
		return false
	}

	leaf := separators.Replace(segments[last])

	return slices.Contains(secretNames, leaf) || authWord.MatchString(segments[last]) || hasSecretWord(leaf) ||
		slices.ContainsFunc(segments[:last], holdsSecrets)
}

// InValue reports whether a value carries a secret that its own text names: a
// bearer token, or a part such as "token: x" or "password=x". A part that is
// already masked does not count, so a caller can redact what it can first.
func InValue(value string) bool {
	if bearer.MatchString(value) {
		return true
	}

	for _, m := range namedPart.FindAllStringSubmatchIndex(value, -1) {
		if namesPart(value[m[2]:m[3]]) && isPlainValue(value[m[1]:]) {
			return true
		}
	}

	return false
}

func hasSecretWord(name string) bool {
	if tokenAmount.MatchString(name) {
		return false
	}

	return slices.ContainsFunc(secretWords, func(word string) bool { return strings.Contains(name, word) }) ||
		slices.ContainsFunc(secretEndings, func(end string) bool { return strings.HasSuffix(name, end) })
}

// holdsSecrets needs the word at the end of the section's name, so that a
// plugin or a source called token-tool keeps its settings readable.
func holdsSecrets(section string) bool {
	name := separators.Replace(section)
	singular := strings.TrimSuffix(name, "s")

	return hasSecretWord(name) &&
		slices.ContainsFunc(slices.Concat(secretWords, secretEndings), func(word string) bool { return strings.HasSuffix(singular, word) })
}

// namesPart is stricter than IsKey: free text holds "auth:" and "key:" in
// image tags and prose.
func namesPart(name string) bool {
	segments := strings.Split(strings.ToLower(name), ".")
	last := separators.Replace(segments[len(segments)-1])

	return last == "authorization" || hasSecretWord(last)
}

func isPlainValue(rest string) bool {
	rest = strings.TrimLeft(rest, " \t\"'")

	return rest != "" && !slices.ContainsFunc([]string{"}", "]", ",", "//", "{{", "***", "<redacted"}, func(prefix string) bool {
		return strings.HasPrefix(rest, prefix)
	})
}
