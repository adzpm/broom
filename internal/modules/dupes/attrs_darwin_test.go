package dupes

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

const (
	tagsAttr    = "com.apple.metadata:_kMDItemUserTags"
	commentAttr = "com.apple.metadata:kMDItemFinderComment"
)

// A file is more than its data. Its resource fork is content too
// (old fonts, aliases and custom icons live there): files that differ
// in it are not copies of each other.
func TestFilesWithDifferentResourceForksAreNotDuplicates(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	a := put(t, e.HomePath("Fonts", "Old Font"), content)
	b := put(t, e.HomePath("Backup", "Old Font"), content)
	c := put(t, e.HomePath("Desktop", "Old Font"), content)
	d := put(t, e.HomePath("Downloads", "Old Font"), content)

	fork := blob(9, 4096)
	require.NoError(t, unix.Setxattr(a, resourceFork, fork, 0))
	require.NoError(t, unix.Setxattr(b, resourceFork, fork, 0))
	require.NoError(t, unix.Setxattr(c, resourceFork, blob(8, 4096), 0))

	res := find(t, e, config.Config{})

	// a and b agree in data and fork; c has another fork, d has none.
	require.Len(t, res.Groups, 1)
	assert.Equal(t, []string{b, a}, paths(res.Groups[0]))
	assert.NotContains(t, paths(res.Groups[0]), c)
	assert.NotContains(t, paths(res.Groups[0]), d)
}

// The fork is compared again right before the move, like the data.
func TestAResourceForkChangedSinceTheScanHoldsTheCopyBack(t *testing.T) {
	x := newTrio(t)

	// Writing a fork changes the modification time, which the engine's
	// own check of the entry would see. With the time put back, only
	// the comparison can tell.
	require.NoError(t, unix.Setxattr(x.first, resourceFork, blob(9, 512), 0))
	age(t, x.first, 10)

	results := x.run(t)

	assert.Equal(t, safedelete.OutcomeRefused, results[x.first].Outcome)
	require.ErrorIs(t, results[x.first].Err, errDiffers)
	assert.FileExists(t, x.first)
	assert.Equal(t, safedelete.OutcomeTrashed, results[x.next].Outcome)

	// On the copy that stays, it holds back the whole group.
	y := newTrio(t)

	require.NoError(t, unix.Setxattr(y.keeper, resourceFork, blob(9, 512), 0))
	age(t, y.keeper, 100)

	for _, r := range y.run(t) {
		assert.Equal(t, safedelete.OutcomeRefused, r.Outcome)
		require.ErrorIs(t, r.Err, errDiffers)
	}

	y.untouched(t)
}

// Finder tags and comments are not content: files that differ in them
// are still copies. But the copy that goes takes its marks along, so
// a copy with marks the one that stays does not have is marked on
// screen and is not selected for the user.
func TestACopyWithOtherFinderTagsIsNotSelectedForTheUser(t *testing.T) {
	for name, attr := range map[string]string{"tags": tagsAttr, "comment": commentAttr} {
		t.Run(name, func(t *testing.T) {
			x := newScreenFixture(t)

			require.NoError(t, unix.Setxattr(x.report[1], attr, []byte("bplist00\xa1\x01Vtaxes\n6"), 0))

			// The same mark on both the copy that stays and another is no difference.
			require.NoError(t, unix.Setxattr(x.photo[0], attr, []byte("bplist00\xa1\x01Tcats"), 0))
			require.NoError(t, unix.Setxattr(x.photo[1], attr, []byte("bplist00\xa1\x01Tcats"), 0))

			x.searched()

			require.Len(t, x.screen.result.Groups, 3, "they are still copies of each other")

			x.on(x.report[1])

			view := ansi.Strip(x.screen.View(160, 24))
			assert.Regexp(t, `~/Desktop/report copy\.pdf\s+TAGS DIFFER`, view)
			assert.Contains(t, view, "It has Finder tags or a comment that the copy that stays does not have")

			// Not by "select every extra copy", not through its group, not
			// by smart selection.
			x.keys("a")
			assert.ElementsMatch(t, []string{x.report[2], x.photo[1], x.photo[2]}, x.checked(),
				"the marked copy is left out; a copy with the marks of the one that stays, or with none, is not")

			x.keys("n", "g", "space")
			assert.Equal(t, []string{x.report[2]}, x.checked())

			x.keys("s", "enter")
			assert.NotContains(t, x.checked(), x.report[1])

			// Only on its own row.
			x.keys("n")
			x.on(x.report[1]).keys("space")
			assert.Equal(t, []string{x.report[1]}, x.checked())

			// When it is the one that stays, the others lose nothing by going.
			x.keys("enter", "a")
			assert.Contains(t, x.checked(), x.report[0])
			assert.Contains(t, x.checked(), x.report[2])
			assert.NotContains(t, x.checked(), x.report[1])

			// The command line does not offer it either.
			out := plan(x.env, suggested(findIn(t, x.env, config.Config{},
				Options{Folders: []string{x.env.Home}, MinSize: 1}).Groups))

			for _, it := range out.items {
				assert.NotEqual(t, x.report[1], it.Finding.Path)
			}
		})
	}
}

