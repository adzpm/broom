package why

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/safedelete"
)

func TestFor(t *testing.T) {
	noAccess := func(errno error) error { return fmt.Errorf("%w: %w", safedelete.ErrNoAccess, errno) }
	incomplete := func(err error) error { return fmt.Errorf("%w: %w", safedelete.ErrIncomplete, err) }
	unchecked := fmt.Errorf("%w: %s", safedelete.ErrUnchecked, "partly/shut")

	full := core.Finding{}
	partly := core.Finding{Access: core.AccessPartial}

	for _, c := range []struct {
		f    core.Finding
		err  error
		want string
	}{
		// Refused by file permissions, and by macOS privacy protection.
		{partly, noAccess(unix.EACCES), "partly readable"},
		{partly, noAccess(unix.EPERM), "partly readable"},
		{partly, incomplete(noAccess(unix.EACCES)), "partly readable"},
		{partly, incomplete(noAccess(unix.EPERM)), "partly readable"},
		// Read in full, and refused all the same: no access.
		{full, noAccess(unix.EACCES), "no access"},
		{full, incomplete(noAccess(unix.EPERM)), "no access"},
		// A look through it names the folder it could not read.
		{partly, unchecked, unchecked.Error()},
		// Any other reason is the reason.
		{partly, safedelete.ErrChanged, "changed since the scan"},
	} {
		assert.Equal(t, c.want, For(c.f, c.err), "%s %v", c.f.Access, c.err)
	}
}

// Full Disk Access is offered for what macOS privacy protection refused
// (EPERM), not for what file permissions refused (EACCES), and never
// for an entry that holds another user's folder.
func TestRefused(t *testing.T) {
	refused := func(errno error) error {
		return fmt.Errorf("%w: %w", safedelete.ErrIncomplete, fmt.Errorf("%w: %w", safedelete.ErrNoAccess, errno))
	}

	partly := core.Finding{Access: core.AccessPartial}
	held := core.Finding{Access: core.AccessHeld}

	assert.Equal(t, core.RefusedByPrivacy, Refused(partly, refused(unix.EPERM)))
	assert.Equal(t, core.RefusedByPermissions, Refused(partly, refused(unix.EACCES)))
	assert.Zero(t, Refused(held, refused(unix.EACCES)))
	assert.Zero(t, Refused(core.Finding{Access: core.AccessLocked}, refused(unix.EPERM)),
		"a locked file refuses with EPERM, which Full Disk Access does not lift")
	assert.Zero(t, Refused(partly, safedelete.ErrChanged))

	// A file locked after the scan, in an entry read in full: unlocking
	// it is the way, not Full Disk Access.
	lockedLate := fmt.Errorf("%w: %w", safedelete.ErrIncomplete,
		fmt.Errorf("%w: %w", safedelete.ErrLocked, fmt.Errorf("%w: %w", safedelete.ErrNoAccess, unix.EPERM)))
	assert.Zero(t, Refused(core.Finding{}, lockedLate))

	// What the scan met in the entry counts, not only what stopped the
	// removal first.
	mixed := core.Finding{Access: core.AccessPartial, Refused: core.RefusedByPrivacy | core.RefusedByPermissions}
	assert.Equal(t, []string{core.FullDiskAccessHint, core.PermissionsHint},
		Hints([]safedelete.Result{{Item: safedelete.Item{Finding: mixed}, Err: refused(unix.EACCES)}}))

	results := []safedelete.Result{
		{Item: safedelete.Item{Finding: partly}, Err: refused(unix.EACCES)},
		{Item: safedelete.Item{Finding: held}, Err: refused(unix.EACCES)},
		{Item: safedelete.Item{Finding: partly}, Err: refused(unix.EPERM)},
		{Item: safedelete.Item{Finding: partly}, Err: refused(unix.EACCES)},
	}
	assert.Equal(t, []string{core.FullDiskAccessHint, core.PermissionsHint}, Hints(results))
	assert.Empty(t, Hints(results[1:2]))
}
