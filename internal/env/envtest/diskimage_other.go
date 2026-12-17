//go:build !darwin

package envtest

import "testing"

// DetachImage takes off the disk image mounted at mount: disk images
// are attached on macOS only, so elsewhere nothing is mounted.
func DetachImage(tb testing.TB, _ string) {
	tb.Helper()
}
