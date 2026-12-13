//go:build demo

package ui

import (
	"os"
	"strconv"
	"time"
)

// A build with the "demo" tag, for recordings of the sandbox only,
// waits BROOM_DEMO_PACE milliseconds at each finding of a scan and
// twice that at each entry of a clean, so that the progress can be
// seen: the sandbox is scanned in a blink otherwise.
func init() {
	if ms, err := strconv.Atoi(os.Getenv("BROOM_DEMO_PACE")); err == nil && ms > 0 {
		demoPace = time.Duration(ms) * time.Millisecond
	}
}
