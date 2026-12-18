package shell

import (
	"testing"

	"github.com/adzpm/broom/internal/demo"
)

// drawsTheSandboxChip skips a test that draws the masthead of a sandbox
// in a build with the demo tag: such a build leaves the sandbox chip out
// on purpose (see package demo), and TestADemoBuildDrawsNoSandboxChip
// checks that. Every other build, the release included, runs the test.
func drawsTheSandboxChip(t *testing.T) {
	t.Helper()

	if demo.Build {
		t.Skip("a demo build draws no sandbox chip (package demo)")
	}
}
