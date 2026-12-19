package diskusage

// The bulk listing (bulk_darwin.go) against the walk it replaced
// (walk_legacy_darwin_test.go, verbatim), and against the listing by name it
// keeps as its fallback: on generated trees that hold every case a
// test can make in a temporary folder, the measured tree, the JSON
// report and the text report must be the same to the byte.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/env/envtest"
)

// The ways of walking compared. legacy is the walk as it was; the
// others are this one, in bulk or by name, in one goroutine (the order
// of the listings, as legacy in one goroutine) or as many as it takes.
type walkWay struct {
	name   string
	scan   func(ctx context.Context, path string) (*Result, error)
	serial bool
	byName bool
}

func walkWays() []walkWay {
	return []walkWay{
		{name: "bulk", serial: true, scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{workers: 1})
		}},
		{name: "by name", serial: true, byName: true, scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{workers: 1, byName: true})
		}},
		{name: "bulk, failing part-way", serial: true, scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{workers: 1, read: failingBulk(3)})
		}},
		{name: "bulk, unsupported", serial: true, byName: true, scan: func(ctx context.Context, path string,
		) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{workers: 1, read: unsupportedBulk})
		}},
		{name: "bulk, parallel", scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{})
		}},
		{name: "by name, parallel", byName: true, scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{byName: true})
		}},
	}
}

func fixedNow() time.Time { return time.Unix(0, 0) }

// failingBulk fails a bulk listing after it gave after entries, in
// every folder that has more: the walk must list such a folder again
// by name, as if it had never been read in bulk.
func failingBulk(after int) bulkReader {
	type entry struct {
		name []byte
		st   unix.Stat_t
		full bool
	}

	return func(fd int, buf []byte, each func(name []byte, st *unix.Stat_t, full bool)) error {
		var all []entry

		err := readBulk(fd, buf, func(name []byte, st *unix.Stat_t, full bool) {
			all = append(all, entry{slices.Clone(name), *st, full})
		})
		if err != nil {
			return err
		}

		for i := range min(after, len(all)) {
			each(all[i].name, &all[i].st, all[i].full)
		}

		if len(all) > after {
			return unix.EIO
		}

		return nil
	}
}

// unsupportedBulk is a filesystem that does not list in bulk.
func unsupportedBulk(int, []byte, func(name []byte, st *unix.Stat_t, full bool)) error {
	return unix.ENOTSUP
}

// sameAnswers walks root every way and compares each with the walk as
// it was. crossLinks: the tree has files with several names in several
// folders, which folder counts them depends on the order of the walk,
// so only walks in one goroutine are compared in full. It returns the
// tree as the walk as it was measured it. built, when given, is what
// the generator made of the entries it gave an access control list.
//
// The walk as it was opened a folder it handed to another goroutine by
// its path, which the system refuses past 1024 bytes: such a folder
// was measured when the same goroutine went on into it, and marked
// unreadable ("file name too long") when another took it, by chance.
// This walk opens every folder relative to its parent, and gives the
// first answer always: in parallel, it is compared with the walk as it
// was in one goroutine, and with the walk as it was in parallel only
// where no path is that long.
//
// The one other difference is admitted (docs/ARCHITECTURE.md): an
// entry lstat is refused (EACCES) by its access control list, which the
// bulk listing describes all the same. The walk as it was listed it as
// unreadable, a leaf; this one measures it, and walks into it when it
// is a folder. The comparison holds it to that, and no wider: the two
// walks must match everywhere but at such entries (each must be one
// lstat is refused) and below them, in the totals above them, and in
// which name of a file with several counts it when one is below them.
// Then those entries' lists lose the denials of reading and keep the
// rest (a denial of listing or searching stays), and the walk as it
// was, measuring the same tree, must give what this one gave, field for
// field: the truth.
func sameAnswers(t *testing.T, root string, crossLinks bool, made ...*genTree) (*node, map[string]bool) {
	t.Helper()

	ctx := t.Context()

	legacy, err := legacyScan(ctx, root, nil, fixedNow, 0)
	require.NoError(t, err)

	legacyParallel, err := legacyScan(ctx, root, nil, fixedNow, -1)
	require.NoError(t, err)

	c := comparison{
		t: t, root: root, crossLinks: crossLinks,
		want: legacyNode(legacy.Root), wantParallel: legacyNode(legacyParallel.Root),
		denied: map[string]bool{},
	}
	c.wantJSON, c.wantText = legacyReport(t, legacy, reportDepth)
	c.parallelJSON, c.parallelText = legacyReport(t, legacyParallel, reportDepth)

	ways := walkWays()
	all := make([]walked, 0, len(ways))

	for _, way := range ways {
		all = append(all, c.walk(way))
	}

	var fs unix.Statfs_t

	require.NoError(t, unix.Statfs(root, &fs))

	if len(c.denied) == 0 || fs.Flags&unix.MNT_RDONLY != 0 {
		return c.want, c.denied // nothing excepted, or a volume whose lists cannot be taken off
	}

	c.rules = map[string]string{}

	for _, tr := range made {
		asBuilt(t, root, all[0].got, c.denied, tr.built)
		maps.Copy(c.rules, tr.rules)
	}

	c.toTheTruth(all)

	return c.want, c.denied
}

// comparison is what sameAnswers compares with: the walk as it was, in
// one goroutine and in many, and its reports.
type comparison struct {
	t                          *testing.T
	root                       string
	crossLinks                 bool
	want, wantParallel         *node
	wantJSON, wantText         string
	parallelJSON, parallelText string
	// denied are the entries lstat is refused, found below the
	// excepted ones.
	denied map[string]bool
	// rules are the access control lists of the generator, by path.
	rules map[string]string
}

// walked is one way's tree and reports.
type walked struct {
	way        walkWay
	got        *node
	json, text string
	excepted   bool
}

// walk measures the tree one way and compares it with the walk as it
// was: in full where nothing is excepted, everywhere else otherwise.
func (c *comparison) walk(way walkWay) walked {
	t := c.t
	t.Helper()

	res, err := way.scan(t.Context(), c.root)
	require.NoError(t, err, way.name)

	got := nodeOf(res.Root)
	gotJSON, gotText := newReport(t, res)

	excepted, linked := exceptions(c.want, got, c.root)
	if way.byName {
		require.Empty(t, excepted, way.name+": listed by name, as the walk as it was")
	}

	for p := range excepted {
		deniedBelow(got, c.root, p, c.denied)

		// The rule is that wide and no wider: an entry is excused only
		// when lstat is refused it.
		require.True(t, c.denied[p], "%s: %s differs, and lstat is not refused it", way.name, p)
	}

	// Everywhere else, the same; in parallel, with files of several
	// names in several folders, but for which name counts them.
	if way.serial || !c.crossLinks {
		var diffs []string

		compareExcept(&diffs, c.root, c.want, got, excepted, linked)
		require.Empty(t, diffs, way.name)
	}

	w := walked{way, got, gotJSON, gotText, len(excepted) > 0}

	switch {
	case w.excepted:
	case way.serial:
		sameTree(t, way.name, c.root, c.want, got)
		sameReports(t, way.name, c.wantJSON, c.wantText, gotJSON, gotText)
	case !c.crossLinks:
		serial := way.name + " (to the walk as it was in one goroutine)"
		sameTree(t, serial, c.root, c.want, got)
		sameReports(t, serial, c.wantJSON, c.wantText, gotJSON, gotText)

		if !longPaths(c.want, c.root) {
			sameTree(t, way.name, c.root, c.wantParallel, got)
			sameReports(t, way.name, c.parallelJSON, c.parallelText, gotJSON, gotText)
		}
	default:
		sameTotals(t, way.name, c.want, got)
	}

	return w
}

