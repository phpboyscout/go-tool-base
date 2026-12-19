package props

import (
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestForceQuit_RunsWhatIsRegistered(t *testing.T) {
	t.Parallel()

	var f ForceQuit

	var a, b atomic.Int32

	f.Add(func() { a.Add(1) })
	removeB := f.Add(func() { b.Add(1) })

	f.Run()
	removeB()
	f.Run()

	assert.Equal(t, int32(2), a.Load())
	assert.Equal(t, int32(1), b.Load(), "a removed hook does not run")
}

func TestForceQuit_NilDoesNothing(t *testing.T) {
	t.Parallel()

	var f *ForceQuit

	f.Add(func() { t.Error("a nil ForceQuit ran a hook") })()
	f.Run()
}

func TestApplyDefaults_GivesAForceQuit(t *testing.T) {
	t.Parallel()

	p := &Props{}
	p.ApplyDefaults()

	assert.NotNil(t, p.ForceQuit)
}
