package diskusage

import (
	"encoding/binary"
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The folder listing of macOS that gives each entry with its
// attributes, getattrlistbulk(2): one call returns hundreds of entries
// where reading the names and asking for each one's attributes took a
// call per entry. golang.org/x/sys/unix has no wrapper for it, so this
// file calls the C library's function the way that package calls the
// others (bulk_darwin_*.s): no cgo, both architectures. It reads and
// changes nothing else; the function it calls is fixed here.

//go:cgo_import_dynamic libc_getattrlistbulk getattrlistbulk "/usr/lib/libSystem.B.dylib"

// bulkTrampoline is the address of the C library's getattrlistbulk,
// set by the assembly of bulk_darwin_*.s.
var bulkTrampoline uintptr

// libcCall calls a function of the C library as golang.org/x/sys/unix
// does, through the runtime, which marks the thread as in a system call.
//
//go:linkname libcCall syscall.syscall6
func libcCall(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

// getattrlistbulk reads the next entries of the open folder fd into buf
// and returns how many it put there; 0 at the end of the folder.
func getattrlistbulk(fd int, list *unix.Attrlist, buf []byte, options uint64) (int, error) {
	n, _, errno := libcCall(bulkTrampoline, uintptr(fd),
		uintptr(unsafe.Pointer(list)),    //nolint:gosec // as golang.org/x/sys/unix passes a pointer to libc
		uintptr(unsafe.Pointer(&buf[0])), //nolint:gosec // the same; buf outlives the call
		uintptr(len(buf)), uintptr(options), 0)
	if errno != 0 {
		return 0, errno
	}

	return int(n), nil
}

// The attributes asked for, of <sys/attr.h>. A record holds them in
// this order, each group by ascending bit, after the set of those it
// returned and, when there is one, the error of the entry.
const (
	bulkCommon = unix.ATTR_CMN_RETURNED_ATTRS | unix.ATTR_CMN_ERROR | unix.ATTR_CMN_NAME |
		unix.ATTR_CMN_DEVID | unix.ATTR_CMN_OBJTYPE | unix.ATTR_CMN_CRTIME | unix.ATTR_CMN_MODTIME |
		unix.ATTR_CMN_FLAGS | unix.ATTR_CMN_FILEID
	// bulkNeeded are the common attributes a record must hold.
	bulkNeeded = unix.ATTR_CMN_NAME | unix.ATTR_CMN_DEVID | unix.ATTR_CMN_OBJTYPE | unix.ATTR_CMN_CRTIME |
		unix.ATTR_CMN_MODTIME | unix.ATTR_CMN_FLAGS | unix.ATTR_CMN_FILEID
	bulkDir  = attrDirMountStatus | attrDirAllocSize
	bulkFile = unix.ATTR_FILE_LINKCOUNT | unix.ATTR_FILE_ALLOCSIZE | unix.ATTR_FILE_DATALENGTH

	// Not in golang.org/x/sys/unix.
	attrDirMountStatus = 0x4
	attrDirAllocSize   = 0x8
	dirMountPoint      = 0x1
	dirMountTrigger    = 0x2
)

// The object types of a vnode (<sys/vnode.h>), as ATTR_CMN_OBJTYPE
// gives them.
const (
	vReg  = 1
	vDir  = 2
	vBlk  = 3
	vChr  = 4
	vLnk  = 5
	vSock = 6
	vFifo = 7
)

// bulkBufSize is the buffer one call fills: some hundreds of entries.
const bulkBufSize = 64 << 10

// The layout of a record: its length, then the five groups of the
// attributes it holds (attribute_set_t).
const (
	recordLength = 4
	recordHead   = recordLength + 5*4
)

// maxLinks is the most links st_nlink, 16 bits, counts.
const maxLinks = 0xffff

// errBulkUnsupported: the filesystem of the folder does not list this
// way; the folder is listed by name and each entry examined on its own.
var errBulkUnsupported = errors.New("getattrlistbulk is not supported here")

// listsInBulk reports whether the folders of the filesystem of path
// are listed in bulk: on APFS and HFS+, whose bulk listing gives what
// Lstat gives, field for field (equivalence_darwin_test.go). Others
// may support it and answer otherwise: ExFAT gives the times of
// creation to the hundredth of a second where Lstat gives them to the
// second. Those, and the network filesystems, are listed by name.
func listsInBulk(path string) bool {
	var fs unix.Statfs_t
	if unix.Statfs(path, &fs) != nil {
		return false
	}

	switch unix.ByteSliceToString(fs.Fstypename[:]) {
	case "apfs", "hfs":
		return true
	default:
		return false
	}
}

// readBulk lists the open folder fd. For each entry it calls each with
// the name, as the folder holds it (valid only during the call), and
// the attributes the walk uses as Lstat would give them; full is false
// when the record lacks one of them, or the entry is one whose
// attributes Lstat takes elsewhere (a mount point, a firmlink): the
// caller then examines that entry on its own, by name.
//
// It returns errBulkUnsupported, having called each for nothing, when
// the filesystem does not list this way; any other error may come
// after some entries were given.
func readBulk(fd int, buf []byte, each func(name []byte, st *unix.Stat_t, full bool)) error {
	list := unix.Attrlist{
		Bitmapcount: unix.ATTR_BIT_MAP_COUNT,
		Commonattr:  bulkCommon,
		Dirattr:     bulkDir,
		Fileattr:    bulkFile,
	}

	first := true

	for {
		n, err := getattrlistbulk(fd, &list, buf, 0)

		switch {
		case errors.Is(err, unix.EINTR):
			continue
		case err != nil && first && unsupported(err):
			return errBulkUnsupported
		case err != nil:
			return err
		case n == 0:
			return nil
		}

		first = false

		rest := buf

		for range n {
			if len(rest) < recordLength {
				return errBulkRecord
			}

			size := int(binary.LittleEndian.Uint32(rest))
			if size < recordHead || size > len(rest) {
				return errBulkRecord
			}

			var st unix.Stat_t

			name, full, ok := decodeBulk(rest[:size], &st)
			if !ok {
				return errBulkRecord
			}

			each(name, &st, full)

			rest = rest[size:]
		}
	}
}

// errBulkRecord: a record of getattrlistbulk did not read as described.
var errBulkRecord = errors.New("getattrlistbulk gave a record that does not read")

// unsupported reports whether an error of the first call means the
// filesystem does not list in bulk.
func unsupported(err error) bool {
	return errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EINVAL) ||
		errors.Is(err, unix.ENOSYS)
}

// bulkRecord reads the fields of one record in turn.
type bulkRecord struct {
	b   []byte
	off int
	bad bool
}

func (r *bulkRecord) u32() uint32 {
	if r.off+4 > len(r.b) {
		r.bad = true

		return 0
	}

	v := binary.LittleEndian.Uint32(r.b[r.off:])
	r.off += 4

	return v
}

func (r *bulkRecord) u64() uint64 {
	if r.off+8 > len(r.b) {
		r.bad = true

		return 0
	}

	v := binary.LittleEndian.Uint64(r.b[r.off:])
	r.off += 8

	return v
}

func (r *bulkRecord) timespec() unix.Timespec {
	sec := r.u64()
	nsec := r.u64()

	return unix.Timespec{Sec: int64(sec), Nsec: int64(nsec)} //nolint:gosec // the bits of a signed value
}

// decodeBulk reads one record into st. ok is false when the record
// does not read; full is false when it lacks what the walk uses, or
// is of an entry Lstat would describe otherwise.
func decodeBulk(rec []byte, st *unix.Stat_t) (name []byte, full, ok bool) { //nolint:nonamedreturns // three of a kind
	r := bulkRecord{b: rec, off: recordLength}

	common := r.u32()
	_ = r.u32() // volume attributes: none asked
	dir := r.u32()
	file := r.u32()
	_ = r.u32() // fork attributes: none asked

	var entryErr uint32
	if common&unix.ATTR_CMN_ERROR != 0 {
		entryErr = r.u32()
	}

	name = r.name(common)
	if name == nil {
		return nil, false, false
	}

	if entryErr != 0 || common&bulkNeeded != bulkNeeded {
		return name, false, !r.bad
	}

	full = r.attributes(st, dir, file)
	if r.bad {
		return nil, false, false
	}

	return name, full, true
}

// name reads the name of the entry, nil when there is none.
func (r *bulkRecord) name(common uint32) []byte {
	if common&unix.ATTR_CMN_NAME == 0 {
		return nil
	}

	at := r.off
	nameOff := int(int32(r.u32())) //nolint:gosec // a signed offset, as attrreference_t has it
	nameLen := int(r.u32())

	start, end := at+nameOff, at+nameOff+nameLen
	if r.bad || nameOff < 0 || nameLen < 1 || end > len(r.b) {
		return nil
	}

	// The length counts the terminating NUL.
	name := r.b[start : end-1]
	if len(name) == 0 {
		return nil
	}

	return name
}

// attributes reads the attributes after the name into st, and reports
// whether they describe the entry as Lstat does.
func (r *bulkRecord) attributes(st *unix.Stat_t, dir, file uint32) bool {
	st.Dev = int32(r.u32()) //nolint:gosec // dev_t is a signed 32 bits, as Stat_t has it
	objType := r.u32()
	st.Btim = r.timespec()
	st.Mtim = r.timespec()
	flags := r.u32()
	st.Ino = r.u64()

	mode, known := modeOfType(objType)
	st.Mode = mode

	// A firmlink is a folder whose attributes Lstat takes from where it
	// leads; the system volume's own record is not that.
	if !known || flags&unix.SF_FIRMLINK != 0 {
		return false
	}

	if objType == vDir {
		if dir&bulkDir != bulkDir {
			return false
		}

		mounts := r.u32()
		alloc := r.u64()

		// A volume mounted here: Lstat describes the root of that
		// volume, the record the folder below it.
		if mounts&(dirMountPoint|dirMountTrigger) != 0 {
			return false
		}

		st.Blocks = blocksOf(alloc)

		return !r.bad
	}

	if file&bulkFile != bulkFile {
		return false
	}

	links := r.u32()
	alloc := r.u64()
	st.Size = int64(r.u64()) //nolint:gosec // off_t
	st.Nlink = uint16(min(links, maxLinks))
	st.Blocks = blocksOf(alloc)

	return !r.bad
}

// entryStat is what the walk uses of a Stat_t, kept for the entries of
// a folder between its listing and its counting: less than half of it.
type entryStat struct {
	ino, blocks, size int64
	btim, mtim        unix.Timespec
	dev               int32
	mode, nlink       uint16
}

func (e *entryStat) set(st *unix.Stat_t) {
	*e = entryStat{
		ino: int64(st.Ino), blocks: st.Blocks, size: st.Size, btim: st.Btim, mtim: st.Mtim, //nolint:gosec // the bits of it
		dev: st.Dev, mode: st.Mode, nlink: st.Nlink,
	}
}

func (e *entryStat) stat(st *unix.Stat_t) {
	st.Ino, st.Blocks, st.Size, st.Btim, st.Mtim = uint64(e.ino), e.blocks, e.size, e.btim, e.mtim //nolint:gosec // as set
	st.Dev, st.Mode, st.Nlink = e.dev, e.mode, e.nlink
}

// blocksOf is the st_blocks stat(2) gives for an allocated size.
func blocksOf(alloc uint64) int64 {
	return int64((alloc + blockSize - 1) / blockSize) //nolint:gosec // an allocated size fits
}

// modeOfType is the file type bits of st_mode for an object type.
func modeOfType(t uint32) (uint16, bool) {
	switch t {
	case vReg:
		return unix.S_IFREG, true
	case vDir:
		return unix.S_IFDIR, true
	case vLnk:
		return unix.S_IFLNK, true
	case vBlk:
		return unix.S_IFBLK, true
	case vChr:
		return unix.S_IFCHR, true
	case vSock:
		return unix.S_IFSOCK, true
	case vFifo:
		return unix.S_IFIFO, true
	default:
		return 0, false
	}
}
