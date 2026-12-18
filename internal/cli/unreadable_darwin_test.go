package cli

import (
	"strings"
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

// A cache with a file locked in Finder (chflags uchg) cannot go whole:
// nothing unlinks a locked file, and broom does not unlock what the
// user locked. Until #56's follow-up the scan did not tell, and a
// plain clean took it, failed on it and exited 1 (this test asserted
// that). Now the scan says so: a plain clean leaves it, exits 0 and
// says what it left; named by its rule, the rest of it goes, the
// locked file stays, and the clean fails as "locked", with no Full
// Disk Access hint, though the system refuses with EPERM as privacy
// protection does.
func TestAPlainCleanLeavesWhatIsLocked(t *testing.T) {
	e := fixture(t)
	locked := e.HomePath("Library", "Caches", "com.example.app", "locked")

	envtest.Write(t, locked, 10)
	require.NoError(t, unix.Chflags(locked, unix.UF_IMMUTABLE))

	t.Cleanup(func() { _ = unix.Chflags(locked, 0) })

	const left = "1 item holds something locked in Finder, so a plain clean leaves it: " +
		"unlock it (Get Info), or name its rule with --rule to remove the rest of it."

	out, err := run(t, e, "", false, "scan")
	require.NoError(t, err)
	assert.Regexp(t, `com\.example\.app\s+\[locked\]`, out)
	assert.Contains(t, out, left)

	out, err = run(t, e, "", false, "clean", "--yes")
	require.NoError(t, err, out)
	assert.NotContains(t, out, "com.example.app")
	assert.True(t, strings.HasSuffix(out, left+"\n"), out)
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"))

	out, err = run(t, e, "", false, "clean", "--yes", "--rule", "user-caches")
	require.ErrorIs(t, err, ErrSomeFailed)
	assert.Regexp(t, `(?m)^failed\s+.*com\.example\.app\s+\[locked\]$`, out)
	assert.NotContains(t, out, "Full Disk Access")
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/locked"))
	assert.False(t, exists(t, e, "Library/Caches/com.example.app/blob"), "the rest goes")
}
