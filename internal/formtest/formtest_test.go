package formtest_test

import (
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/formtest"
)

func readAll(t *testing.T, r io.Reader) []string {
	t.Helper()

	var chunks []string
	buf := make([]byte, 64)

	for {
		n, err := r.Read(buf)
		if n > 0 {
			chunks = append(chunks, string(buf[:n]))
		}

		if err == io.EOF {
			return chunks
		}

		require.NoError(t, err)
	}
}

// TestAnswers_OneLinePerRead pins what huh's accessible mode needs: each
// field's fresh buffered reader sees exactly one answer.
func TestAnswers_OneLinePerRead(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"2\n", "MY_VAR\n", "y\n"}, readAll(t, formtest.Answers("2", "MY_VAR", "y")))
}

// TestKeys_OneSequencePerRead pins what the key parser needs: a named
// sequence arrives whole, typed text arrives a rune at a time.
func TestKeys_OneSequencePerRead(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"\x1b[B", "\r", "h", "é", "\r"}, readAll(t, formtest.Keys(formtest.Down, formtest.Enter, "hé", formtest.Enter)))
	assert.Equal(t, []string{"\x1b[Z", "x"}, readAll(t, formtest.Keys(formtest.ShiftTab, "x")), "shift+tab is one sequence")
}

// TestTUI: an IO that runs a form headless on the key route.
func TestTUI(t *testing.T) {
	t.Parallel()

	in := formtest.Keys(formtest.Enter)
	io := formtest.TUI(in)

	assert.Same(t, in, io.In())
	assert.True(t, io.Interactive(), "the form must think a person is there")
	assert.False(t, io.Accessible(), "and take the TUI route")

	_, err := io.Out().Write([]byte("x"))
	require.NoError(t, err)
	_, err = io.Err().Write([]byte("x"))
	require.NoError(t, err)

	assert.Len(t, formtest.ProgramOptions(in), 5)
}

func TestTUIForms_HandsEachFormItsOwnScript(t *testing.T) {
	t.Parallel()

	io := formtest.TUIForms(formtest.Keys("a"), formtest.Keys("b"))

	assert.Equal(t, []string{"a"}, readAll(t, io.In()))
	assert.Equal(t, []string{"b"}, readAll(t, io.In()))
	assert.Empty(t, readAll(t, io.In()), "a form past the last script reads nothing")

	assert.True(t, io.Interactive())
	assert.False(t, io.Accessible())
}

func TestAccessibleTTY_IsInteractiveAndAccessible(t *testing.T) {
	t.Parallel()

	io := formtest.AccessibleTTY(formtest.Answers("y"))

	assert.True(t, io.Interactive())
	assert.True(t, io.Accessible())
	assert.Equal(t, []string{"y\n"}, readAll(t, io.In()))
	assert.NotNil(t, io.Out())
	assert.NotNil(t, io.Err())
}

// TestKeys_WaitsForAFocusMoveToSettle pins the fix for #269: the key after one
// that moves focus waits for huh's asynchronous move. Only a lower bound is
// asserted, because a sleep is never shorter than asked for, however loaded
// the runner is.
func TestKeys_WaitsForAFocusMoveToSettle(t *testing.T) {
	t.Parallel()

	for name, key := range map[string]string{"Enter": formtest.Enter, "Tab": formtest.Tab, "ShiftTab": formtest.ShiftTab} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			start := time.Now()
			readAll(t, formtest.Keys(key, "x"))
			assert.GreaterOrEqual(t, time.Since(start), 400*time.Millisecond, "the key after %s waits for the move", name)
		})
	}
}
