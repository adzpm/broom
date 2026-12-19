package diskusage

// The admitted difference (docs/ARCHITECTURE.md): an entry lstat is
// refused by its access control list, which the bulk listing describes.
// The walk as it was listed it as unreadable; this one measures it, and
// walks into it when it is a folder. These tests hold its edges.

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
)

// denyACL gives path an access control list of everyone: rule, and
// takes it off again before the temporary folder goes.
func denyACL(t *testing.T, path, rule string) {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), "/bin/chmod", "+a", "everyone "+rule, path).CombinedOutput()
	require.NoError(t, err, "%s", out)

	t.Cleanup(func() { _ = exec.CommandContext(context.Background(), "/bin/chmod", "-N", path).Run() })
}

// admittedTree writes, in a home folder, ordinary entries and entries
// lstat is refused, with the cases at their edges: hard links across
// such a folder, a link inside it, one such entry inside another.
//
//	notes.txt                      5,000 bytes
//	sealed.bin                     12,345 bytes, deny readattr
//	Shelf/                         deny readsecurity
//	  inner.dat                    7,000 bytes
//	  to-etc -> /etc               a link, not followed
//	  outside-link.dat             a second name of Other/outside.dat
//	  secret.txt                   900 bytes, deny readattr
//	Other/outside.dat              9,000 bytes
//	Other/inner-link.dat           a second name of Shelf/inner.dat
func admittedTree(t *testing.T, e env.Env) {
	t.Helper()

	envtest.Write(t, e.HomePath("notes.txt"), 5_000)
	envtest.Write(t, e.HomePath("sealed.bin"), 12_345)
	envtest.Write(t, e.HomePath("Shelf", "inner.dat"), 7_000)
	envtest.Symlink(t, "/etc", e.HomePath("Shelf", "to-etc"))
	envtest.Write(t, e.HomePath("Shelf", "secret.txt"), 900)
	envtest.Write(t, e.HomePath("Other", "outside.dat"), 9_000)
	require.NoError(t, os.Link(e.HomePath("Other", "outside.dat"), e.HomePath("Shelf", "outside-link.dat")))
	require.NoError(t, os.Link(e.HomePath("Shelf", "inner.dat"), e.HomePath("Other", "inner-link.dat")))

	denyACL(t, e.HomePath("sealed.bin"), "deny readattr")
	denyACL(t, e.HomePath("Shelf", "secret.txt"), "deny readattr")
	denyACL(t, e.HomePath("Shelf"), "deny readsecurity")

	var st unix.Stat_t

	require.ErrorIs(t, unix.Lstat(e.HomePath("sealed.bin"), &st), unix.EACCES)
	require.ErrorIs(t, unix.Lstat(e.HomePath("Shelf"), &st), unix.EACCES)
}

func TestAnEntryLstatIsRefusedIsMeasuredAndNothingElseChanges(t *testing.T) {
	e := envtest.New(t)
	admittedTree(t, e)

	if !listsInBulk(e.Home) {
		t.Skip("the temporary folder is not on APFS or HFS+")
	}

	legacy, err := legacyScan(t.Context(), e.Home, nil, fixedNow, 0)
	require.NoError(t, err)

	// The walk as it was: two entries it could not read.
	old := legacyNode(legacy.Root)
	assert.Equal(t, int64(2), old.Unread)

	res, err := Scan(t.Context(), e.Home, nil, fixedNow)
	require.NoError(t, err)

	// This one: everything read, the entries as they were written.
	assert.Zero(t, res.Root.Unread)
	assert.Equal(t, int64(12_345), file(t, res.Root, "sealed.bin").Length)
	assert.Zero(t, file(t, res.Root, "sealed.bin").Flags&fileUnread)

	shelf := child(t, res.Root, "Shelf")
	assert.Zero(t, shelf.Flags&flagDenied)
	assert.Equal(t, int64(7_000), file(t, shelf, "inner.dat").Length)
	assert.Equal(t, int64(900), file(t, shelf, "secret.txt").Length)
	assert.Equal(t, kindLink, file(t, shelf, "to-etc").Kind(), "a link, not followed")
	assert.Empty(t, shelf.Dirs, "nothing of /etc")
	assert.Equal(t, int64(5), shelf.Items, "the folder and its four entries")

	// Each file of two names counted once: whichever name the walk met
	// first counts it, the other says it is counted elsewhere.
	counted := func(d *Dir, name string) bool { return file(t, d, name).Flags&fileShared == 0 }
	other := child(t, res.Root, "Other")

	assert.NotEqual(t, counted(shelf, "inner.dat"), counted(other, "inner-link.dat"))
	assert.NotEqual(t, counted(shelf, "outside-link.dat"), counted(other, "outside.dat"))

	// And everything else as the walk as it was, the totals the truth:
	// the same tree without the lists, measured as it was.
	_, denied := sameAnswers(t, e.Home, true)
	assert.Len(t, denied, 3)
}

