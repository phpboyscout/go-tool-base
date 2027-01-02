package templates

import (
	"strconv"
	"strings"
)

// commandUse builds the Use string cobra renders as the command's usage line.
//
// Cobra takes a command's Name() from the FIRST WORD of Use, so anything after
// the name is usage text and nothing else is affected by it.
func commandUse(data CommandData) string {
	// A pure group wires setup.GroupRunE, which answers any positional argument
	// with "unknown command" (spec 0190). Advertising arguments it will refuse
	// would be the same dishonesty this function exists to fix, one level up.
	if data.PureGroup {
		return data.Name
	}

	return data.Name + usageArgs(data.Args, data.ArgNames)
}

// usageArgs renders the positional arguments a command accepts, derived from the
// cobra validator it was generated with.
//
// The validator says how many arguments a command takes, never what they mean,
// so a slot is a generic placeholder unless the command's arg_names label it
// (spec 0229). <required> and [optional] follow the man page convention.
func usageArgs(args string, names []string) string {
	words := UsageWords(args, names)
	if len(words) == 0 {
		return ""
	}

	return " " + strings.Join(words, " ")
}

// UsageWords returns the usage line's word for each slot of a validator,
// labelled from the first by names.
func UsageWords(args string, names []string) []string {
	v, ok := ParseArgsValidator(args)
	if !ok {
		return nil
	}

	fixed, tail := v.Slots()
	words := make([]string, 0, fixed+1)

	for i := range fixed {
		label := v.placeholder(i)
		if i < len(names) {
			label = names[i]
		}

		if i < v.required() {
			words = append(words, "<"+label+">")
		} else {
			words = append(words, "["+label+"]")
		}
	}

	if !tail {
		return words
	}

	label := "more"
	if fixed == 0 {
		label = "args"
	}

	if len(names) > fixed {
		label = names[fixed]
	}

	return append(words, "["+label+"...]")
}

// placeholder is the generic word for slot i, numbered unless it is the only
// one of its kind.
func (v ArgsValidator) placeholder(i int) string {
	alone := v.Counts[0] == 1
	if v.Name == argsRange {
		alone = alone && i == 0
	}

	if alone {
		return "arg"
	}

	return "arg" + strconv.Itoa(i+1)
}
