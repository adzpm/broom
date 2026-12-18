package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// The same as TestCachesThatCannotBeReadInFull, with the folders
// refused as macOS privacy protection refuses them: with EPERM.
func TestCachesUnderPrivacyProtection(t *testing.T) {
	if root, child := envtest.ProtectedRoot(); child {
		// macOS privacy protection closed them (EPERM): Full Disk
		// Access opens them.
		checkUnreadableCaches(t, envtest.At(t, root, chrome), core.FullDiskAccessHint)

		return
	}

	e := fixture(t)
	envtest.Protected(t, e.Root, unreadableCaches(t, e)...)
}

// A plain clean still ends in an error when an entry it took for
// whole could not go: here a cache with a file locked in Finder
// (chflags uchg), which nothing in the scan tells.
func TestPlainCleanReportsWhatFailed(t *testing.T) {
	e := fixture(t)
	locked := e.HomePath("Library", "Caches", "com.example.app", "locked")

	envtest.Write(t, locked, 10)
	require.NoError(t, unix.Chflags(locked, unix.UF_IMMUTABLE))

	t.Cleanup(func() { _ = unix.Chflags(locked, 0) })

	out, err := run(t, e, "", false, "clean", "--yes")

	require.ErrorIs(t, err, ErrSomeFailed)
	assert.Regexp(t, `failed\s+.*com\.example\.app\s+\[`, out)
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/locked"))
}
