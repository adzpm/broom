package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/fsscan/fsscantest"
	"github.com/adzpm/broom/internal/safedelete"
	reason "github.com/adzpm/broom/internal/why"
)

// unreadableCaches adds caches to the fixture that broom cannot read
// in full: com.example.closed, which cannot be listed at all (a folder
// of root's), com.example.partly, which holds a folder that cannot be
// listed, and com.apple.closedservice, a closed cache of a macOS
// service. It returns the folders the system is to refuse.
func unreadableCaches(t *testing.T, e env.Env) []string {
	t.Helper()

	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.closed", "x"), 4096)
	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.partly", "open", "x"), 32*1024)
	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.partly", "shut", "x"), 4096)
	envtest.Write(t, e.HomePath("Library", "Caches", "com.apple.closedservice", "x"), 4096)

	return []string{
		e.HomePath("Library", "Caches", "com.example.closed"),
		e.HomePath("Library", "Caches", "com.example.partly", "shut"),
		e.HomePath("Library", "Caches", "com.apple.closedservice"),
	}
}

// leftInPart is what scan and a plain clean say of the partly readable
// cache they leave.
const leftInPart = "1 item could be read only in part, so a plain clean leaves it: " +
	"name its rule with --rule to remove what can be read of it."

// checkUnreadableCaches is what scan and clean do with the caches of
// unreadableCaches, once the system refuses them.
func checkUnreadableCaches(t *testing.T, e env.Env, hint string) {
	t.Helper()

	// The scan lists them, says how much of each it could read, and
	// selects none. Only the closed folder that is not macOS's own is
	// a reason to ask for Full Disk Access.
	out, err := run(t, e, "", false, "scan")
	require.NoError(t, err)
	assert.Regexp(t, `com\.example\.closed\s+\[no access\]`, out)
	assert.Regexp(t, `com\.example\.partly\s+\[partly readable\]`, out)
	assert.Regexp(t, `com\.apple\.closedservice\s+\[in use by macOS\]`, out)
	assert.Contains(t, out, "1 location could not be read. "+hint)
	assert.Contains(t, out, leftInPart)

	out, err = run(t, e, "", false, "scan", "--json")
	require.NoError(t, err)

	var got scanJSON

	require.NoError(t, json.Unmarshal([]byte(out), &got))

	access := map[string]string{}

	for _, f := range got.Findings {
		if name := filepath.Base(f.Path); name == "com.example.closed" || name == "com.example.partly" {
			access[name] = f.Access
			assert.False(t, f.Selected, "%s is not selected for the user", name)
		}
	}

	assert.Equal(t, map[string]string{"com.example.closed": "none", "com.example.partly": "partial"}, access)

	// A plain clean takes none, ends without an error, and says what
	// it left that naming the rule would take.
	out, err = run(t, e, "", false, "clean", "--dry-run")
	require.NoError(t, err)
	assert.NotContains(t, out, "com.example.closed")
	assert.NotContains(t, out, "com.example.partly")
	assert.True(t, strings.HasSuffix(out, leftInPart+"\n"), out)

	out, err = run(t, e, "", false, "clean", "--yes")
	require.NoError(t, err, out)
	assert.NotContains(t, out, "failed")
	assert.True(t, strings.HasSuffix(out, leftInPart+"\n"), out)
	assert.NotContains(t, out, "Full Disk Access")

	// Named by path, the closed folder is refused as unreadable: its
	// rule does not take it either.
	out, err = run(t, e, "", false, "clean", "--dry-run", "--path", e.HomePath("Library", "Caches", "com.example.closed"))
	require.ErrorIs(t, err, ErrPathsRefused)
	assert.Regexp(t, `com\.example\.closed\s+\[could not be read\]`, out)
	assert.NotContains(t, out, "--rule")
	assert.False(t, exists(t, e, "Library/Caches/com.example.app"), "the rest is cleaned")
	assert.True(t, exists(t, e, "Library/Caches/com.example.partly/open/x"))

	// Naming the rule takes the entry that can be read in part, and
	// says that it could not go whole in the words of the scan; the
	// one that cannot be read at all cannot be chosen.
	out, err = run(t, e, "", false, "clean", "--dry-run", "--rule", "user-caches")
	require.NoError(t, err)
	assert.Regexp(t, `would remove\s+.*com\.example\.partly\s+\[partly readable\]`, out)
	assert.NotContains(t, out, "com.example.closed")

	out, err = run(t, e, "", false, "clean", "--yes", "--rule", "user-caches")
	require.ErrorIs(t, err, ErrSomeFailed)
	assert.Regexp(t, `(?m)^failed\s+.*com\.example\.partly\s+\[partly readable\]$`, out)
	assert.Contains(t, out, "\n"+hint+"\n")
	assert.NotContains(t, out, "com.example.closed")
	assert.False(t, exists(t, e, "Library/Caches/com.example.partly/open"), "what could be read is removed")
}