// listed reports whether the folder of path lists it: lstat is refused
// such an entry.
func listed(t *testing.T, path string) bool {
	t.Helper()

	f, err := os.Open(filepath.Dir(path))
	require.NoError(t, err)

	defer func() { _ = f.Close() }()

	names, err := f.Readdirnames(-1)
	require.NoError(t, err)

	return slices.Contains(names, filepath.Base(path))
}

// What the screen shows of such an entry now: a size where it showed
// that it could not be read, and no remark; the unread count and its
// note are of what could not be read, which is nothing here.
func TestTheReportShowsASizeForAnEntryLstatIsRefused(t *testing.T) {
	e := envtest.New(t)
	admittedTree(t, e)

	if !listsInBulk(e.Home) {
		t.Skip("the temporary folder is not on APFS or HFS+")
	}

	res, err := Scan(t.Context(), e.Home, nil, fixedNow)
	require.NoError(t, err)

	for _, r := range rows(res.Root, bySize) {
		switch r.Name {
		case "sealed.bin":
			assert.Empty(t, rowMark(r))
			assert.NotEqual(t, "?", rowSize(r))
			assert.Equal(t, r.Size, r.File.Size)
		case "Shelf":
			assert.Empty(t, rowMark(r), "neither unreadable nor partly")
			assert.Equal(t, "full", access(r.Dir))
		}
	}

	var out bytes.Buffer

	require.NoError(t, Module{}.Report(t.Context(), module.ReportOptions{
		ScanOptions: moduleOptions(e), Path: e.Home, Depth: 2,
	}, &out))
	assert.NotContains(t, out.String(), "could not")
}

// The Trash action still refuses such an entry, file or folder, with
// the reason shown, and moves nothing: the engine's stamp meets the
// same refusal lstat does. What is below such a folder is offered as
// anything else, with the stamp the engine checks again before it acts.
func TestTheTrashActionStillRefusesAnEntryLstatIsRefused(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())
	admittedTree(t, e)

	if !listsInBulk(e.Home) {
		t.Skip("the temporary folder is not on APFS or HFS+")
	}

	res, err := Scan(t.Context(), e.Home, nil, fixedNow)
	require.NoError(t, err)

	for _, rel := range []string{"sealed.bin", "Shelf", "Shelf/secret.txt"} {
		_, err := offer(t, e, config.Config{}, res, rel)
		require.ErrorIs(t, err, safedelete.ErrNoAccess, rel)
		assert.True(t, listed(t, e.HomePath(rel)), rel+": still where it was")

		// As the screen says it.
		reason := safedelete.Explain(err)
		assert.NotEmpty(t, reason)

		// And on the command line.
		_, _, err = Module{}.Resolve(t.Context(), moduleOptions(e), e.HomePath(rel))
		require.ErrorIs(t, err, safedelete.ErrNoAccess, rel)
	}

	// Below the folder: offered with its own stamp, and moved by the
	// engine, which checks it again.
	f, err := offer(t, e, config.Config{}, res, "Shelf/inner.dat")
	require.NoError(t, err)

	stamp, err := safedelete.Stamp(e.HomePath("Shelf", "inner.dat"))
	require.NoError(t, err)
	assert.Equal(t, stamp, f.Stamp)

	results, err := safedelete.New(e).Execute(t.Context(), []safedelete.Item{{Rule: trashRule(e), Finding: f}}, nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome, "%v", results[0].Err)
	assert.True(t, strings.HasPrefix(results[0].TrashPath, e.TrashDir()))

	// A link below it is offered as the link, never what it leads to.
	link, err := offer(t, e, config.Config{}, res, "Shelf/to-etc")
	require.NoError(t, err)
	assert.Equal(t, core.Stamp{}.Type|os.ModeSymlink, link.Stamp.Type)
}

// Such a folder holding another volume: the volume is not entered, as
// anywhere else.
func TestAFolderLstatIsRefusedHoldingAVolume(t *testing.T) {
	e := envtest.New(t)
	shelf := e.HomePath("Shelf")
	envtest.Write(t, filepath.Join(shelf, "inner.dat"), 7_000)

	image := volImage(t, t.TempDir(), "Shelved", "APFS")
	mount := filepath.Join(shelf, "vol")
	volAttach(t, image, mount)
	envtest.Write(t, filepath.Join(mount, "on-the-volume.dat"), 50_000)

	denyACL(t, shelf, "deny readattr")

	if !listsInBulk(e.Home) {
		t.Skip("the temporary folder is not on APFS or HFS+")
	}

	res, err := Scan(t.Context(), e.Home, nil, fixedNow)
	require.NoError(t, err)

	vol := child(t, child(t, res.Root, "Shelf"), "vol")
	assert.NotZero(t, vol.Flags&flagMount)
	assert.Empty(t, vol.Files, "not entered")
	assert.NotZero(t, child(t, res.Root, "Shelf").Flags&flagHoldsMount)

	sameAnswers(t, e.Home, false)
}