// toTheTruth takes off the entries lstat was refused the denials of
// reading their attributes, their extended attributes and their list,
// and nothing else of their lists (a denial of listing or searching a
// folder stays, and the walk as it was meets it, as the new one did),
// measures the tree again as it was, and holds every way that measured
// those entries to it, field for field.
//
// chmod -a cannot take a right off a list it is denied reading (it
// writes an empty list back): each list is taken off whole, and what
// was left of it given again.
func (c *comparison) toTheTruth(all []walked) {
	t := c.t
	t.Helper()

	for _, p := range slices.Sorted(maps.Keys(c.denied)) {
		out, err := exec.CommandContext(t.Context(), "/bin/chmod", "-N", p).CombinedOutput()
		require.NoError(t, err, "%s", out)

		if rest := withoutReading(c.rules[p]); rest != "" {
			out, err := exec.CommandContext(t.Context(), "/bin/chmod", "+a", "everyone "+rest, p).CombinedOutput()
			require.NoError(t, err, "%s", out)
		}

		var st unix.Stat_t

		require.NoError(t, unix.Lstat(p, &st), "%s: lstat refused it still", p)
	}

	truth, err := legacyScan(t.Context(), c.root, nil, fixedNow, 0)
	require.NoError(t, err)

	truthJSON, truthText := legacyReport(t, truth, reportDepth)
	truthNode := legacyNode(truth.Root)

	for _, w := range all {
		switch {
		case !w.excepted || w.way.name == "bulk, failing part-way":
			// Matched the walk as it was, or listed some folders by name.
		case w.way.serial || !c.crossLinks:
			sameTree(t, w.way.name+" (to the truth)", c.root, truthNode, w.got)
			sameReports(t, w.way.name+" (to the truth)", truthJSON, truthText, w.json, w.text)
		default:
			sameTotals(t, w.way.name+" (to the truth)", truthNode, w.got)
		}
	}
}

// withoutReading is a rule of chmod +a ("deny list,readattr") without the
// rights lstat needs; "" when nothing denying is left.
func withoutReading(rule string) string {
	verb, rights, ok := strings.Cut(rule, " ")
	if !ok || verb != "deny" {
		return ""
	}

	kept := slices.DeleteFunc(strings.Split(rights, ","), func(r string) bool {
		return r == "readattr" || r == "readextattr" || r == "readsecurity"
	})

	if len(kept) == 0 {
		return ""
	}

	return "deny " + strings.Join(kept, ",")
}

// exceptions are the entries the walk as it was listed as unreadable and
// the new one measured (by their paths), and the files of several names
// measured below them, by device and inode.
func exceptions(want, got *node, path string) (map[string]bool, map[[2]uint64]bool) {
	excepted, linked := map[string]bool{}, map[[2]uint64]bool{}

	var walk func(w, g *node, path string)

	walk = func(w, g *node, path string) {
		for _, f := range w.Files {
			if f.Flags&fileUnread == 0 {
				continue
			}

			gf := slices.IndexFunc(g.Files, func(x namedFile) bool { return x.Name == f.Name })
			gd := slices.IndexFunc(g.Dirs, func(x *node) bool { return x.Name == f.Name })

			switch {
			case gf >= 0 && g.Files[gf].Flags&fileUnread == 0:
				excepted[path+"/"+f.Name] = true
				linked[[2]uint64{g.Dev, g.Files[gf].Ino}] = true
			case gd >= 0:
				excepted[path+"/"+f.Name] = true

				filesBelow(g.Dirs[gd], linked)
			}
		}

		for _, d := range w.Dirs {
			if i := slices.IndexFunc(g.Dirs, func(x *node) bool { return x.Name == d.Name }); i >= 0 {
				walk(d, g.Dirs[i], path+"/"+d.Name)
			}
		}
	}

	walk(want, got, path)

	return excepted, linked
}

func filesBelow(n *node, linked map[[2]uint64]bool) {
	for _, f := range n.Files {
		linked[[2]uint64{n.Dev, f.Ino}] = true
	}

	for _, d := range n.Dirs {
		filesBelow(d, linked)
	}
}

// deniedBelow adds to denied the entries at or below the excepted path
// p of the tree got that lstat is refused.
func deniedBelow(got *node, root, p string, denied map[string]bool) {
	var st unix.Stat_t

	if errors.Is(unix.Lstat(p, &st), unix.EACCES) {
		denied[p] = true
	}

	n := nodeAt(got, root, p)
	if n == nil {
		return
	}

	for _, f := range n.Files {
		if f.Flags&fileUnread == 0 && errors.Is(unix.Lstat(p+"/"+f.Name, &st), unix.EACCES) {
			denied[p+"/"+f.Name] = true
		}
	}

	for _, d := range n.Dirs {
		deniedBelow(got, root, p+"/"+d.Name, denied)
	}
}

// nodeAt is the folder of the tree at path, or nil.
func nodeAt(n *node, root, path string) *node {
	rel, ok := strings.CutPrefix(path, root)
	if !ok {
		return nil
	}

	for name := range strings.SplitSeq(strings.TrimPrefix(rel, "/"), "/") {
		if name == "" {
			continue
		}

		i := slices.IndexFunc(n.Dirs, func(x *node) bool { return x.Name == name })
		if i < 0 {
			return nil
		}

		n = n.Dirs[i]
	}

	return n
}

