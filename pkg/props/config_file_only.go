package props

import (
	"os"
	"slices"
	"strings"
	"unicode"

	"gitlab.com/phpboyscout/go/errors"
)

// ErrConfigFileOnly is a file-only pattern that could never match a key.
var ErrConfigFileOnly = errors.NewSentinel("gtb.props.config_file_only", "file-only config pattern")

// ErrConfigNotFromProject is a not-from-project pattern that could never
// match a key, or a write of a key a project file may never set (spec 0231).
var ErrConfigNotFromProject = errors.NewSentinel("gtb.props.config_not_from_project", "not-from-project config key")

// validateKeyLists refuses a malformed FileOnly or NotFromProject pattern.
func validateKeyLists(spec ConfigSpec) error {
	if err := validateKeyPatterns(spec.FileOnly, ErrConfigFileOnly, "file-only"); err != nil {
		return err
	}

	return validateKeyPatterns(spec.NotFromProject, ErrConfigNotFromProject, "not-from-project")
}

// validateKeyPatterns refuses a pattern go/config would match literally or
// never: an empty segment, whitespace, a "*" inside a segment, or anything
// after "**". go/config exposes no pattern validator, so the rules are
// restated here.
func validateKeyPatterns(patterns []string, sentinel error, kind string) error {
	for _, pattern := range patterns {
		segs := strings.Split(pattern, ".")

		for i, seg := range segs {
			if !validFileOnlySegment(seg, i == len(segs)-1) {
				return errors.WithHint(errors.Wrapf(sentinel, "%q", pattern),
					"a "+kind+" pattern is dotted key segments without spaces, where * is a whole segment and a final ** is everything below")
			}
		}
	}

	return nil
}

func validFileOnlySegment(seg string, last bool) bool {
	switch {
	case seg == "*":
		return true
	case seg == "**":
		return last
	case seg == "", strings.Contains(seg, "*"):
		return false
	default:
		return !strings.ContainsFunc(seg, unicode.IsSpace)
	}
}

// EnvDenials are the patterns the environment layer denies: each FileOnly
// pattern, and every section above it as an exact path, so a variable cannot
// replace the section wholesale (spec 0214 D2).
func (s ConfigSpec) EnvDenials() []string {
	var out []string

	for _, pattern := range s.FileOnly {
		segs := strings.Split(pattern, ".")

		for i := 1; i <= len(segs); i++ {
			if denial := strings.Join(segs[:i], "."); !slices.Contains(out, denial) {
				out = append(out, denial)
			}
		}
	}

	return out
}

// IsFileOnly reports whether a FileOnly pattern covers key.
func (s ConfigSpec) IsFileOnly(key string) bool {
	return slices.ContainsFunc(s.FileOnly, func(pattern string) bool {
		return fileOnlyPatternMatches(pattern, key)
	})
}

// IsNotFromProject reports whether a NotFromProject pattern covers key or a
// section above it, in any case, whatever the tool's key mode (spec 0231 D1).
// A key below a covered one is covered, so accounts.* covers
// accounts.github.token as a load drops the whole of accounts.github.
func (s ConfigSpec) IsNotFromProject(key string) bool {
	segs := strings.Split(key, ".")

	return slices.ContainsFunc(s.NotFromProject, func(pattern string) bool {
		for i := 1; i <= len(segs); i++ {
			if fileOnlyPatternMatches(pattern, strings.Join(segs[:i], ".")) {
				return true
			}
		}

		return false
	})
}

// IsAboveNotFromProject reports whether key is a section above a
// NotFromProject pattern, where a value other than a map would replace the
// covered keys wholesale (spec 0231 D2).
func (s ConfigSpec) IsAboveNotFromProject(key string) bool {
	return slices.ContainsFunc(s.NotFromProject, func(pattern string) bool {
		return patternBelow(pattern, key)
	})
}

// DeniesFromProject reports whether a project-local file may not hold key with
// this value: a covered key, or a value other than a map at a section above
// one, which would replace the covered keys wholesale (spec 0231 D2).
func (s ConfigSpec) DeniesFromProject(key string, value any) bool {
	return s.IsNotFromProject(key) || (s.IsAboveNotFromProject(key) && !isMapValue(value))
}

func isMapValue(v any) bool {
	switch v.(type) {
	case map[string]any, map[any]any:
		return true
	default:
		return false
	}
}

func patternBelow(pattern, key string) bool {
	parts, segs := strings.Split(pattern, "."), strings.Split(key, ".")
	if len(segs) >= len(parts) {
		return false
	}

	for i, seg := range segs {
		if parts[i] == "**" || (parts[i] != "*" && !strings.EqualFold(parts[i], seg)) {
			return false
		}
	}

	return true
}

// LookupByNameEnv reads a variable the framework reads by name, outside the
// store, as os.LookupEnv does, unless key, the config key it stands for, is
// file-only (spec 0214 D11).
func (p *Props) LookupByNameEnv(name, key string) (string, bool) {
	if p != nil && p.Tool.Config.IsFileOnly(key) {
		return "", false
	}

	return os.LookupEnv(name)
}

// fileOnlyPatternMatches restates go/config's unexported matchPattern, which a
// read outside the store cannot reach: * is one segment, a final ** is one or
// more. Segments compare without case, as a folded store does. go/config#36
// asks for the rule to be exported.
func fileOnlyPatternMatches(pattern, key string) bool {
	parts, segs := strings.Split(pattern, "."), strings.Split(key, ".")

	for i, part := range parts {
		if part == "**" {
			return len(segs) > i
		}

		if i >= len(segs) || (part != "*" && !strings.EqualFold(part, segs[i])) {
			return false
		}
	}

	return len(parts) == len(segs)
}
