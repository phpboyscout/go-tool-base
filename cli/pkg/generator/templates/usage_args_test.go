package templates

import "testing"

// A generated command that takes positional arguments has to SAY so. Cobra builds
// its usage line from Use, and the generator emitted the bare command name — so
// `Args: cobra.ExactArgs(1)` enforced an argument that `--help` never mentioned:
//
//	Usage:
//	  keryx probeargs [flags]
//
// A user found out by running it and being rejected, and the same omission
// reached --help-derived documentation and the MCP tool surface. Issue #25.
func TestUsageArgs(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		args string
		want string
	}{
		// The common cases, and the shape a reader already knows from man pages:
		// angle brackets are required, square brackets optional.
		"one required":   {"ExactArgs(1)", " <arg>"},
		"two required":   {"ExactArgs(2)", " <arg1> <arg2>"},
		"three required": {"ExactArgs(3)", " <arg1> <arg2> <arg3>"},
		"at least one":   {"MinimumNArgs(1)", " <arg> [more...]"},
		"at least two":   {"MinimumNArgs(2)", " <arg1> <arg2> [more...]"},
		"any number":     {"ArbitraryArgs", " [args...]"},
		"at least none":  {"MinimumNArgs(0)", " [args...]"},
		"up to two":      {"MaximumNArgs(2)", " [arg1] [arg2]"},
		"one or two":     {"RangeArgs(1, 2)", " <arg> [arg2]"},
		"one to three":   {"RangeArgs(1, 3)", " <arg> [arg2] [arg3]"},

		// Nothing to say.
		"none":  {"NoArgs", ""},
		"unset": {"", ""},

		// A validator about which values are allowed, not how many. Guessing a
		// count here would state something untrue.
		"only valid args": {"OnlyValidArgs", ""},
		"unrecognised":    {"SomethingElse(2)", ""},
		"malformed":       {"ExactArgs(", ""},
		"non-numeric":     {"ExactArgs(n)", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := usageArgs(tc.args, nil); got != tc.want {
				t.Errorf("usageArgs(%q) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}

// The placeholder is appended to the command name, because cobra takes the
// command's Name() from the first word of Use — so anything after it is usage
// text and nothing else breaks.
func TestUsageArgsAppendsAfterTheName(t *testing.T) {
	t.Parallel()

	data := CommandData{Name: "probeargs", Args: "ExactArgs(1)"}

	if got := commandUse(data); got != "probeargs <arg>" {
		t.Errorf("commandUse = %q, want %q", got, "probeargs <arg>")
	}

	bare := CommandData{Name: "probeargs"}
	if got := commandUse(bare); got != "probeargs" {
		t.Errorf("a command with no args must keep a bare Use, got %q", got)
	}
}

// A pure group's RunE is setup.GroupRunE, which answers any positional argument
// with "unknown command". Advertising arguments in its usage line would promise
// something the command refuses — the exact dishonesty both this change and spec
// 0190 exist to remove.
func TestUsageArgsAreNotAdvertisedByAPureGroup(t *testing.T) {
	t.Parallel()

	group := CommandData{Name: "voice", Args: "ExactArgs(1)", PureGroup: true}

	if got := commandUse(group); got != "voice" {
		t.Errorf("a pure group must not advertise arguments it will reject, got %q", got)
	}

	working := CommandData{Name: "voice", Args: "ExactArgs(1)"}
	if got := commandUse(working); got != "voice <arg>" {
		t.Errorf("a command that does its own work still states them, got %q", got)
	}
}

func TestUsageArgs_Labels(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		args  string
		names []string
		want  string
	}{
		{"ExactArgs(2)", []string{"src", "dst"}, " <src> <dst>"},
		{"ExactArgs(2)", []string{"src"}, " <src> <arg2>"},
		{"MaximumNArgs(1)", []string{"key"}, " [key]"},
		{"RangeArgs(1, 3)", []string{"src", "dst"}, " <src> [dst] [arg3]"},
		{"ArbitraryArgs", []string{"file"}, " [file...]"},
		{"MinimumNArgs(0)", []string{"file"}, " [file...]"},
		{"MinimumNArgs(1)", []string{"file"}, " <file> [more...]"},
		{"MinimumNArgs(1)", []string{"src", "file"}, " <src> [file...]"},
		{"ExactArgs(0)", nil, ""},
		{"MaximumNArgs(0)", nil, ""},
		{"RangeArgs(0, 1)", nil, " [arg1]"},
		{"RangeArgs(2, 2)", nil, " <arg1> <arg2>"},
	} {
		if got := usageArgs(tc.args, tc.names); got != tc.want {
			t.Errorf("usageArgs(%q, %q) = %q, want %q", tc.args, tc.names, got, tc.want)
		}
	}

	group := CommandData{Name: "keys", Args: "ExactArgs(1)", ArgNames: []string{"key"}, PureGroup: true}
	if got := commandUse(group); got != "keys" {
		t.Errorf("a pure group renders no arguments, got %q", got)
	}
}

func TestArgsValidator_Slots(t *testing.T) {
	t.Parallel()

	for args, want := range map[string]struct {
		fixed int
		tail  bool
	}{
		"NoArgs":          {0, false},
		"ArbitraryArgs":   {0, true},
		"OnlyValidArgs":   {0, false},
		"ExactArgs(2)":    {2, false},
		"MinimumNArgs(2)": {2, true},
		"MaximumNArgs(2)": {2, false},
		"RangeArgs(1, 3)": {3, false},
	} {
		v, ok := ParseArgsValidator(args)
		if !ok {
			t.Fatalf("%s should parse", args)
		}

		if fixed, tail := v.Slots(); fixed != want.fixed || tail != want.tail {
			t.Errorf("%s: Slots() = %d, %t, want %d, %t", args, fixed, tail, want.fixed, want.tail)
		}
	}
}
