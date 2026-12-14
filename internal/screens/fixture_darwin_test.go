package screens

import (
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
