package dupes

import (
	"cmp"
	"crypto/sha256"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
)

// Result is what one search found.
type Result struct {
	// Options are what the search ran with, folders resolved.
	Options Options
	// Groups are the sets of identical files, the one that frees the
	// most first.
	Groups []*Group
	// Denied are the folders the search was not let into: file
	// permissions, or macOS privacy protection.
	Denied []string
	// Unsearched are the chosen folders that were not searched at all.
	Unsearched []Unsearched
	// Stats count what the search saw and left out.
	Stats Stats
}

// Unsearched is a chosen folder the search did not enter.
type Unsearched struct {
	Path string
	Why  string
}

// Stats count what a search saw and what it left out.
type Stats struct {
	// Files is the number of regular files seen.
	Files int64
	// Compared is how many of them were large enough to compare.
	Compared int64
	// Sampled and Read are the files whose beginning, middle and end,
	// and whose whole content, were read; ReadBytes is how much that was.
	Sampled, Read int64
	ReadBytes     int64
	// Unreadable is the number of files that could not be read.
	Unreadable int64
	// Placeholders is the number of files whose content is not on this
	// Mac. They are never read.
	Placeholders int64
	// Symlinks is the number of symbolic links seen. None is followed.
	Symlinks int64
	// Code is the number of files of program code seen (libraries,
	// executables of other systems). None is compared.
	Code int64
	// HardLinks is the number of extra names of files that were seen
	// under more than one name. They are not duplicates.
	HardLinks int64
	// Skipped counts the folders left out, by reason.
	Skipped map[string]int64
}

// Group is a set of files with identical content.
type Group struct {
	// Size is the length of each copy in bytes.
	Size int64
	// Sum is the SHA-256 of the content.
	Sum [sha256.Size]byte
	// Copies are the files, at least two, ordered by path. Each is a
	// file of its own: names of one file are folded into one copy.
	Copies []*Copy
	// Keep is the index of the copy that stays.
	Keep int
}

// Copy is one file of a group.
type Copy struct {
	Path string
	// Alloc is the allocated size on disk in bytes.
	Alloc int64
	// Born and Modified are the creation and the modification time.
	// Born is zero where the filesystem records none.
	Born, Modified time.Time
	// Links is the number of names the file has. With more than one,
	// moving this name away frees nothing.
	Links uint64
	// Others are other names of the same file the search came across.
	Others []string
	// Stamp is the identity at scan time.
	Stamp core.Stamp
	// marks hashes the Finder tags and comment; zero when there are none.
	marks [sumSize]byte
}

// Frees is what moving the copy away is expected to release. It is
// an estimate: APFS clones share blocks.
func (c *Copy) Frees() int64 {
	if c.Links > 1 {
		return 0
	}

	return c.Alloc
}

// Marked reports whether a copy carries Finder tags or a comment that
// the copy that stays does not have. Moving such a copy away loses
// what it was marked with.
func (g *Group) Marked(c *Copy) bool {
	return c.marks != [sumSize]byte{} && c.marks != g.Keeper().marks
}

// Suggested reports whether a copy is one to offer without the user
// pointing at it: an extra copy, with no other name (moving one name
// of a file frees nothing) and marked like the copy that stays.
func (g *Group) Suggested(c *Copy) bool {
	return c != g.Keeper() && c.Links == 1 && !g.Marked(c)
}

// Keeper is the copy that stays.
func (g *Group) Keeper() *Copy { return g.Copies[g.Keep] }

// Extras are the copies other than the one that stays.
func (g *Group) Extras() []*Copy {
	extras := make([]*Copy, 0, len(g.Copies)-1)

	for i, c := range g.Copies {
		if i != g.Keep {
			extras = append(extras, c)
		}
	}

	return extras
}

// Frees is what moving every extra copy away is expected to release.
func (g *Group) Frees() int64 {
	var total int64

	for _, c := range g.Extras() {
		total += c.Frees()
	}

	return total
}