// compareExcept lists the differences of two trees but at the excepted
// entries and below them, in the totals of the folders above them, and
// in whether a file of several names is counted where it is, when one
// of its names is below them.
func compareExcept(diffs *[]string, path string, want, got *node, excepted map[string]bool,
	linked map[[2]uint64]bool,
) {
	field := func(name string, a, b any) {
		if a != b {
			*diffs = append(*diffs, fmt.Sprintf("%s: %s %v, want %v", path, name, b, a))
		}
	}

	above := false

	for p := range excepted {
		above = above || strings.HasPrefix(p, path+"/")
	}

	field("name", want.Name, got.Name)
	field("dev", want.Dev, got.Dev)
	field("ino", want.Ino, got.Ino)
	field("born", want.Born, got.Born)
	field("modified", want.Modified, got.Modified)
	field("flags", want.Flags&^flagHoldsMount, got.Flags&^flagHoldsMount)
	field("note", want.Note, got.Note)
	field("linked to its parent", want.linked, got.linked)

	if !above && len(linked) == 0 {
		field("size", want.Size, got.Size)
		field("items", want.Items, got.Items)
		field("unread", want.Unread, got.Unread)
		field("flags", want.Flags, got.Flags)
	}

	keep := func(name string) bool { return !excepted[path+"/"+name] }
	wantFiles := slices.DeleteFunc(slices.Clone(want.Files), func(f namedFile) bool { return !keep(f.Name) })
	gotFiles := slices.DeleteFunc(slices.Clone(got.Files), func(f namedFile) bool { return !keep(f.Name) })
	wantDirs := slices.DeleteFunc(slices.Clone(want.Dirs), func(d *node) bool { return !keep(d.Name) })
	gotDirs := slices.DeleteFunc(slices.Clone(got.Dirs), func(d *node) bool { return !keep(d.Name) })

	field("files", len(wantFiles), len(gotFiles))
	field("folders", len(wantDirs), len(gotDirs))

	for i := range min(len(wantFiles), len(gotFiles)) {
		w, g := wantFiles[i], gotFiles[i]
		if linked[[2]uint64{got.Dev, g.Ino}] {
			w.Flags &^= fileShared
			g.Flags &^= fileShared
		}

		if w != g {
			*diffs = append(*diffs, fmt.Sprintf("%s: file %+v, want %+v", path, g, w))
		}
	}

	for i := range min(len(wantDirs), len(gotDirs)) {
		compareExcept(diffs, path+"/"+wantDirs[i].Name, wantDirs[i], gotDirs[i], excepted, linked)
	}
}

// builtEntry is what the generator made at a path: a file of a length,
// or a folder of files of their lengths.
type builtEntry struct {
	dir      bool
	length   int64
	children map[string]int64
	// rule is the access control list the folder was given.
	rule string
}

// asBuilt holds each entry lstat was refused, of those the generator
// made, to what it made: its kind, its length, its files.
func asBuilt(t *testing.T, root string, got *node, denied map[string]bool, built map[string]builtEntry) {
	t.Helper()

	for p, b := range built {
		if !denied[p] {
			continue
		}

		parent := nodeAt(got, root, filepath.Dir(p))
		require.NotNil(t, parent, p)

		name := filepath.Base(p)

		if !b.dir {
			i := slices.IndexFunc(parent.Files, func(f namedFile) bool { return f.Name == name })
			require.GreaterOrEqual(t, i, 0, "%s: measured, as a file", p)
			assert.Equal(t, b.length, parent.Files[i].Length, p)
			assert.Equal(t, kindFile, parent.Files[i].Kind, p)
			assert.Zero(t, parent.Files[i].Flags&fileUnread, p)

			continue
		}

		i := slices.IndexFunc(parent.Dirs, func(d *node) bool { return d.Name == name })
		require.GreaterOrEqual(t, i, 0, "%s: measured, as a folder", p)

		dir := parent.Dirs[i]

		switch {
		case strings.Contains(b.rule, "list"):
			// Its list denies listing it: as unreadable as it was.
			assert.NotZero(t, dir.Flags&flagDenied, p)
			assert.Empty(t, dir.Files, p)
		case strings.Contains(b.rule, "search"):
			// Listed, and its entries refused one by one.
			assert.Len(t, dir.Files, len(b.children), p)

			for _, f := range dir.Files {
				assert.NotZero(t, f.Flags&fileUnread, p+"/"+f.Name)
			}
		default:
			children := map[string]int64{}
			for _, f := range dir.Files {
				children[f.Name] = f.Length
			}

			assert.Equal(t, b.children, children, p)
		}
	}
}

// reportDepth is how deep the reports compared go: all the way.
const reportDepth = 1000

// newReport writes the tree of a scan as the report does: the JSON's
// tree and the text.
func newReport(t *testing.T, res *Result) (string, string) {
	t.Helper()

	var j, txt bytes.Buffer

	enc := json.NewEncoder(&j)
	enc.SetIndent("", "  ")
	require.NoError(t, enc.Encode(entry(res.Path, res.Root, reportDepth)))

	text(&txt, res.Root, res.Root.Size, reportDepth, "")

	return j.String(), txt.String()
}

// longPaths reports whether a folder of the tree has a path longer
// than the system resolves at once.
func longPaths(n *node, path string) bool {
	if len(path) >= pathMax {
		return true
	}

	return slices.ContainsFunc(n.Dirs, func(c *node) bool { return longPaths(c, path+"/"+c.Name) })
}

// sameTree compares two measured trees, and lists the differences.
func sameTree(t *testing.T, way, root string, want, got *node) {
	t.Helper()

	var diffs []string

	compareNodes(&diffs, root, want, got)

	if len(diffs) > 0 {
		t.Errorf("%s: %d differences, the first:\n%s", way, len(diffs), strings.Join(diffs[:min(len(diffs), 20)], "\n"))
	}
}

// sameReports compares the reports to the byte.
func sameReports(t *testing.T, way, wantJSON, wantText, gotJSON, gotText string) {
	t.Helper()

	require.Equal(t, wantJSON, gotJSON, way+": JSON report") //nolint:testifylint // to the byte, not as JSON
	require.Equal(t, wantText, gotText, way+": text report")
}

// sameTotals compares what does not depend on the order of the walk.
func sameTotals(t *testing.T, way string, want, got *node) {
	t.Helper()

	require.Equal(t, want.Size, got.Size, way+": size")
	require.Equal(t, want.Items, got.Items, way+": items")
	require.Equal(t, want.Unread, got.Unread, way+": unread")
}

// node is a measured folder as the screen can browse it, whichever
// walk measured it: every value of the folder, its files by name and
// its folders, each list in the order of the names.
type node struct {
	Name                                string
	Size, Items, Unread, Born, Modified int64
	Dev, Ino                            uint64
	Flags                               uint8
	Note                                string
	Files                               []namedFile
	Dirs                                []*node
	linked                              bool
}

// namedFile is a file with its name and every value it holds.
type namedFile struct {
	Name                         string
	Size, Born, Modified, Length int64
	Ino                          uint64
	Type                         os.FileMode
	Kind, Flags                  uint8
}

// nodeOf is a folder of the new walk.
func nodeOf(d *Dir) *node {
	n := &node{
		Name: d.Name, Size: d.Size, Items: d.Items, Unread: d.Unread, Born: d.Born, Modified: d.Modified,
		Dev: d.Dev, Ino: d.Ino, Flags: d.Flags, Note: d.Note(), linked: true,
	}

	for i := range d.Files {
		f := &d.Files[i]
		n.Files = append(n.Files, namedFile{
			Name: d.FileName(f), Size: f.Size, Born: f.Born, Modified: f.Modified, Length: f.Length,
			Ino: f.Ino, Type: f.Type(), Kind: f.Kind(), Flags: f.Flags,
		})
	}

	for _, c := range d.Dirs {
		child := nodeOf(c)
		child.linked = c.Parent == d
		n.Dirs = append(n.Dirs, child)
	}

	sorted(n)

	return n
}

