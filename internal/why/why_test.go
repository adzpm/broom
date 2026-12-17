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
