package updates

// The one external program the module runs: open, to show an
// application's page in the App Store when the user presses the key
// for it. It changes nothing; the check that only the engine changes
// the disk allows exactly this program in this file.

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// openPath is the macOS open command.
const openPath = "/usr/bin/open"

// openTimeout bounds open: one that hangs counts as failed.
const openTimeout = 20 * time.Second

// openStorePage opens a page of the App Store, given as storePage makes
// it: nothing from a server but digits is in it.
func openStorePage(ctx context.Context, page string) error {
	if !strings.HasPrefix(page, "macappstore://apps.apple.com/app/id") {
		return ErrBadAddress
	}

	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()

	return exec.CommandContext(ctx, openPath, page).Run() //nolint:gosec // a fixed program; the page is made of digits
}