// legacyNode is a folder of the walk as it was.
func legacyNode(d *legacyDir) *node {
	n := &node{
		Name: d.Name, Size: d.Size, Items: d.Items, Unread: d.Unread, Born: d.Born, Modified: d.Modified,
		Dev: d.Dev, Ino: d.Ino, Flags: d.Flags, Note: d.Note, linked: true,
	}

	for _, f := range d.Files {
		n.Files = append(n.Files, namedFile{
			Name: f.Name, Size: f.Size, Born: f.Born, Modified: f.Modified, Length: f.Length,
			Ino: f.Ino, Type: f.Type, Kind: f.Kind, Flags: f.Flags,
		})
	}

	for _, c := range d.Dirs {
		child := legacyNode(c)
		child.linked = c.Parent == d
		n.Dirs = append(n.Dirs, child)
	}

	sorted(n)

	return n
}

func sorted(n *node) {
	slices.SortFunc(n.Files, func(a, b namedFile) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortFunc(n.Dirs, func(a, b *node) int { return cmp.Compare(a.Name, b.Name) })
}

// compareNodes lists every difference between two measured folders.
func compareNodes(diffs *[]string, path string, want, got *node) {
	field := func(name string, a, b any) {
		if a != b {
			*diffs = append(*diffs, fmt.Sprintf("%s: %s %v, want %v", path, name, b, a))
		}
	}

	field("name", want.Name, got.Name)
	field("size", want.Size, got.Size)
	field("items", want.Items, got.Items)
	field("unread", want.Unread, got.Unread)
	field("dev", want.Dev, got.Dev)
	field("ino", want.Ino, got.Ino)
	field("born", want.Born, got.Born)
	field("modified", want.Modified, got.Modified)
	field("flags", want.Flags, got.Flags)
	field("note", want.Note, got.Note)
	field("linked to its parent", want.linked, got.linked)
	field("files", len(want.Files), len(got.Files))
	field("folders", len(want.Dirs), len(got.Dirs))

	for i := range min(len(want.Files), len(got.Files)) {
		if want.Files[i] != got.Files[i] {
			*diffs = append(*diffs, fmt.Sprintf("%s: file %+v, want %+v", path, got.Files[i], want.Files[i]))
		}
	}

	for i := range min(len(want.Dirs), len(got.Dirs)) {
		compareNodes(diffs, path+"/"+want.Dirs[i].Name, want.Dirs[i], got.Dirs[i])
	}
}

// The trees.

// genTree writes a tree from a seed. It holds files of every kind and
// size, names in both Unicode normalisations, links symbolic and hard,
// sparse, compressed and cloned files, resource forks, folders that
// cannot be read in full or in part, locked and hidden entries, dates
// before 1970, and folders of more entries than one bulk call returns.
type genTree struct {
	t       *testing.T
	r       *rand.Rand
	root    string
	outside string
	files   []string
	cross   bool
	// small keeps sizes down, for a volume of a disk image.
	small bool
	// locked, closed and listed (with an access control list) are
	// undone before the temporary folder goes.
	locked []string
	closed []string
	listed []string
	// made counts the access control lists set, by kind; built is what
	// was made at the paths of acls.
	made  map[string]int
	built map[string]builtEntry
	// rules are the access control lists set, by path.
	rules map[string]string
}

// The access control lists a generated tree sets, as chmod +a takes
// them, each for everyone: those that deny reading what lstat reads
// (the attributes, the extended attributes, the list itself), alone
// and together, those that deny listing or searching a folder, and
// those that change nothing of a measure, as the home folder's own
// (deny delete).
var (
	fileACLs = []string{
		"deny readattr", "deny readextattr", "deny readsecurity", "deny readattr,readextattr",
		"deny readextattr,readsecurity", "deny readattr,readextattr,readsecurity", "deny delete",
		"deny delete,writeattr", "allow read",
	}
	folderACLs = append(slices.Clone(fileACLs), "deny list", "deny search", "deny list,search",
		"deny add_file,delete_child", "deny delete,file_inherit,directory_inherit", "deny list,readattr",
		"deny search,readsecurity")
)

// acl gives p an access control list of everyone: rule, by chmod +a.
func (tr *genTree) acl(p, rule, kind string) {
	out, err := exec.CommandContext(tr.t.Context(), "/bin/chmod", "+a", "everyone "+rule, p).CombinedOutput()
	if err != nil {
		require.True(tr.t, tr.small, "chmod +a %q %s: %v: %s", rule, p, err, out) // FAT has none

		return
	}

	tr.listed = append(tr.listed, p)
	tr.rules[p] = rule
	tr.made[kind+": "+rule]++
}

// acls makes a folder of one file and one folder (with a file inside)
// for every access control list there is, so that each tree meets
// them all.
func (tr *genTree) acls(dir string) {
	base := filepath.Join(dir, "acl")
	require.NoError(tr.t, os.Mkdir(base, 0o755))

	for i, rule := range fileACLs {
		p := filepath.Join(base, "f"+strconv.Itoa(i))
		size := tr.size()

		if tr.write(p, size) {
			tr.built[p] = builtEntry{length: int64(size)}
			tr.acl(p, rule, "file")
		}
	}

	for i, rule := range folderACLs {
		p := filepath.Join(base, "d"+strconv.Itoa(i))
		require.NoError(tr.t, os.Mkdir(p, 0o755))

		children := map[string]int64{}

		for j := range 1 + i%3 {
			size := tr.size()
			if tr.write(filepath.Join(p, "inside-"+strconv.Itoa(j)), size) {
				children["inside-"+strconv.Itoa(j)] = int64(size)
			}
		}

		tr.built[p] = builtEntry{dir: true, children: children, rule: rule}
		tr.acl(p, rule, "folder")
	}
}

func newTree(t *testing.T, root string, seed uint64, cross bool) *genTree {
	t.Helper()

	tr := &genTree{
		t: t, r: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), root: root, cross: cross,
		made: map[string]int{}, built: map[string]builtEntry{}, rules: map[string]string{},
	}
	tr.outside = t.TempDir()

	t.Cleanup(tr.undo)

	return tr
}

// undo opens what was closed and unlocks what was locked, so that the
// temporary folder can be removed.
func (tr *genTree) undo() {
	// A locked folder cannot be opened, nor what is in a closed one
	// unlocked: as many times over as folders can nest.
	for range 8 {
		for _, p := range tr.locked {
			_ = unix.Chflags(p, 0)
		}

		for _, p := range slices.Backward(tr.closed) {
			_ = os.Chmod(p, 0o755)
		}

		if len(tr.listed) > 0 {
			_ = exec.CommandContext(context.Background(), "/bin/chmod", append([]string{"-N"}, tr.listed...)...).Run()
		}
	}
}

