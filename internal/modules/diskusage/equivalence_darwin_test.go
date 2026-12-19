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
	"fmt"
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
}

func walkWays() []walkWay {
	return []walkWay{
		{name: "bulk", serial: true, scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{workers: 1})
		}},
		{name: "by name", serial: true, scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{workers: 1, byName: true})
		}},
		{name: "bulk, failing part-way", serial: true, scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{workers: 1, read: failingBulk(3)})
		}},
		{name: "bulk, unsupported", serial: true, scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{workers: 1, read: unsupportedBulk})
		}},
		{name: "bulk, parallel", scan: func(ctx context.Context, path string) (*Result, error) {
			return scanWith(ctx, path, nil, fixedNow, walkOptions{})
		}},
		{name: "by name, parallel", scan: func(ctx context.Context, path string) (*Result, error) {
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
	return errBulkUnsupported
}

// legacyWays are the walk as it was: in one goroutine, and as it ran.
func legacySerial(ctx context.Context, path string) (*Result, error) { return legacyScan(ctx, path, 0) }
func legacyParallel(ctx context.Context, path string) (*Result, error) {
	return legacyScan(ctx, path, -1)
}

// sameAnswers walks root every way and compares each with the walk as
// it was. crossLinks: the tree has files with several names in several
// folders, which folder counts them depends on the order of the walk,
// so only walks in one goroutine are compared in full.
//
// The walk as it was opened a folder it handed to another goroutine by
// its path, which the system refuses past 1024 bytes: such a folder
// was measured when the same goroutine went on into it, and marked
// unreadable ("file name too long") when another took it, by chance.
// This walk opens every folder relative to its parent, and gives the
// first answer always: in parallel, it is compared with the walk as it
// was in one goroutine, and with the walk as it was in parallel only
// where no path is that long.
func sameAnswers(t *testing.T, root string, crossLinks bool) *Result {
	t.Helper()

	ctx := t.Context()

	want, err := legacySerial(ctx, root)
	require.NoError(t, err)

	wantParallel, err := legacyParallel(ctx, root)
	require.NoError(t, err)

	for _, way := range walkWays() {
		got, err := way.scan(ctx, root)
		require.NoError(t, err, way.name)

		switch {
		case way.serial:
			sameResult(t, way.name, want, got)
		case !crossLinks:
			sameResult(t, way.name+" (to the walk as it was in one goroutine)", want, got)

			if !longPaths(want) {
				sameResult(t, way.name, wantParallel, got)
			}
		default:
			sameTotals(t, way.name, want, got)
		}
	}

	return want
}

// longPaths reports whether a folder of the tree has a path longer
// than the system resolves at once.
func longPaths(res *Result) bool {
	var long func(d *Dir, path string) bool

	long = func(d *Dir, path string) bool {
		if len(path) >= pathMax {
			return true
		}

		return slices.ContainsFunc(d.Dirs, func(c *Dir) bool { return long(c, path+"/"+c.Name) })
	}

	return long(res.Root, res.Path)
}

// sameResult compares two scans: the tree as the screen browses it,
// and both reports to the byte.
func sameResult(t *testing.T, way string, want, got *Result) {
	t.Helper()

	var diffs []string

	compareDirs(&diffs, want.Path, want.Root, got.Root)

	if len(diffs) > 0 {
		t.Errorf("%s: %d differences, the first:\n%s", way, len(diffs), strings.Join(diffs[:min(len(diffs), 20)], "\n"))

		return
	}

	require.Equal(t, reportOf(t, want, true), reportOf(t, got, true), way+": JSON report")
	require.Equal(t, reportOf(t, want, false), reportOf(t, got, false), way+": text report")
}

// sameTotals compares what does not depend on the order of the walk.
func sameTotals(t *testing.T, way string, want, got *Result) {
	t.Helper()

	require.Equal(t, want.Root.Size, got.Root.Size, way+": size")
	require.Equal(t, want.Root.Items, got.Root.Items, way+": items")
	require.Equal(t, want.Root.Unread, got.Root.Unread, way+": unread")
}

func reportOf(t *testing.T, res *Result, json bool) string {
	t.Helper()

	var out bytes.Buffer

	if json {
		require.NoError(t, reportJSONTo(&out, res, 1000, Volume{}, false, Space{}))
	} else {
		text(&out, res.Root, res.Root.Size, 1000, "")
	}

	return out.String()
}

// compareDirs lists every difference between two measured folders.
func compareDirs(diffs *[]string, path string, want, got *Dir) {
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
	field("note", want.Note(), got.Note())
	field("files", len(want.Files), len(got.Files))
	field("folders", len(want.Dirs), len(got.Dirs))

	wantFiles, gotFiles := namedFiles(want), namedFiles(got)
	for i := range min(len(wantFiles), len(gotFiles)) {
		if wantFiles[i] != gotFiles[i] {
			*diffs = append(*diffs, fmt.Sprintf("%s: file %+v, want %+v", path, gotFiles[i], wantFiles[i]))
		}
	}

	wantDirs, gotDirs := sortedDirs(want), sortedDirs(got)
	for i := range min(len(wantDirs), len(gotDirs)) {
		if gotDirs[i].Parent != got {
			*diffs = append(*diffs, path+"/"+gotDirs[i].Name+": not linked to its parent")
		}

		compareDirs(diffs, path+"/"+wantDirs[i].Name, wantDirs[i], gotDirs[i])
	}
}

// namedFile is a file with its name, and what it holds but where its
// name is kept.
type namedFile struct {
	Name                         string
	Size, Born, Modified, Length int64
	Ino                          uint64
	Type                         os.FileMode
	Kind, Flags                  uint8
}

func namedFiles(d *Dir) []namedFile {
	files := make([]namedFile, 0, len(d.Files))

	for i := range d.Files {
		f := &d.Files[i]
		files = append(files, namedFile{
			Name: d.FileName(f), Size: f.Size, Born: f.Born, Modified: f.Modified, Length: f.Length,
			Ino: f.Ino, Type: f.Type(), Kind: f.Kind(), Flags: f.Flags,
		})
	}

	slices.SortFunc(files, func(a, b namedFile) int { return cmp.Compare(a.Name, b.Name) })

	return files
}

func sortedDirs(d *Dir) []*Dir {
	dirs := slices.Clone(d.Dirs)
	slices.SortFunc(dirs, func(a, b *Dir) int { return cmp.Compare(a.Name, b.Name) })

	return dirs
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
	// locked and closed are undone before the temporary folder goes.
	locked []string
	closed []string
}

func newTree(t *testing.T, root string, seed uint64, cross bool) *genTree {
	t.Helper()

	tr := &genTree{t: t, r: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), root: root, cross: cross}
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
func generated(t *testing.T, seed uint64, depth int, cross bool) string {
	t.Helper()

	root := filepath.Join(t.TempDir(), "tree")
	require.NoError(t, os.Mkdir(root, 0o755))

	tr := newTree(t, root, seed, cross)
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

	return root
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
			res := sameAnswers(t, generated(t, seed, 4, cross), cross)
			casesOf(res, seen)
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

	t.Logf("cases: %v", seen)
}

// casesOf counts the cases a measured tree holds.
func casesOf(res *Result, seen map[string]int) {
	var walk func(d *Dir, path string)

	walk = func(d *Dir, path string) {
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

		for _, f := range namedFiles(d) {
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

	walk(res.Root, res.Path)
}

// The bulk listing describes each entry as Lstat does, field for
// field, on every kind of entry a generated tree holds.
func TestABulkListingDescribesEachEntryAsLstatDoes(t *testing.T) {
	for seed := range uint64(4) {
		listedAsLstat(t, generated(t, 100+seed, 3, true))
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

		require.NoError(t, unix.Fstatat(fd, string(name), &want, unix.AT_SYMLINK_NOFOLLOW))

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
	root := generated(t, 7, 2, true)

	if testing.Short() {
		t.Skip("mounts disk images with hdiutil")
	}

	// APFS is the temporary folder's own; the image is of the kind
	// that tells letter case apart.
	for _, fs := range []string{"Case-sensitive APFS", "HFS+", "ExFAT", "MS-DOS FAT32"} {
		name := strings.NewReplacer(" ", "", "+", "P", "-", "").Replace(fs)
		image := filepath.Join(dir, name)

		out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "create", "-size", "200m", "-type", "SPARSE",
			"-fs", fs, "-volname", name, image).CombinedOutput()
		if err != nil {
			t.Skipf("cannot create a disk image: %v: %s", err, out)
		}

		mount := filepath.Join(root, "mounted "+name)
		volAttach(t, image+".sparseimage", mount)

		tr := newTree(t, mount, uint64(len(fs)), true)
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

			sameAnswers(t, mount, true)
		})
	}

	// The tree with the volumes mounted in it: each one a mount point.
	sameAnswers(t, root, true)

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
// listed once, both ways, and not walked: what is found there is not
// recorded anywhere.
func TestFoldersOfTheSystemAreListedAsLstatListsThem(t *testing.T) {
	for _, dir := range []string{"/", "/System/Volumes", "/System/Volumes/Data", "/Volumes", "/dev", "/private/var"} {
		if _, err := os.Stat(dir); err != nil {
			continue
		}

		bulk, byName := listOnce(t, dir, false), listOnce(t, dir, true)

		var diffs []string

		compareDirs(&diffs, dir, byName, bulk)
		require.Empty(t, diffs, dir)
	}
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
		bulk: !byName, read: readBulk,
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
