//go:build unix || windows

package pluginhost

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"
)

var (
	errRefusedForNow  = errors.New("refused for now")
	errRefusedForGood = errors.New("refused for good")
)

func refusedForNow(err error) bool { return errors.Is(err, errRefusedForNow) }

func TestRetryRemoval_WaitsOutARefusalThatClears(t *testing.T) {
	t.Parallel()

	calls := 0

	err := retryRemoval(func() error {
		calls++
		if calls < 3 {
			return errRefusedForNow
		}

		return nil
	}, refusedForNow, time.Second)

	require.NoError(t, err)
	assert.Equal(t, 3, calls)
}

func TestRetryRemoval_StopsAtTheLimit(t *testing.T) {
	t.Parallel()

	err := retryRemoval(func() error { return errRefusedForNow }, refusedForNow, 50*time.Millisecond)
	require.ErrorIs(t, err, errRefusedForNow)
}

func TestRetryRemoval_DoesNotRetryAFailureThatWillNotClear(t *testing.T) {
	t.Parallel()

	calls := 0

	err := retryRemoval(func() error {
		calls++

		return errRefusedForGood
	}, refusedForNow, time.Second)

	require.ErrorIs(t, err, errRefusedForGood)
	assert.Equal(t, 1, calls)
}