// names a folder may hold: plain, spaced, accented in both forms,
// with emoji, a line feed, leading dots, and long.
func (tr *genTree) name(i int) string {
	bases := []string{
		"file", "Read Me", "café", "café", "Ångström", "Ångström",
		"日本語", //nolint:gosmopolitan // names in any script
		"😀 smile", "line\nfeed", ".hidden", "..dots", "x", "UPPER", "upper",
		"ﬁ ligature", "Ω ohm", "Ω omega", "%2F escaped", "tab\there", "trailing ",
	}

	base := bases[tr.r.IntN(len(bases))]
	if tr.r.IntN(12) == 0 {
		base = strings.Repeat("long-name-", 25)[:150+tr.r.IntN(80)]
	}

	// At times the number of the entry before: names that differ only
	// in spelling (é in one or two characters, letter case) meet.
	if i > 0 && tr.r.IntN(5) == 0 {
		i--
	}

	return base + "-" + strconv.Itoa(i)
}

// size of a file: often none or small, sometimes a few blocks, rarely
// a megabyte.
func (tr *genTree) size() int {
	if tr.small {
		return tr.r.IntN(9000)
	}

	switch tr.r.IntN(10) {
	case 0:
		return 0
	case 1, 2, 3, 4:
		return tr.r.IntN(5000)
	case 5, 6, 7, 8:
		return 4096*tr.r.IntN(8) + tr.r.IntN(2)
	default:
		return 1 << 20
	}
}

// when is a date to set: now, the past, before 1970, with nanoseconds.
func (tr *genTree) when() time.Time {
	switch tr.r.IntN(4) {
	case 0:
		return time.Unix(-int64(tr.r.IntN(1e9)), int64(tr.r.IntN(1e9)))
	case 1:
		return time.Unix(int64(tr.r.IntN(2e9)), 0)
	default:
		return time.Unix(int64(tr.r.IntN(2e9)), int64(tr.r.IntN(1e9)))
	}
}

func (tr *genTree) write(path string, size int) bool {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(tr.r.Uint32())
	}

	// A name the filesystem refuses (a line feed on FAT), or one it
	// holds already in another spelling, is passed over.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return false
	}

	_, err = f.Write(data)
	closed := f.Close()

	if tr.small && err != nil {
		return false // a small volume full
	}

	require.NoError(tr.t, err)
	require.NoError(tr.t, closed)

	tr.files = append(tr.files, path)

	return true
}

// folder fills dir, then the folders it made, down to depth.
func (tr *genTree) folder(dir string, depth int) {
	n := tr.r.IntN(12)
	if tr.r.IntN(40) == 0 {
		n = 700 + tr.r.IntN(800) // more than one bulk call returns
	}

	for i := range n {
		tr.entry(dir, i)
	}

	subs := 0
	if depth > 0 {
		subs = tr.r.IntN(5)
	}

	var made []string

	for i := range subs {
		sub := filepath.Join(dir, tr.name(1000+i))

		if os.Mkdir(sub, 0o755) != nil {
			continue // a name refused, or there in another spelling
		}

		made = append(made, sub)
	}

	for _, sub := range made {
		tr.folder(sub, depth-1)
	}

	for _, sub := range made {
		tr.special(sub)
	}

	tr.date(dir)
}

// entry makes one entry of a folder, of some kind.
//
//nolint:cyclop // one case a kind
func (tr *genTree) entry(dir string, i int) {
	p := filepath.Join(dir, tr.name(i))

	switch k := tr.r.IntN(100); {
	case k < 60:
		if tr.write(p, tr.size()) {
			tr.date(p)
		}
	case k < 66:
		tr.symlink(p)
	case k < 72:
		tr.hardLink(dir, p)
	case k < 75:
		tr.sparse(p)
	case k < 78:
		tr.clone(p)
	case k < 81:
		tr.fork(p)
	case k < 83:
		if err := unix.Mkfifo(p, 0o644); err == nil {
			tr.date(p)
		}
	case k < 85:
		tr.socket(p)
	case k < 88:
		tr.flagged(p)
	case k < 90:
		if tr.write(p, tr.size()) {
			tr.acl(p, fileACLs[tr.r.IntN(len(fileACLs))], "file")
		}
	default:
		if tr.write(p, tr.r.IntN(100)) {
			tr.date(p)
		}
	}
}

func (tr *genTree) date(p string) {
	when := tr.when()
	_ = unix.Lutimes(p, []unix.Timeval{unix.NsecToTimeval(when.UnixNano()), unix.NsecToTimeval(when.UnixNano())})

	// The time of creation, which the engine's stamp holds, set too.
	if tr.r.IntN(2) == 0 {
		born := tr.when()
		ts := unix.NsecToTimespec(born.UnixNano())
		list := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_CRTIME}
		buf := unsafe.Slice((*byte)(unsafe.Pointer(&ts)), unsafe.Sizeof(ts))
		_ = unix.Setattrlist(p, &list, buf, unix.FSOPT_NOFOLLOW)
	}
}

func (tr *genTree) symlink(p string) {
	targets := []string{"file-0", "..", "/etc/hosts", "nowhere", filepath.Base(p), "/"}
	if len(tr.files) > 0 {
		targets = append(targets, tr.files[tr.r.IntN(len(tr.files))])
	}

	_ = os.Symlink(targets[tr.r.IntN(len(targets))], p)
}

// hardLink gives a file a second name: in the same folder, in another
// (with cross), or outside the tree.
func (tr *genTree) hardLink(dir, p string) {
	var from string

	switch k := tr.r.IntN(3); {
	case k == 0 || len(tr.files) == 0:
		from = filepath.Join(tr.outside, strconv.Itoa(tr.r.Int()))
		if !tr.write(from, tr.size()) {
			return
		}

		tr.files = tr.files[:len(tr.files)-1]
	case k == 1 && tr.cross:
		from = tr.files[tr.r.IntN(len(tr.files))]
	default:
		local := filepath.Join(dir, "linked-"+strconv.Itoa(tr.r.Int()))
		if !tr.write(local, tr.size()) {
			return
		}

		from = local
	}

	if os.Link(from, p) == nil {
		tr.locked = append(tr.locked, p)
	}
}

// sparse is a file of a large length with little allocated.
func (tr *genTree) sparse(p string) {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}

	end := 1 << 30
	if tr.small {
		end = 1 << 20 // FAT has no sparse files
	}

	_, _ = f.WriteAt([]byte("end"), int64(1+tr.r.IntN(end)))
	_ = f.Close()
}

// clone is a copy that shares the blocks of its original (APFS).
func (tr *genTree) clone(p string) {
	if len(tr.files) == 0 {
		return
	}

	// A clone keeps the flags of its original, a lock too.
	if unix.Clonefile(tr.files[tr.r.IntN(len(tr.files))], p, unix.CLONE_NOFOLLOW) == nil {
		tr.locked = append(tr.locked, p)
	}
}

