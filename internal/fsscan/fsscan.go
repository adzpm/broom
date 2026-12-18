// Package fsscan measures what is on disk without changing it: the
// allocated size of a file or a directory tree, hard links counted
// once, symbolic links never followed, other filesystems never
// entered, unreadable directories counted instead of failing.
package fsscan

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
)

// blockSize is the unit of Stat_t.Blocks on every Unix.
const blockSize = 512

// Usage is what a tree occupies.
type Usage struct {
	// Bytes is the allocated size on disk, hard links counted once.
	Bytes int64
	// Entries is the number of filesystem entries, the top one included.
	Entries int64
	// Denied is the number of directories and entries that could not
	// be read. When it is not zero, Bytes is a lower bound.
	Denied int64
	// Guarded is how many of the Denied macOS privacy protection
	// refused (EPERM), which Full Disk Access lifts. The others file
	// permissions refused (EACCES), which it does not.
	Guarded int64
	// Held is not zero when the tree holds a directory whose entries
	// this process may not remove: another user's, which it may not
	// write to (one a command run with sudo made belongs to root). What
	// it holds stays when the tree is removed. The walk stops asking at
	// the first one, so Held is 0 or 1.
	Held int64
	// TopHeld says that the tree is such a directory itself. It cannot
	// be moved to another folder either: a move rewrites its link to
	// its parent, which takes write permission on it.
	TopHeld bool
	// Locked is the number of entries that carry a flag that keeps
	// them in place (Finder's Get Info, Locked, and its kin): neither
	// they nor what a locked directory holds can be removed.
	Locked int64
	// TopLocked says that the tree itself is locked: it cannot be
	// moved either.
	TopLocked bool
}

// TrashAccess is Access for a tree that goes to the Trash, in one move:
// it cannot move when it is another user's folder or locked itself
// (AccessHeld, AccessLocked). Such a folder, or a locked entry, inside
// it goes along.
func (u *Usage) TrashAccess() core.Access {
	switch a := u.Access(); {
	case a != core.AccessFull:
		return a
	case u.TopHeld:
		return core.AccessHeld
	case u.TopLocked:
		return core.AccessLocked
	default:
		return a
	}
}

// Refused are the kinds of refusal met: privacy protection (EPERM) and
// file permissions (EACCES).
func (u *Usage) Refused() core.Refusals {
	var r core.Refusals

	if u.Guarded > 0 {
		r |= core.RefusedByPrivacy
	}

	if u.Denied > u.Guarded {
		r |= core.RefusedByPermissions
	}

	return r
}

// Hint is what to say of what could not be read: Full Disk Access
// opens what macOS privacy protection closed, and not what file
// permissions closed; both are said when both closed something.
func (u *Usage) Hint() string {
	return u.Refused().Hint()
}

// Refusal is the error of a tree that was not read at all (AccessNone):
// EPERM when macOS privacy protection refused it, EACCES otherwise.
func (u *Usage) Refusal(path string) error {
	errno := syscall.EACCES
	if u.Guarded > 0 {
		errno = syscall.EPERM
	}

	return &fs.PathError{Op: "open", Path: path, Err: errno}
}

// Access maps the usage onto the access level of a finding. A
// directory that could not be listed itself (file permissions, or
// macOS privacy protection) was not read at all: nothing below it was
// counted, and nothing of it can be told or removed.
func (u *Usage) Access() core.Access {
	switch {
	case u.Denied > 0 && u.Entries <= 1:
		return core.AccessNone
	case u.Denied > 0:
		return core.AccessPartial
	}

	return core.AccessFull
}

// Links remembers hard-linked files already counted, so that a file
// with several names is counted once across a whole scan. It is safe
// for concurrent use.
type Links struct {
	mu   sync.Mutex
	seen map[inode]struct{}
}

type inode struct {
	dev uint64
	ino uint64
}

// NewLinks returns an empty set.
func NewLinks() *Links {
	return &Links{seen: make(map[inode]struct{})}
}

