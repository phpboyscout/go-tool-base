package generator

import (
	"fmt"
	"os"
	"testing"
)

// TestMain fails the package when a generator tried to write round the gate,
// because a caller may only log the error (spec 0234 D11).
func TestMain(m *testing.M) {
	code := m.Run()

	if attempts := refusedWrites.all(); len(attempts) > 0 {
		fmt.Fprintf(os.Stderr, "FAIL: writes that did not go through projectFiles: %q\n", attempts)

		code = 1
	}

	os.Exit(code)
}