// fork is a file with a resource fork and other extended attributes.
func (tr *genTree) fork(p string) {
	if !tr.write(p, tr.r.IntN(3000)) {
		return
	}

	_ = unix.Setxattr(p, "com.apple.ResourceFork", bytes.Repeat([]byte{7}, 1+tr.r.IntN(100000)), 0)
	_ = unix.Setxattr(p, "org.example.large", bytes.Repeat([]byte{9}, 1+tr.r.IntN(10000)), 0)

	// The marks macOS puts on what was downloaded, and on what an
	// application wrote, which guard opening the file, not reading it.
	if unix.Setxattr(p, "com.apple.quarantine", []byte("0081;676f6f64;Safari;"), 0) == nil {
		tr.made["quarantined file"]++
	}

	if unix.Setxattr(p, "com.apple.provenance", []byte{1, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0}, 0) == nil {
		tr.made["file with a provenance"]++
	}
}

// socket leaves a Unix socket in the folder.
func (tr *genTree) socket(p string) {
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	require.NoError(tr.t, err)

	defer func() { _ = unix.Close(fd) }()

	// A socket's path is short: bound from its folder.
	dirFd, err := unix.Open(filepath.Dir(p), unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return
	}

	defer func() { _ = unix.Close(dirFd) }()

	cwd, _ := os.Getwd()

	if unix.Fchdir(dirFd) == nil {
		_ = unix.Bind(fd, &unix.SockaddrUnix{Name: "s" + strconv.Itoa(tr.r.IntN(1e6))})
		_ = os.Chdir(cwd)
	}
}

// flagged is a file or folder locked (uchg) or hidden.
func (tr *genTree) flagged(p string) {
	if !tr.write(p, tr.size()) {
		return
	}

	flags := []int{unix.UF_IMMUTABLE, unix.UF_HIDDEN, unix.UF_NODUMP, unix.UF_IMMUTABLE | unix.UF_HIDDEN}
	if unix.Chflags(p, flags[tr.r.IntN(len(flags))]) == nil {
		tr.locked = append(tr.locked, p)
	}
}

// special makes a folder something else at times: closed to everyone,
// listable but not searchable, searchable but not listable, locked, or
// a compressed copy of a few files.
func (tr *genTree) special(dir string) {
	switch tr.r.IntN(20) {
	case 0:
		tr.close(dir, 0o000)
	case 1:
		tr.close(dir, 0o444)
	case 2:
		tr.close(dir, 0o111)
	case 3:
		tr.close(dir, 0o644)
	case 4:
		if unix.Chflags(dir, unix.UF_IMMUTABLE) == nil {
			tr.locked = append(tr.locked, dir)
		}
	case 5, 6:
		tr.compressed(dir)
	case 7:
		tr.acl(dir, folderACLs[tr.r.IntN(len(folderACLs))], "folder")
	}
}

func (tr *genTree) close(dir string, mode os.FileMode) {
	if os.Chmod(dir, mode) == nil {
		tr.closed = append(tr.closed, dir)
	}
}

// compressed copies a few compressible files into dir with HFS+
// compression, as ditto does (decmpfs; APFS keeps it).
func (tr *genTree) compressed(dir string) {
	src := filepath.Join(tr.outside, "compress-"+strconv.Itoa(tr.r.Int()))
	require.NoError(tr.t, os.Mkdir(src, 0o755))

	for i := range 1 + tr.r.IntN(4) {
		data := bytes.Repeat([]byte("compressible "), 1+tr.r.IntN(100000))
		require.NoError(tr.t, os.WriteFile(filepath.Join(src, "c"+strconv.Itoa(i)), data, 0o644))
	}

	dst := filepath.Join(dir, "compressed-"+strconv.Itoa(tr.r.IntN(1e6)))

	// A filesystem that cannot compress gets plain copies.
	_ = exec.CommandContext(tr.t.Context(), "/usr/bin/ditto", "--hfsCompression", src, dst).Run()
}

// deep makes a chain of folders whose path is longer than the system
// resolves at once (PATH_MAX, 1024 bytes), each made relative to the
// one above.
func (tr *genTree) deep(dir string) {
	at, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	require.NoError(tr.t, err)

	name := strings.Repeat("d", 200)

	for range 8 {
		require.NoError(tr.t, unix.Mkdirat(at, name, 0o755))

		next, err := unix.Openat(at, name, unix.O_RDONLY|unix.O_DIRECTORY, 0)
		require.NoError(tr.t, err)
		require.NoError(tr.t, unix.Close(at))

		at = next

		f, err := unix.Openat(at, "f", unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY, 0o644)
		require.NoError(tr.t, err)

		_, err = unix.Write(f, make([]byte, tr.size()))
		require.NoError(tr.t, err)
		require.NoError(tr.t, unix.Close(f))
	}

	require.NoError(tr.t, unix.Close(at))
}

// generated writes a tree of the seed into a new folder and returns it.
func generated(t *testing.T, seed uint64, depth int, cross bool) (string, *genTree) {
	t.Helper()

	root := filepath.Join(t.TempDir(), "tree")
	require.NoError(t, os.Mkdir(root, 0o755))

	tr := newTree(t, root, seed, cross)
	tr.acls(root)
	tr.folder(root, depth)

	if seed%3 == 0 {
		tr.deep(root)
	}

	if seed%4 == 2 {
		many := filepath.Join(root, "many")
		require.NoError(t, os.Mkdir(many, 0o755))

		for i := range 700 + tr.r.IntN(800) {
			tr.entry(many, i)
		}
	}

	return root, tr
}

// TestTheBulkWalkGivesTheSameAnswers sweeps generated trees: each the
// same, measured in bulk, by name, in bulk with the listing failing
// part-way or unsupported, in one goroutine or many, as the walk it
// replaced measures it.
func TestTheBulkWalkGivesTheSameAnswers(t *testing.T) {
	// A longer sweep: BROOM_EQUIVALENCE_SEEDS=200.
	seeds := 8
	if n, err := strconv.Atoi(os.Getenv("BROOM_EQUIVALENCE_SEEDS")); err == nil && n > 0 {
		seeds = n
	} else if testing.Short() {
		seeds = 6
	}

	seen := map[string]int{}

	for seed := range uint64(seeds) {
		cross := seed%2 == 1

		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			root, tr := generated(t, seed, 4, cross)
			legacy, denied := sameAnswers(t, root, cross, tr)
			casesOf(legacy, root, seen)

			for p := range denied {
				if b, made := tr.built[p]; made && b.dir {
					seen["a folder lstat is refused, measured"]++
				} else {
					seen["a file lstat is refused, measured"]++
				}
			}

			for kind, n := range tr.made {
				seen[kind] += n
			}
		})
	}

	// The sweep met every case it is there for.
	for _, c := range []string{
		"unreadable folder", "unreadable entry", "hard link counted elsewhere", "symbolic link", "fifo or socket",
		"sparse file", "compressed folder", "path past PATH_MAX", "folder of many entries", "date before 1970",
		"é in one character", "é in two characters", "empty folder",
	} {
		require.Positive(t, seen[c], c)
	}

	for _, rule := range fileACLs {
		require.Positive(t, seen["file: "+rule], "a file with the access control list "+rule)
	}

	require.Positive(t, seen["quarantined file"])
	require.Positive(t, seen["a file lstat is refused, measured"])
	require.Positive(t, seen["a folder lstat is refused, measured"])

	for _, rule := range folderACLs {
		require.Positive(t, seen["folder: "+rule], "a folder with the access control list "+rule)
	}

	t.Logf("cases: %v", seen)
}