// first reports whether the file was not counted before, and marks it.
func (l *Links) first(st *syscall.Stat_t) bool {
	if l == nil {
		return true
	}

	key := inode{dev: devOf(st), ino: st.Ino}

	l.mu.Lock()
	defer l.mu.Unlock()

	if _, dup := l.seen[key]; dup {
		return false
	}

	l.seen[key] = struct{}{}

	return true
}

// Measure walks the tree at path and adds it up. The error is non-nil
// only when path itself cannot be examined, or the context ends.
func Measure(ctx context.Context, path string, links *Links) (Usage, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Usage{}, err
	}

	top, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return Usage{}, errors.ErrUnsupported
	}

	var u Usage

	if !info.IsDir() {
		u.add(top, links)

		// A file locked by itself is as locked as one in a folder.
		if lockedSt(top) {
			u.Locked, u.TopLocked = 1, true
		}

		return u, nil
	}

	u.TopHeld = !MayEmpty(path, top)
	u.TopLocked = lockedSt(top)

	// The directories met whose entries this process may not remove,
	// until an entry is found in them: all their entries, or (sticky)
	// those of other users.
	held := make(map[string]holding)

	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return u.visit(p, d, walkErr, devOf(top), links, held)
	})

	return u, err
}

// visit accounts for one entry of a walk, at path p.
func (u *Usage) visit(p string, d fs.DirEntry, walkErr error, dev uint64, links *Links, held map[string]holding) error {
	if walkErr != nil {
		// A directory that cannot be listed: count it and move on. One
		// that is gone is not there to count.
		u.deny(walkErr)

		return nil
	}

	info, err := d.Info()
	if err != nil {
		u.deny(err)

		return nil
	}

	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}

	u.hold(p, d, st, held)

	if lockedSt(st) {
		u.Locked++
	}

	// Another filesystem mounted inside the tree is not part of it.
	if devOf(st) != dev {
		if d.IsDir() {
			return filepath.SkipDir
		}

		return nil
	}

	u.add(st, links)

	return nil
}

// hold counts another user's directory whose entries this process may
// not remove, once it meets such an entry in it. One is enough to tell
// that the tree cannot go whole: after it, nothing more is asked (a
// root's application bundle would otherwise ask the system of each of
// its folders).
func (u *Usage) hold(p string, d fs.DirEntry, st *syscall.Stat_t, held map[string]holding) {
	if u.Held > 0 {
		return
	}

	if dir := filepath.Dir(p); held[dir].holds(p, st) {
		u.Held++

		return
	}

	if d.IsDir() {
		if h := holdingOf(p, st); h != holdsNothing {
			held[p] = h
		}
	}
}

// deny counts what could not be read, and whether macOS privacy
// protection refused it. What is gone is not counted.
func (u *Usage) deny(err error) {
	if errors.Is(err, fs.ErrNotExist) {
		return
	}

	u.Denied++

	if errors.Is(err, syscall.EPERM) {
		u.Guarded++
	}
}

func (u *Usage) add(st *syscall.Stat_t, links *Links) {
	u.Entries++

	isDir := st.Mode&syscall.S_IFMT == syscall.S_IFDIR
	if !isDir && st.Nlink > 1 && !links.first(st) {
		return
	}

	u.Bytes += st.Blocks * blockSize
}

// MayEmpty reports whether this process may write to the directory
// at path, which st describes, and so add and remove its entries: it
// may by the permission bits, or it owns it and may make it writable,
// as the engine does (see internal/safedelete). When the bits say no,
// the system is asked (access(2)): it knows the access control lists
// and every group this user is in, which the bits and the list of
// groups do not tell. The system's yes is about adding entries; that
// they can be removed, holdingOf asks of each.
func MayEmpty(path string, st *syscall.Stat_t) bool {
	return bitsLetWrite(st) || ids().mayWrite(path)
}

// bitsLetWrite reports whether the permission bits, and owning the
// directory, let this process write to it.
func bitsLetWrite(st *syscall.Stat_t) bool {
	const (
		otherWrite = 0o002
		groupWrite = 0o020
	)

	id := ids()
	mode := uint32(st.Mode) //nolint:unconvert,nolintlint // uint16 on Darwin, uint32 on Linux

	switch {
	case id.uid == 0, st.Uid == id.uid:
		return true
	case mode&otherWrite != 0:
		return true
	default:
		return mode&groupWrite != 0 && slices.Contains(id.groups, st.Gid)
	}
}

