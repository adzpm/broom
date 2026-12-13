package dupes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

func TestPrintable(t *testing.T) {
	for in, want := range map[string]string{
		"~/Movies/clip.mov":                "~/Movies/clip.mov",
		"~/\u0424\u043e\u0442\u043e/1.jpg": "~/\u0424\u043e\u0442\u043e/1.jpg",
		"a\x1b[2K\rb":                      "a\ufffd[2K\ufffdb",
		"two\nlines":                       "two\ufffdlines",
		"tab\there":                        "tab\ufffdhere",
		"bell\x07 del\x7f c1\u009b":        "bell\ufffd del\ufffd c1\ufffd",
		"gpj.\u202etxt.exe":                "gpj.\ufffdtxt.exe",
		"sep\u2028arator\u2029":            "sep\ufffdarator\ufffd",
		"isolate\u2066x\u2069 mark\u200f":  "isolate\ufffdx\ufffd mark\ufffd",
		"not \xff\xfe text":                "not \ufffd text",
		"emoji \U0001f9f9 and e\u0301":     "emoji \U0001f9f9 and e\u0301",
		"zero width joiner \u200d stays":   "zero width joiner \u200d stays",
	} {
		assert.Equal(t, want, printable(in), "%q", in)
	}
}

// A file name is not put on screen as it is. One with terminal
// control sequences (an archive or a download can carry one) would
// rewrite the confirmation: erase the line of the copy that goes and
// draw it again as a copy that stays.
func TestAFileNameCannotRewriteTheScreen(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	// Erase the line, return to its start, write another one.
	// (U+2215 stands in for the slash a file name cannot hold.)
	evil := "clip.mov\x1b[2K\rstays               ~\u2215Movies\u2215clip.mov"

	age(t, put(t, e.HomePath("Movies", "clip.mov"), content), 100)
	age(t, put(t, e.HomePath("Downloads", evil), content), 5)

	cfg := config.Config{Duplicates: config.Duplicates{MinSize: 1}}
	s := newScreen(ui.Deps{Env: e, Config: cfg, Engine: safedelete.New(e), Dark: true}, DefaultOptions(e, cfg))

	clean := func(state string) {
		t.Helper()

		for _, size := range [][2]int{{100, 30}, {80, 20}, {200, 50}} {
			raw := s.View(size[0], size[1])

			assert.NotContains(t, raw, "\x1b[2K", "%s: the name's erase-line sequence reaches the terminal", state)
			assert.NotContains(t, raw, "\r", "%s: the name's carriage return reaches the terminal", state)
			assert.Len(t, strings.Split(raw, "\n"), size[1], "%s: the view is as high as it was asked to be", state)
		}
	}

	_, cmd := s.Update(press("enter"))
	s.Update(message[searchDoneMsg](t, cmd))
	require.Equal(t, stateReview, s.state)
	require.Len(t, s.result.Groups, 1)

	clean("review")

	s.Update(press("down"))
	clean("details")

	s.Update(press("a"))
	s.Update(press("c"))
	require.Equal(t, stateConfirm, s.state)
	require.Len(t, s.removal.items, 1, "the copy with that name is handed to the engine")

	clean("confirmation")

	// One line says what stays and one what goes, whatever the name
	// of the copy that goes pretends.
	var stays, goes int

	for line := range strings.SplitSeq(ansi.Strip(s.View(120, 30)), "\n") {
		switch {
		case strings.HasPrefix(line, "  stays "):
			stays++
		case strings.HasPrefix(line, "  to Trash "):
			goes++
		}
	}

	assert.Equal(t, 1, stays)
	assert.Equal(t, 1, goes)

	_, cmd = s.Update(press("y"))
	s.Update(message[moveDoneMsg](t, cmd))

	clean("summary")

	// The file itself is found and moved under its real name.
	assert.NoFileExists(t, e.HomePath("Downloads", evil))
	assert.FileExists(t, e.HomePath("Movies", "clip.mov"))

	// Nor does the note of a finding carry it to the command line.
	g := &Group{Copies: []*Copy{{Path: e.HomePath("Downloads", evil), Links: 1}, {Path: e.HomePath("x"), Links: 1}}}
	note := finding(e, pick{group: g, extra: g.Copies[1], keeper: g.Copies[0]}).Note
	assert.NotContains(t, note, "\x1b")
	assert.NotContains(t, note, "\r")
}