// casesOf counts the cases a measured tree holds.
func casesOf(root *node, path string, seen map[string]int) {
	var walk func(d *node, path string)

	walk = func(d *node, path string) {
		count := func(c string, yes bool) {
			if yes {
				seen[c]++
			}
		}

		count("unreadable folder", d.Flags&flagDenied != 0)
		count("path past PATH_MAX", len(path) >= pathMax)
		count("folder of many entries", len(d.Files) > 500)
		count("compressed folder", strings.HasPrefix(d.Name, "compressed-"))
		count("empty folder", len(d.Files)+len(d.Dirs) == 0 && d.Flags&flagDenied == 0)
		count("date before 1970", d.Modified < 0 || d.Born < 0)

		for _, f := range d.Files {
			count("unreadable entry", f.Flags&fileUnread != 0)
			count("hard link counted elsewhere", f.Flags&fileShared != 0)
			count("symbolic link", f.Kind == kindLink)
			count("fifo or socket", f.Kind == kindOther)
			count("sparse file", f.Length > f.Size+(1<<20))
			count("date before 1970", f.Modified < 0 || f.Born < 0)
			count("é in one character", strings.Contains(f.Name, "\u00e9"))
			count("é in two characters", strings.Contains(f.Name, "e\u0301"))
		}

		for _, c := range d.Dirs {
			walk(c, path+"/"+c.Name)
		}
	}

	walk(root, path)
}

// The bulk listing describes each entry as Lstat does, field for
// field, on every kind of entry a generated tree holds.
func TestABulkListingDescribesEachEntryAsLstatDoes(t *testing.T) {
	for seed := range uint64(4) {
		root, _ := generated(t, 100+seed, 3, true)
		listedAsLstat(t, root)
	}
}

// listedAsLstat compares, in every folder below root that can be
// listed, what the bulk listing gives with what Lstat gives.
func listedAsLstat(t *testing.T, root string) {
	t.Helper()

	var full, partial int

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil //nolint:nilerr // a folder that cannot be listed has nothing to compare
		}

		f, p := sameAsLstat(t, path)
		full += f
		partial += p

		return nil
	})
	require.NoError(t, err)
	require.Positive(t, full)
	t.Logf("%d entries described in bulk, %d examined on their own", full, partial)
}

// sameAsLstat lists one folder in bulk and compares each entry it
// describes with Lstat; it returns how many it described, and how
// many it left to be examined on their own.
func sameAsLstat(t *testing.T, dir string) (int, int) {
	t.Helper()

	fd, err := unix.Open(dir, dirFlags, 0)
	if err != nil {
		return 0, 0
	}

	defer func() { _ = unix.Close(fd) }()

	buf := make([]byte, bulkBufSize)

	var (
		names         []string
		full, partial int
	)

	err = readBulk(fd, buf, func(name []byte, st *unix.Stat_t, ok bool) {
		names = append(names, string(name))

		if !ok {
			partial++

			return
		}

		full++

		var want unix.Stat_t

		// The admitted difference: an entry lstat is refused (by its
		// access control list), which the listing describes.
		err := unix.Fstatat(fd, string(name), &want, unix.AT_SYMLINK_NOFOLLOW)
		if errors.Is(err, unix.EACCES) {
			return
		}

		require.NoError(t, err)

		where := filepath.Join(dir, string(name))
		require.Equal(t, want.Dev, st.Dev, where)
		require.Equal(t, want.Ino, st.Ino, where)
		require.Equal(t, want.Mode&unix.S_IFMT, st.Mode, where)
		require.Equal(t, want.Btim, st.Btim, where)
		require.Equal(t, want.Mtim, st.Mtim, where)
		require.Equal(t, want.Blocks, st.Blocks, where)

		if want.Mode&unix.S_IFMT != unix.S_IFDIR {
			require.Equal(t, want.Size, st.Size, where)
			require.Equal(t, want.Nlink, st.Nlink, where)
		}
	})
	if err != nil && full+partial == 0 {
		return 0, 0 // listed by name instead, as the walk does
	}

	require.NoError(t, err, dir)

	// In the order the folder lists its names.
	f, err := os.Open(dir)
	require.NoError(t, err)

	listed, err := f.Readdirnames(-1)
	_ = f.Close()

	if err == nil {
		require.True(t, slices.Equal(listed, names), "%s: listed %q, in bulk %q", dir, listed, names)
	}

	return full, partial
}

// Volumes of other filesystems, mounted inside a tree and measured on
// their own: those that list in bulk and those that do not (FAT,
// ExFAT) give the same answers as the walk as it was.
func TestOtherFilesystemsGiveTheSameAnswers(t *testing.T) {
	dir := t.TempDir()
	root, rootTree := generated(t, 7, 2, true)

	if testing.Short() {
		t.Skip("mounts disk images with hdiutil")
	}

	// APFS is the temporary folder's own; the image is of the kind
	// that tells letter case apart.
	kinds := []string{"Case-sensitive APFS", "HFS+", "ExFAT", "MS-DOS FAT32"}
	trees := make([]*genTree, 0, len(kinds)+1)

	for _, fs := range kinds {
		name := strings.NewReplacer(" ", "", "+", "P", "-", "").Replace(fs)
		image := filepath.Join(dir, name)

		ctx, cancel := context.WithTimeout(t.Context(), hdiutilTimeout)
		out, err := exec.CommandContext(ctx, "/usr/bin/hdiutil", "create", "-size", "200m", "-type", "SPARSE",
			"-fs", fs, "-volname", name, image).CombinedOutput()

		require.NoError(t, ctx.Err(), "hdiutil create took longer than %v", hdiutilTimeout)
		cancel()

		if err != nil {
			t.Skipf("cannot create a disk image: %v: %s", err, out)
		}

		mount := filepath.Join(root, "mounted "+name)
		volAttach(t, image+".sparseimage", mount)

		tr := newTree(t, mount, uint64(len(fs)), true)
		trees = append(trees, tr)
		tr.small = true
		tr.folder(mount, 2)

		t.Run(fs, func(t *testing.T) {
			// In bulk on the two filesystems whose bulk listing gives
			// what Lstat gives; by name on the others.
			inBulk := strings.Contains(fs, "APFS") || strings.Contains(fs, "HFS+")
			require.Equal(t, inBulk, listsInBulk(mount))

			if inBulk {
				listedAsLstat(t, mount)
			}

			sameAnswers(t, mount, true, tr)
		})
	}

	// The tree with the volumes mounted in it: each one a mount point.
	sameAnswers(t, root, true, append(trees, rootTree)...)

	res, err := Scan(t.Context(), root, nil, fixedNow)
	require.NoError(t, err)

	mounts := 0

	for _, d := range res.Root.Dirs {
		if d.Flags&flagMount != 0 {
			mounts++
		}
	}

	require.Equal(t, 4, mounts)
}

