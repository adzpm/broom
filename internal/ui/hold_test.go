package ui

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// StopAndWait stops what held work would do next and waits for the
// work in hand to be released.
func TestStopAndWaitWaitsForHeldWork(t *testing.T) {
	var (
		stopped  atomic.Bool
		finished atomic.Bool
	)

	release := Hold(func() { stopped.Store(true) })

	go func() {
		time.Sleep(50 * time.Millisecond)
		finished.Store(true)
		release()
		release() // harmless
	}()

	StopAndWait()

	assert.True(t, stopped.Load(), "what comes after is stopped")
	assert.True(t, finished.Load(), "the work in hand ended first")

	StopAndWait() // nothing held: returns at once
}