// The "._name" files macOS writes next to a file on volumes that
// cannot store its attributes, and the Finder's .DS_Store, are not
// the user's files: they are neither compared nor offered.
func TestSidecarFilesAreNotOffered(t *testing.T) {
	e := envtest.New(t)
	sidecar, store, hidden := blob(1, 4096), blob(2, 6148), blob(3, 5000)

	put(t, e.HomePath("Pictures", "2023", "._cat.jpg"), sidecar)
	put(t, e.HomePath("Pictures", "unsorted", "._cat.jpg"), sidecar)
	put(t, e.HomePath("Pictures", "2023", ".DS_Store"), store)
	put(t, e.HomePath("Pictures", "unsorted", ".DS_Store"), store)

	// A hidden file of the user's own is a file like any other.
	a := put(t, e.HomePath("Pictures", "2023", ".notes"), hidden)
	b := put(t, e.HomePath("Pictures", "unsorted", ".notes"), hidden)

	res := find(t, e, config.Config{})

	require.Len(t, res.Groups, 1)
	assert.Equal(t, []string{a, b}, paths(res.Groups[0]))
	assert.Equal(t, int64(2), res.Stats.Files)
}

// Folders that macOS shows as one document. A file inside is part of
// the document, whatever tells that the folder is one: its name, the
// way it is laid out, or the Finder's flag (see the test for macOS).
func TestFilesInsidePackagesAreNotOffered(t *testing.T) {
	packages := map[string]string{
		"Photo Booth Library":         "", // a package without a suffix, in ~/Pictures
		"Screencast.screenflow":       "",
		"Catalog.cocatalog":           "",
		"Design.pxd":                  "",
		"Notes.textbundle":            "",
		"Lightroom Library.lrlibrary": "",
		"UnitTests.xctest":            "",
		"Model.mlpackage":             "",
		"Movie.FCPBundle":             "", // letter case does not matter
		"Laid out as a bundle":        "Contents/Info.plist",
	}

	for pkg, marker := range packages {
		t.Run(pkg, func(t *testing.T) {
			e := envtest.New(t)
			content := blob(1, size)

			put(t, e.HomePath("Documents", pkg, "media", "clip.mov"), content)
			put(t, e.HomePath("Movies", "clip.mov"), content)

			if marker != "" {
				put(t, e.HomePath("Documents", pkg, filepath.FromSlash(marker)), []byte("<plist/>"))
			}

			res := find(t, e, config.Config{})
			assert.Empty(t, res.Groups, "a file inside %s is offered as a duplicate", pkg)
			assert.Equal(t, int64(1), res.Stats.Skipped[SkipPackage])

			// Nor can its inside be added as a folder to search.
			_, why := resolveFolder(e, newSkipper(e, config.Config{}, nil, nil), e.HomePath("Documents", pkg, "media"))
			assert.Equal(t, whyPackage, why)
		})
	}

	// A folder that merely has a dot in its name is a folder.
	e := envtest.New(t)
	content := blob(1, size)

	put(t, e.HomePath("Documents", "v1.2 final", "clip.mov"), content)
	put(t, e.HomePath("Documents", "Contents", "clip.mov"), content)

	assert.Len(t, find(t, e, config.Config{}).Groups, 1)
}

// A folder is opened for listing only as the folder that was looked
// at: a link put in its place a moment later is not followed.
func TestAFolderSwappedForALinkIsNotListed(t *testing.T) {
	e := envtest.New(t)

	dir := e.HomePath("Documents")
	put(t, filepath.Join(dir, "a"), blob(1, 100))
	put(t, e.HomePath("elsewhere", "secret"), blob(2, 100))

	var st unix.Stat_t

	require.NoError(t, unix.Lstat(dir, &st))

	entries, err := list(dir, &st)
	require.NoError(t, err)
	require.Len(t, entries, 1)

	// Replaced by a link to another folder.
	require.NoError(t, os.RemoveAll(dir))
	require.NoError(t, os.Symlink(e.HomePath("elsewhere"), dir))

	_, err = list(dir, &st)
	require.Error(t, err)

	// Replaced by another real folder.
	require.NoError(t, os.Remove(dir))
	require.NoError(t, os.Rename(e.HomePath("elsewhere"), dir))

	_, err = list(dir, &st)
	require.ErrorIs(t, err, errSwapped)
}