// holding is which entries of a directory this process may not remove.
type holding uint8

const (
	holdsNothing holding = iota
	// holdsAll: another user's directory it may not write to.
	holdsAll
	// holdsOthers: a sticky directory of another user's, which lets
	// only the owner of an entry remove it (/tmp is one).
	holdsOthers
	// holdsUndeletable: another user's directory that an access
	// control list lets this process write to. Adding entries is not
	// removing them (add_file without delete_child): the system is
	// asked of each entry whether it may be deleted.
	holdsUndeletable
)

// holdingOf says which entries of the directory at path this process
// may not remove.
func holdingOf(path string, st *syscall.Stat_t) holding {
	const sticky = 0o1000

	id := ids()

	switch {
	case bitsLetWrite(st):
	case !id.mayWrite(path):
		return holdsAll
	default:
		return holdsUndeletable
	}

	if id.uid != 0 && st.Uid != id.uid && uint32(st.Mode)&sticky != 0 { //nolint:unconvert,nolintlint // uint16 on Darwin
		return holdsOthers
	}

	return holdsNothing
}

// holds reports whether the entry at path, which st describes, stays
// when a directory of this holding is emptied.
func (h holding) holds(path string, st *syscall.Stat_t) bool {
	switch h {
	case holdsAll:
		return true
	case holdsOthers:
		return st.Uid != ids().uid
	case holdsUndeletable:
		// A locked entry cannot be deleted from any folder: it is
		// counted as locked, which is what keeps it.
		return !lockedSt(st) && !ids().mayDelete(path)
	case holdsNothing:
		return false
	default:
		return false
	}
}

// identity is who this process is, as far as permissions go.
type identity struct {
	uid    uint32
	groups []uint32
	// mayWrite asks the system whether this process may write to and
	// search a directory; mayDelete whether it may delete an entry.
	mayWrite  func(path string) bool
	mayDelete func(path string) bool
}

// ids is the identity of this process, read once. A test may stand in
// another one (see Stranger).
var ids = sync.OnceValue(func() identity {
	id := identity{
		uid: uint32(os.Geteuid()), groups: []uint32{uint32(os.Getegid())},
		mayWrite: mayWrite, mayDelete: mayDelete,
	}

	groups, _ := os.Getgroups()
	for _, g := range groups {
		id.groups = append(id.groups, uint32(g))
	}

	return id
})

// mayWrite asks the system whether this process may write to and
// search the directory at path. A link is not followed: the walk met
// a directory there.
func mayWrite(path string) bool {
	return unix.Faccessat(unix.AT_FDCWD, path, unix.W_OK|unix.X_OK, accessFlags) == nil
}

func devOf(st *syscall.Stat_t) uint64 {
	return uint64(st.Dev) //nolint:unconvert,gosec,nolintlint // int32 on Darwin, uint64 on Linux
}

// Readable reports whether a directory can be listed, and the error
// when it cannot.
func Readable(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}

	defer func() { _ = f.Close() }()

	_, err = f.Readdirnames(1)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}

	return nil
}

// Denied reports whether an error means the system refused access:
// file permissions, or macOS privacy protection, which reports
// "operation not permitted".
func Denied(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)
}

// Stranger makes MayEmpty answer as it would for a process of another
// user, in none of the groups, until the function it returns is
// called: every folder is then another user's. It is for tests (see
// fsscantest), which cannot make a folder of root's without root, and
// must not run while something is measured.
// Outside a test binary it refuses (panics): no stray call can make a
// real scan see the user's folders as another user's.
func Stranger() func() {
	if !testing.Testing() {
		panic("fsscan.Stranger is for tests")
	}

	saved := ids
	no := func(string) bool { return false }
	stranger := identity{uid: saved().uid + 1, mayWrite: no, mayDelete: no}
	ids = func() identity { return stranger }

	return func() { ids = saved }
}
