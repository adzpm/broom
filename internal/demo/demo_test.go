//go:build !demo

package demo

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOnlyTheBuildTagMakesARecording(t *testing.T) {
	// Build is a constant of a file chosen by the build tag: nothing at
	// run time can set it, and -ldflags -X sets string variables only.
	assert.False(t, Build, "a build without the demo tag")
	assert.False(t, Recording(true), "a sandbox of a normal build is drawn as a sandbox")
	assert.False(t, Recording(false))
}