func TestCachesThatCannotBeReadInFull(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	e := fixture(t)

	for _, dir := range unreadableCaches(t, e) {
		require.NoError(t, os.Chmod(dir, 0))

		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	}

	// File permissions closed them (EACCES): Full Disk Access is not
	// the way in.
	checkUnreadableCaches(t, e, core.PermissionsHint)
}

// An entry that holds another user's folder (one of root's that a
// command run with sudo left, mode 755) cannot be made here without
// root; these are the decisions the command line makes about one (see
// TestAccessOfAnEntry in the junk cleanup for how a scan finds one).
func TestAnEntryHeldByAnotherUser(t *testing.T) {
	rules := map[string]core.Rule{
		"user-caches": {ID: "user-caches", Risk: core.RiskSafe, Disposal: core.DisposalPermanent},
	}
	held := core.Finding{
		RuleID: "user-caches", Path: "/Users/test/Library/Caches/com.example.sudo",
		Risk: core.RiskSafe, Disposal: core.DisposalPermanent, Access: core.AccessHeld,
	}

	assert.Empty(t, choose([]core.Finding{held}, rules, nil, false), "a plain clean leaves it")
	assert.Len(t, choose([]core.Finding{held}, rules, []string{"user-caches"}, false), 1, "naming its rule takes it")
	assert.Equal(t, "  [another user's]", remark(held, rules["user-caches"]))

	// What the engine answers when it may not empty another user's
	// folder (unlink: EACCES, and the folder cannot be made writable).
	refused := fmt.Errorf("%w: %w", safedelete.ErrIncomplete, fmt.Errorf("%w: %w", safedelete.ErrNoAccess, unix.EACCES))
	assert.Equal(t, "another user's", whyFor(held, refused))
	assert.Zero(t, reason.Refused(held, refused), "Full Disk Access does not change who owns a folder")

	// Held back by the scan and partly readable: both are said.
	backed := held
	backed.Risk, backed.Access = core.RiskCaution, core.AccessPartial
	assert.Equal(t, "  [not selected for you: check what it is; partly readable]", remark(backed, rules["user-caches"]))

	partly := held
	partly.Access = core.AccessPartial
	assert.Equal(t, "partly readable", whyFor(partly, refused))
	assert.Equal(t, core.RefusedByPermissions, reason.Refused(partly, refused), "nor opens what permissions closed")

	protected := fmt.Errorf("%w: %w", safedelete.ErrIncomplete, fmt.Errorf("%w: %w", safedelete.ErrNoAccess, unix.EPERM))
	assert.Equal(t, core.FullDiskAccessHint, reason.Refused(partly, protected).Hint(),
		"it opens what privacy protection closed")
}

// The scan and the command line with an entry that holds another
// user's folder, as `sudo go build` leaves in the Go build cache. The
// scan is made to see the test's folders as another user's; the engine
// still removes them, so what --rule does here is take the entry.
func TestAHeldEntryThroughScanAndClean(t *testing.T) {
	e := envtest.New(t)
	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.sudo", "cache.db"), 8192)
	fsscantest.AsAnotherUser(t)

	const leftHeld = "1 item holds another user's folder, so a plain clean leaves it: " +
		"name its rule with --rule to remove what you own of it."

	out, err := run(t, e, "", false, "scan")
	require.NoError(t, err)
	assert.Regexp(t, `com\.example\.sudo\s+\[another user's\]`, out)
	assert.Contains(t, out, "'broom clean' would take 0 items")
	assert.Contains(t, out, leftHeld)
	assert.NotContains(t, out, "Full Disk Access")

	out, err = run(t, e, "", false, "scan", "--json")
	require.NoError(t, err)

	var got scanJSON

	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.Len(t, got.Findings, 1)
	assert.Equal(t, "held", got.Findings[0].Access)
	assert.False(t, got.Findings[0].Selected)
	assert.Contains(t, got.Findings[0].Note, "Another user owns a folder here")

	out, err = run(t, e, "", false, "clean", "--yes")
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(out, leftHeld+"\n"), out)
	assert.True(t, exists(t, e, "Library/Caches/com.example.sudo/cache.db"), "a plain clean leaves it")

	out, err = run(t, e, "", false, "clean", "--dry-run", "--rule", "user-caches")
	require.NoError(t, err)
	assert.Regexp(t, `would remove\s+.*com\.example\.sudo\s+\[another user's\]`, out)
	assert.NotContains(t, out, leftHeld, "said of a plain clean only")

	_, err = run(t, e, "", false, "clean", "--yes", "--rule", "user-caches")
	require.NoError(t, err)
	assert.False(t, exists(t, e, "Library/Caches/com.example.sudo"), "naming the rule takes it")
}
