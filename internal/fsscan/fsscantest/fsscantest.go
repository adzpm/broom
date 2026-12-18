// Package fsscantest helps tests stand in for what they cannot make:
// folders of another user, which take root to make.
package fsscantest

import (
	"testing"

	"github.com/adzpm/broom/internal/fsscan"
)

// AsAnotherUser makes every folder count as another user's for the
// rest of the test, as a folder of root's that a command run with sudo
// made does. The engine still removes them: only the scan is fooled.
// A test that calls it must not run in parallel.
func AsAnotherUser(tb testing.TB) {
	tb.Helper()
	tb.Cleanup(fsscan.Stranger())
}