// Label names the group: by the file name most of its copies share,
// or, when every copy has a name of its own, by that of the copy
// that stays.
func (g *Group) Label() string {
	counts := make(map[string]int)
	for _, c := range g.Copies {
		counts[filepath.Base(c.Path)]++
	}

	best := filepath.Base(g.Keeper().Path)

	for _, c := range g.Copies {
		if name := filepath.Base(c.Path); counts[name] > counts[best] {
			best = name
		}
	}

	return best
}

// Oldest is the index of the copy created first. Where two were
// created at the same moment, or the filesystem records no creation
// time, the one modified first wins, then the one nearest to the top
// of the folder tree, then the first by path.
func (g *Group) Oldest() int { return g.best(older) }

// Newest is the index of the copy created last, with the same ties.
func (g *Group) Newest() int {
	return g.best(func(a, b *Copy) int { return older(b, a) })
}

// In is the index of the oldest copy inside the folder, and whether
// there is one.
func (g *Group) In(folder string) (int, bool) {
	found := -1

	for i, c := range g.Copies {
		if !within(c.Path, folder) {
			continue
		}

		if found < 0 || order(c, g.Copies[found], older) < 0 {
			found = i
		}
	}

	return found, found >= 0
}

func (g *Group) best(by func(a, b *Copy) int) int {
	found := 0

	for i, c := range g.Copies {
		if order(c, g.Copies[found], by) < 0 {
			found = i
		}
	}

	return found
}

// order compares two copies by age first, then by what makes the
// choice the same on every run.
func order(a, b *Copy, age func(a, b *Copy) int) int {
	return cmp.Or(
		age(a, b),
		cmp.Compare(depth(a.Path), depth(b.Path)),
		cmp.Compare(a.Path, b.Path),
	)
}

func older(a, b *Copy) int {
	return cmp.Or(a.Born.Compare(b.Born), a.Modified.Compare(b.Modified))
}

func depth(path string) int { return strings.Count(path, string(filepath.Separator)) }

// within reports whether path is dir or lies below it.
func within(path, dir string) bool {
	if dir == string(filepath.Separator) {
		return true
	}

	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// sortGroups puts the group that frees the most first.
func sortGroups(groups []*Group) {
	slices.SortFunc(groups, func(a, b *Group) int {
		return cmp.Or(
			cmp.Compare(b.Frees(), a.Frees()),
			cmp.Compare(b.Size, a.Size),
			cmp.Compare(a.Copies[0].Path, b.Copies[0].Path),
		)
	})
}

// Totals adds up the groups: the extra copies under the current
// choice of what stays, and what moving them all away would release.
func (r *Result) Totals() (int, int64) {
	var (
		extras int
		frees  int64
	)

	for _, g := range r.Groups {
		extras += len(g.Copies) - 1
		frees += g.Frees()
	}

	return extras, frees
}

// blockSize is the unit of Stat_t.Blocks on every Unix.
const blockSize = 512

// The field types of Stat_t differ between Darwin and Linux, so the
// conversions below are needed on one and redundant on the other.

func devOf(st *unix.Stat_t) uint64 {
	return uint64(st.Dev) //nolint:unconvert,gosec,nolintlint // int32 on Darwin, uint64 on Linux
}

func linksOf(st *unix.Stat_t) uint64 {
	return uint64(st.Nlink) //nolint:unconvert,nolintlint // uint16 on Darwin, uint64 or uint32 on Linux
}

func regular(st *unix.Stat_t) bool {
	return uint32(st.Mode)&unix.S_IFMT == unix.S_IFREG //nolint:unconvert,nolintlint // uint16 on Darwin
}

func isDir(st *unix.Stat_t) bool {
	return uint32(st.Mode)&unix.S_IFMT == unix.S_IFDIR //nolint:unconvert,nolintlint // uint16 on Darwin
}

// stampOf is the identity of a regular file, as the engine takes it:
// which file it is, and its length and modification time, so that a
// file written to since is another one.
func stampOf(st *unix.Stat_t) core.Stamp {
	return core.Stamp{Dev: devOf(st), Ino: st.Ino, Born: bornAt(st), Modified: st.Mtim.Nano(), Size: st.Size}
}
