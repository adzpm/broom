//go:build demo

package ui

import (
	"os"
	"strconv"
	"time"

	"github.com/adzpm/broom/internal/env"
)

// A build with the "demo" tag, for recordings of the sandbox only,
// waits BROOM_DEMO_PACE milliseconds at each finding of a scan and
// twice that at each entry of a clean, so that the progress can be
// seen: the sandbox is scanned in a blink otherwise. It waits only in
// a sandbox (BROOM_SANDBOX set, which is what makes a run one): on a
// real home a demo build is as quick as any other.
func init() { //nolint:gochecknoinits // the pace is read once, before any scan
	if os.Getenv(env.SandboxVar) == "" {
		return
	}

	if ms, err := strconv.Atoi(os.Getenv("BROOM_DEMO_PACE")); err == nil && ms > 0 {
		demoPace = time.Duration(ms) * time.Millisecond
	}
}