// The Finder's own flag makes a folder a package, whatever its name:
// that is how "Photo Booth Library" is one.
func TestAFolderTheFinderShowsAsOneFileIsAPackage(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	put(t, e.HomePath("Pictures", "My Library", "originals", "clip.mov"), content)
	put(t, e.HomePath("Movies", "clip.mov"), content)

	// Without the flag it is a folder.
	require.Len(t, find(t, e, config.Config{}).Groups, 1)

	// The extended attribute in which the Finder keeps its flags for a
	// folder: 32 bytes, the flags at offset 8, "has bundle" among them.
	const (
		finderInfo  = "com.apple.FinderInfo"
		flagsOffset = 8
	)

	info := make([]byte, 32)
	info[flagsOffset] = 0x20 // kHasBundle, 0x2000 in the two bytes of the flags

	require.NoError(t, unix.Setxattr(e.HomePath("Pictures", "My Library"), finderInfo, info, 0))

	res := find(t, e, config.Config{})
	assert.Empty(t, res.Groups)
	assert.Equal(t, int64(1), res.Stats.Skipped[SkipPackage])

	_, why := resolveFolder(e, newSkipper(e, config.Config{}, nil, nil), e.HomePath("Pictures", "My Library", "originals"))
	assert.Equal(t, whyPackage, why)

	// Another flag in the same field does not make it one.
	info[flagsOffset] = 0x40 // invisible
	require.NoError(t, unix.Setxattr(e.HomePath("Pictures", "My Library"), finderInfo, info, 0))

	assert.Len(t, find(t, e, config.Config{}).Groups, 1)
}

// Which copies carry marks the one that stays lacks depends on which
// one stays. A copy checked while it was an ordinary extra copy does
// not stay checked when a change of what stays turns it into a marked
// one: that check was not a decision about its tags.
func TestACheckDoesNotOutliveTheMark(t *testing.T) {
	x := newScreenFixture(t)

	// The copy that stays and one other carry the same tag; the third
	// has none.
	tag := []byte("bplist00\xa1\x01Vtaxes\n6")
	require.NoError(t, unix.Setxattr(x.report[0], tagsAttr, tag, 0))
	require.NoError(t, unix.Setxattr(x.report[1], tagsAttr, tag, 0))

	x.searched()

	x.keys("a")
	require.Subset(t, x.checked(), []string{x.report[1], x.report[2]}, "nothing is marked yet")

	// The untagged copy becomes the one that stays: both tagged copies
	// are marked now, and neither is still checked.
	x.on(x.report[2]).keys("enter")

	view := ansi.Strip(x.screen.View(160, 24))
	assert.Regexp(t, `~/Desktop/report copy\.pdf\s+TAGS DIFFER`, view)
	assert.Regexp(t, `~/Documents/report\.pdf\s+TAGS DIFFER`, view)

	assert.NotContains(t, x.checked(), x.report[0])
	assert.NotContains(t, x.checked(), x.report[1])
	assert.Contains(t, x.checked(), x.photo[1], "other groups are left as they were")

	// Checked now, on its own row, it is the user's decision about it,
	// and a later change of what stays elsewhere does not undo it.
	x.on(x.report[1]).keys("space")
	require.Contains(t, x.checked(), x.report[1])

	x.on(x.photo[1]).keys("enter")
	assert.Contains(t, x.checked(), x.report[1])

	// Back to a tagged copy staying: the other tagged copy is an
	// ordinary extra copy again, and keeps the check it was given.
	x.on(x.report[0]).keys("enter")
	assert.Contains(t, x.checked(), x.report[1])
	assert.NotContains(t, ansi.Strip(x.screen.View(160, 24)), "~/Desktop/report copy.pdf  TAGS DIFFER")

	x.oneCopyAlwaysStays(0)
}
