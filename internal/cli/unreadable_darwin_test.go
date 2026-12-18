package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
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

	// A locked file in a cache, and two locked files that are entries
	// by themselves: a log file and a crash report.
	locked := []string{
		e.HomePath("Library", "Caches", "com.example.app", "locked"),
		e.HomePath("Library", "Logs", "locked.log"),
		e.HomePath("Library", "Logs", "DiagnosticReports", "Example_2026-01-01.ips"),
	}

	for _, path := range locked {
		envtest.Write(t, path, 10)
		require.NoError(t, unix.Chflags(path, unix.UF_IMMUTABLE))

		t.Cleanup(func() { _ = unix.Chflags(path, 0) })
	}

	const left = "3 items hold something locked in Finder, so a plain clean leaves them: " +
		"unlock it (Get Info), or name their rules with --rule to remove the rest of them."

	out, err := run(t, e, "", false, "scan")
	require.NoError(t, err)
	assert.Regexp(t, `com\.example\.app\s+\[locked\]`, out)
	assert.Regexp(t, `Logs/locked\.log\s+\[locked\]`, out)
	assert.Regexp(t, `Example_2026-01-01\.ips\s+\[locked\]`, out)
	assert.Contains(t, out, left)

	out, err = run(t, e, "", false, "clean", "--yes")
	require.NoError(t, err, out)
	assert.NotContains(t, out, "failed")
	assert.True(t, strings.HasSuffix(out, left+"\n"), out)
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"))

	out, err = run(t, e, "", false, "clean", "--yes", "--rule", "user-caches", "--rule", "user-logs", "--rule",
		"crash-reports")
	require.ErrorIs(t, err, ErrSomeFailed)
	assert.Regexp(t, `(?m)^failed\s+.*com\.example\.app\s+\[locked\]$`, out)
	assert.Regexp(t, `(?m)^failed\s+.*locked\.log\s+\[locked\]$`, out)
	assert.Regexp(t, `(?m)^failed\s+.*Example_2026-01-01\.ips\s+\[locked\]$`, out)
	assert.NotContains(t, out, "Full Disk Access")

	for _, path := range locked {
		assert.True(t, envtest.Exists(t, path))
	}

	assert.False(t, exists(t, e, "Library/Caches/com.example.app/blob"), "the rest goes")
}

// A plain clean that does fail still says so and ends in an error,
// whatever it says it left: here a file of a cache carries an access
// control list that denies its deletion, which the scan does not look
// at (an entry the user owns is not asked about).
func TestAPlainCleanThatFailsSaysSo(t *testing.T) {
	e := fixture(t)
	file := e.HomePath("Library", "Caches", "com.example.app", "kept")
	shut := e.HomePath("Library", "Caches", "com.example.partly", "shut")

	envtest.Write(t, file, 10)
	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.partly", "x"), 10)
	envtest.Write(t, filepath.Join(shut, "x"), 10)

	acl, err := exec.CommandContext(t.Context(), "/bin/chmod", "+a", "everyone deny delete", file).CombinedOutput()
	require.NoError(t, err, string(acl))
	require.NoError(t, os.Chmod(shut, 0))

	t.Cleanup(func() {
		_ = exec.CommandContext(context.Background(), "/bin/chmod", "-N", file).Run()
		_ = os.Chmod(shut, 0o700)
	})

	out, err := run(t, e, "", false, "clean", "--yes")

	require.ErrorIs(t, err, ErrSomeFailed)
	assert.Regexp(t, `(?m)^failed\s+.*com\.example\.app\s+\[`, out)
	assert.Contains(t, out, "1 item could be read only in part, so a plain clean leaves it")
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/kept"))
}
