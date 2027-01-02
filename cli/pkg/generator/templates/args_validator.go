package templates

import (
	"regexp"
	"strconv"
	"strings"
)

// ArgsValidatorForms names the accepted validators, for an error or a hint.
const ArgsValidatorForms = "NoArgs, ArbitraryArgs, OnlyValidArgs, ExactArgs(n), MinimumNArgs(n), MaximumNArgs(n) or RangeArgs(min, max)"

const (
	argsNone      = "NoArgs"
	argsArbitrary = "ArbitraryArgs"
	argsOnlyValid = "OnlyValidArgs"
	argsExact     = "ExactArgs"
	argsMinimum   = "MinimumNArgs"
	argsMaximum   = "MaximumNArgs"
	argsRange     = "RangeArgs"
)

// argsCount is limited to three digits, which also bounds the usage line: it has
// a slot per argument.
const argsCount = ` *([0-9]{1,3}) *`

var argsValidatorRe = regexp.MustCompile(`^(?:` +
	`(` + argsNone + `|` + argsArbitrary + `|` + argsOnlyValid + `)|` +
	`(` + argsExact + `|` + argsMinimum + `|` + argsMaximum + `)\(` + argsCount + `\)|` +
	`(` + argsRange + `)\(` + argsCount + `,` + argsCount + `\)` +
	`)$`)

// ArgsValidator is one of cobra's positional-argument validators and its numbers.
type ArgsValidator struct {
	Name   string
	Counts []int
}

// ParseArgsValidator reads a validator such as "ExactArgs(1)", and reports
// whether it is one of the forms ArgsValidatorForms lists.
func ParseArgsValidator(args string) (ArgsValidator, bool) {
	match := argsValidatorRe.FindStringSubmatch(strings.TrimSpace(args))
	if match == nil {
		return ArgsValidator{}, false
	}

	var v ArgsValidator

	for _, group := range match[1:] {
		if n, err := strconv.Atoi(group); err == nil {
			v.Counts = append(v.Counts, n)
		} else if group != "" {
			v.Name = group
		}
	}

	if v.Name == argsRange && v.Counts[0] > v.Counts[1] {
		return ArgsValidator{}, false
	}

	return v, true
}

// Slots returns how many numbered positional arguments the validator has room
// for, and whether any number may follow them. A validator about values rather
// than count has neither.
func (v ArgsValidator) Slots() (fixed int, tail bool) {
	switch v.Name {
	case argsArbitrary:
		return 0, true
	case argsExact, argsMaximum:
		return v.Counts[0], false
	case argsMinimum:
		return v.Counts[0], true
	case argsRange:
		return v.Counts[1], false
	default:
		return 0, false
	}
}

func (v ArgsValidator) required() int {
	if v.Name == argsMaximum || len(v.Counts) == 0 {
		return 0
	}

	return v.Counts[0]
}