// The folders of the system the walk meets when it measures the whole
// disk: firmlinks of the data volume at the root, the volumes mounted
// in /System/Volumes and /Volumes, the devices of /dev. Each folder is
// listed by name, in bulk, and by name again, and not walked: what is
// found there is not recorded anywhere. These folders change on their
// own (a terminal opened makes a device in /dev, a service a file in
// /private/var): only the entries the same in both listings by name
// are compared, and each must be in the listing in bulk, the same.
func TestFoldersOfTheSystemAreListedAsLstatListsThem(t *testing.T) {
	for _, dir := range []string{
		"/", "/System", "/System/Library", "/System/Volumes", "/System/Volumes/Data", "/Volumes", "/dev",
		"/private/var", "/usr", "/usr/bin", "/Library",
	} {
		if _, err := os.Stat(dir); err != nil {
			continue
		}

		before := nodeOf(listOnce(t, dir, true))
		bulk := nodeOf(listOnce(t, dir, false))
		after := nodeOf(listOnce(t, dir, true))

		stable := 0

		for _, f := range before.Files {
			if !slices.Contains(after.Files, f) {
				continue
			}

			stable++

			i := slices.IndexFunc(bulk.Files, func(b namedFile) bool { return b.Name == f.Name })
			require.GreaterOrEqual(t, i, 0, "%s/%s: not in the listing in bulk", dir, f.Name)
			require.Equal(t, f, bulk.Files[i], "%s/%s", dir, f.Name)
		}

		for _, d := range before.Dirs {
			j := slices.IndexFunc(after.Dirs, func(a *node) bool { return a.Name == d.Name })
			if j < 0 || !sameEntry(d, after.Dirs[j]) {
				continue
			}

			stable++

			i := slices.IndexFunc(bulk.Dirs, func(b *node) bool { return b.Name == d.Name })
			require.GreaterOrEqual(t, i, 0, "%s/%s: not in the listing in bulk", dir, d.Name)
			require.True(t, sameEntry(d, bulk.Dirs[i]), "%s/%s: %+v, in bulk %+v", dir, d.Name, d, bulk.Dirs[i])
		}

		require.Positive(t, stable, dir)
	}
}

// sameEntry compares what a listing says of a folder in it: its own
// values, not what is below.
func sameEntry(a, b *node) bool {
	return a.Name == b.Name && a.Size == b.Size && a.Items == b.Items && a.Unread == b.Unread &&
		a.Born == b.Born && a.Modified == b.Modified && a.Dev == b.Dev && a.Ino == b.Ino &&
		a.Flags == b.Flags && a.Note == b.Note
}

// listOnce lists one folder as the walk does, without going down.
func listOnce(t *testing.T, path string, byName bool) *Dir {
	t.Helper()

	var st unix.Stat_t

	require.NoError(t, unix.Lstat(path, &st))

	res := &Result{Root: dirOf(path, nil, &st), Path: path, links: newLinks(), dev: devices{devOf(&st)}}
	res.aliases = firmlinks(path)

	if len(res.aliases) > 0 {
		var data unix.Stat_t
		if unix.Lstat(filepath.Join(path, dataVolume), &data) == nil {
			res.dev = append(res.dev, devOf(&data))
		}
	}

	w := &walker{
		ctx: t.Context(), dev: res.dev, links: res.links, aliases: res.aliases, progress: &Progress{},
		bulk: !byName, read: readBulk, counts: res,
	}
	w.listers.New = func() any { return &lister{} }

	fd, err := unix.Open(path, dirFlags, 0)
	require.NoError(t, err)

	defer func() { _ = unix.Close(fd) }()

	w.list(res.Root, fd, path, w.lister())

	return res.Root
}

// A folder that changes while it is measured: entries added and taken
// away between the listing and the examining of each one. The answer
// depends on when each step ran, so it is not compared with the walk
// as it was; what is checked is that the walk ends, counts each entry
// it kept once, and does not count what it never saw.
func TestAFolderChangingDuringTheWalk(t *testing.T) {
	root := t.TempDir()

	for i := range 3000 {
		envtest.Write(t, filepath.Join(root, "f"+strconv.Itoa(i)), 10)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	go func() {
		for i := 0; ctx.Err() == nil; i++ {
			p := filepath.Join(root, "f"+strconv.Itoa(i%3000))
			_ = os.Remove(p)
			_ = os.WriteFile(p, []byte("again"), 0o644)
		}
	}()

	for range 20 {
		res, err := Scan(t.Context(), root, nil, fixedNow)
		require.NoError(t, err)
		require.LessOrEqual(t, res.Root.Items, int64(3001))
		require.Len(t, res.Root.Files, int(res.Root.Items-1))
	}
}

// pathMax is the longest path the system resolves, MAXPATHLEN of
// <sys/param.h>, its terminating NUL included.
const pathMax = 1024

// A volume mounted with other options than the system's own: read only,
// and with the owners of its files ignored (as an external disk often
// is), measured on its own and inside a tree.
func TestAVolumeMountedOtherwiseGivesTheSameAnswers(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts a disk image with hdiutil")
	}

	dir := t.TempDir()
	image := filepath.Join(dir, "options")

	ctx, cancel := context.WithTimeout(t.Context(), hdiutilTimeout)
	out, err := exec.CommandContext(ctx, "/usr/bin/hdiutil", "create", "-size", "200m", "-type", "SPARSE",
		"-fs", "APFS", "-volname", "options", image).CombinedOutput()

	require.NoError(t, ctx.Err(), "hdiutil create took longer than %v", hdiutilTimeout)
	cancel()

	if err != nil {
		t.Skipf("cannot create a disk image: %v: %s", err, out)
	}

	root, rootTree := generated(t, 11, 1, true)
	mount := filepath.Join(root, "mounted")

	// Filled while it can be written, then mounted again read only.
	detach := volAttach(t, image+".sparseimage", mount)
	tr := newTree(t, mount, 11, true)
	tr.small = true
	tr.acls(mount)
	tr.folder(mount, 2)
	detach()

	volAttach(t, image+".sparseimage", mount, "-readonly", "-owners", "off")

	res, err := Scan(t.Context(), mount, nil, fixedNow)
	require.NoError(t, err)
	require.Positive(t, res.Root.Items)

	sameAnswers(t, mount, true, tr)
	sameAnswers(t, root, true, rootTree, tr)
}
