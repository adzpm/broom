//go:build demo

package demo

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestADemoBuildRecordsOnlyASandbox(t *testing.T) {
	assert.True(t, Build)
	assert.True(t, Recording(true))
	assert.False(t, Recording(false), "a demo build on a real home is no recording")

	size, free := Volume("/anything")
	assert.Equal(t, VolumeSize, size)
	assert.Equal(t, VolumeFree, free)
}
