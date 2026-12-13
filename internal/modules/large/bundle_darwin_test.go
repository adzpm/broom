package large

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/userfiles"
)

// A folder Finder shows as a single item, whatever its name, is not
// entered.
func TestFolderWithTheBundleFlagIsNotEntered(t *testing.T) {
	e := envtest.New(t)

	file(t, e, "Documents/Project.someapp/media/clip.mov", 128*kb, time.Time{})
	kept := file(t, e, "Documents/Plain/clip.mov", 128*kb, time.Time{})

	info := make([]byte, 32)
	info[8] = 0x20 // kHasBundle, in the Finder flags of a folder
	require.NoError(t, unix.Setxattr(e.HomePath("Documents", "Project.someapp"), finderInfoAttr, info, 0))

	assert.True(t, userfiles.Packaged(e.HomePath("Documents", "Project.someapp")))
	assert.False(t, userfiles.Packaged(e.HomePath("Documents", "Plain")))
	assert.Equal(t, []string{kept}, paths(run(t, e, config.Config{}, small).findings()))
}
