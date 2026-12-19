package screens

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The sandbox is built once and copied for each screen: the copy must
// be the sandbox again (its hard links and links, its dates), and what a
// screen does to it must stay in the copy.
func TestTheSandboxIsCopiedNotRebuilt(t *testing.T) {
	root, err := Root()
	require.NoError(t, err)

	fx, err := NewFixture(root)
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, fx.close()) })

	t.Run("outlives the nightly cleaning of /tmp", func(t *testing.T) {
		outlivesTheCleaner(t, fx)
	})

	before, err := fingerprint(fx.template)
	require.NoError(t, err)

	sandbox, err := fx.fresh()
	require.NoError(t, err)

	home := filepath.Join(sandbox, "Users", "sandbox")

	// Two names of one file stay two names of one file.
	a, err := os.Lstat(filepath.Join(home, "Movies", "Holiday 2019.mov"))
	require.NoError(t, err)

	b, err := os.Lstat(filepath.Join(home, "Movies", "Holiday 2019 (same file).mov"))
	require.NoError(t, err)

	assert.True(t, os.SameFile(a, b))

	st, ok := a.Sys().(*syscall.Stat_t)
	require.True(t, ok)
	assert.EqualValues(t, 2, st.Nlink)

	// A link to a folder of the sandbox leads to the folder of this copy.
	target, err := os.Readlink(filepath.Join(home, "Desktop", "link-to-movies"))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, "Movies"), target)

	// What the script made just now is dated just before the moment of
	// the captures; what it made old is as old as it was made.
	fresh, err := os.Stat(filepath.Join(home, "Desktop", "Screen Recording.mov"))
	require.NoError(t, err)
	assert.WithinDuration(t, Pin, fresh.ModTime(), time.Minute)
	assert.True(t, fresh.ModTime().Before(Pin))

	old, err := os.Stat(filepath.Join(home, "Documents", "old", "report-2021.pdf"))
	require.NoError(t, err)
	assert.Equal(t, 2021, old.ModTime().Year())

	// The dates the script writes are in UTC, as Pin is, whatever the
	// time zone of the machine: the project last changed at 10:00 UTC.
	project, err := os.Stat(filepath.Join(home, "Developer", "web-shop", "package.json"))
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, time.December, 12, 10, 0, 0, 0, time.UTC), project.ModTime().UTC())

	// A screen that changes nothing leaves the same sandbox to the next;
	// one that cleans leaves a new one, and the template is as it was.
	same, err := fx.fresh()
	require.NoError(t, err)
	assert.Equal(t, sandbox, same)
	assert.Zero(t, fx.gone, "nothing was set aside")

	runner := &Runner{Fixture: fx}

	cleaned, err := runner.Capture(screenNamed(t, root, "10-summary"), "en")
	require.NoError(t, err)
	assert.Contains(t, cleaned.Text, "freed")

	again, err := fx.fresh()
	require.NoError(t, err)
	assert.Equal(t, 1, fx.gone, "the one that was cleaned was set aside")

	trash, err := os.ReadDir(filepath.Join(again, "Users", "sandbox", ".Trash"))
	require.NoError(t, err)
	assert.Len(t, trash, 2, "the new copy has the Trash of the template")

	after, err := fingerprint(fx.template)
	require.NoError(t, err)
	assert.Equal(t, before, after, "the template did not change")

	// Should anything outside the test change the template all the same,
	// no screen is drawn from it: the next copy is refused.
	objects := filepath.Join(fx.template, "Users", "sandbox", "Developer", "web-shop", ".git", "objects")
	require.NoError(t, os.Remove(objects))
	require.NoError(t, fx.discard())

	_, err = fx.fresh()
	require.ErrorIs(t, err, ErrTemplateChanged)
}

// outlivesTheCleaner holds the sandbox to what macOS's daily cleaner of
// /tmp leaves alone. The cleaner (/usr/libexec/tmp_cleaner, run by
// launchd at midnight) removes from /tmp every file whose access,
// modification and status change are all more than three days old, and
// every empty folder (or one it emptied) whose modification is: by the
// real clock, not the one of the captures. A run that crossed midnight
// lost the empty folders of the sandbox's repositories, dated with
// the rest at Pin, days before; git no longer saw repositories, an
// artifact git ignores was no longer offered, and the screens of the
// languages after midnight differed.
func outlivesTheCleaner(t *testing.T, fx *Fixture) {
	t.Helper()

	// The cleaner runs within the hour of the run, or days later: what
	// it would take then, nothing of the sandbox is.
	for _, later := range []time.Duration{time.Hour, 2 * 24 * time.Hour} {
		assert.Empty(t, cleanedFromTmp(t, fx.work, time.Now().Add(later)),
			"the cleaner of /tmp, %s from now, would remove these", later)
	}

	// Whatever the moment of the captures: no empty folder is dated
	// before the sandbox was made.
	built := time.Now().Add(-time.Hour)

	require.NoError(t, filepath.WalkDir(fx.template, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || !isEmpty(path) {
			return err
		}

		info, err := d.Info()
		if err == nil {
			assert.True(t, info.ModTime().After(built), "%s is an empty folder dated %s", path, info.ModTime())
		}

		return err
	}))
}

// cleanedFromTmp is what /usr/libexec/tmp_cleaner would remove below
// root if it ran at now: a file not accessed, modified nor changed in
// more than three days, and, from the deepest up, a folder that is
// empty, or whose every entry it removes, not modified in more than
// three days. It removes nothing.
func cleanedFromTmp(t *testing.T, root string, now time.Time) []string {
	t.Helper()

	const days = 3 * 24 * time.Hour

	old := func(ts syscall.Timespec) bool { return now.Sub(time.Unix(ts.Unix())) > days }

	var (
		gone []string
		walk func(dir string) bool
	)

	// walk reports whether every entry of dir would go.
	walk = func(dir string) bool {
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)

		all := true

		for _, e := range entries {
			path := filepath.Join(dir, e.Name())

			var st syscall.Stat_t
			require.NoError(t, syscall.Lstat(path, &st))

			var goes bool

			switch {
			case e.IsDir():
				goes = walk(path) && old(st.Mtimespec)
			case e.Type().IsRegular():
				goes = old(st.Atimespec) && old(st.Mtimespec) && old(st.Ctimespec)
			}

			if goes {
				gone = append(gone, path)
			} else {
				all = false
			}
		}

		return all
	}

	walk(root)

	return gone
}

func screenNamed(t *testing.T, root, name string) Screen {
	t.Helper()

	list, err := Catalog(root)
	require.NoError(t, err)

	for _, sc := range list {
		if sc.Name == name {
			return sc
		}
	}

	require.FailNow(t, "no such screen: "+name)

	return Screen{}
}
