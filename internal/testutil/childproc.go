package testutil

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

const childEnv = "GTB_TEST_CHILD"

// InChild runs fn in a process of its own, for a test that writes to
// process-wide state such as features.Default(). It returns what the child
// printed and its exit code, which is 0 when fn returns. Put the test in a
// *_childproc_test.go file, the only kind repopolicy lets write there.
func InChild(t *testing.T, fn func()) (string, int) {
	t.Helper()

	if os.Getenv(childEnv) == t.Name() {
		fn()
		os.Exit(0)
	}

	parts := strings.Split(t.Name(), "/")
	for i, p := range parts {
		parts[i] = "^" + regexp.QuoteMeta(p) + "$"
	}

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run="+strings.Join(parts, "/")) //nolint:gosec // G204: this test binary, run again
	cmd.Env = append(os.Environ(), childEnv+"="+t.Name())

	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		t.Fatalf("starting the child: %v", err)
	}

	return string(out), cmd.ProcessState.ExitCode()
}
