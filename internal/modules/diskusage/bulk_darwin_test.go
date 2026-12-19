package diskusage

import (
	"context"
	"encoding/binary"
	"errors"
	"path/filepath"
	"runtime/debug"
	"runtime/metrics"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/env/envtest"
)

// record builds one record of getattrlistbulk, as the kernel lays it
// out for the attributes the walk asks for (bulk_darwin.go).
type record struct {
	name          string
	err           uint32 // the error of the entry; 0: none
	objType       uint32
	dev           int32
	born, mod     unix.Timespec
	flags         uint32
	ino           uint64
	mounts        uint32
	alloc         uint64
	links         uint32
	length        int64
	noDir, noFile bool // the directory or file attributes not returned
	noCommon      uint32
	nameLen       int // the length the reference gives, with setLen; else the name's and its NUL
	setLen        bool
	nameOff       int // added to the offset the reference gives
}

func (r record) bytes() []byte {
	common := uint32(unix.ATTR_CMN_RETURNED_ATTRS | bulkNeeded)
	if r.err != 0 {
		common |= unix.ATTR_CMN_ERROR
	}

	common &^= r.noCommon

	var dir, file uint32

	switch {
	case r.objType == vDir && !r.noDir:
		dir = bulkDir
	case r.objType != vDir && !r.noFile:
		file = bulkFile
	}

	b := binary.LittleEndian
	out := make([]byte, 4, 256)
	u32 := func(v uint32) { out = b.AppendUint32(out, v) }
	u64 := func(v uint64) { out = b.AppendUint64(out, v) }

	u32(common)
	u32(0)
	u32(dir)
	u32(file)
	u32(0)

	if r.err != 0 {
		u32(r.err)
	}

	nameAt := len(out)

	u32(0) // the reference, filled in below
	u32(0)

	if r.err == 0 {
		u32(uint32(r.dev))
		u32(r.objType)
		u64(uint64(r.born.Sec))
		u64(uint64(r.born.Nsec))
		u64(uint64(r.mod.Sec))
		u64(uint64(r.mod.Nsec))
		u32(r.flags)
		u64(r.ino)

		if dir != 0 {
			u32(r.mounts)
			u64(r.alloc)
		}

		if file != 0 {
			u32(r.links)
			u64(r.alloc)
			u64(uint64(r.length))
		}
	}

	nameLen := len(r.name) + 1
	if r.setLen {
		nameLen = r.nameLen
	}

	b.PutUint32(out[nameAt:], uint32(len(out)-nameAt+r.nameOff))
	b.PutUint32(out[nameAt+4:], uint32(nameLen))
	out = append(out, r.name...)
	out = append(out, 0)

	for len(out)%4 != 0 {
		out = append(out, 0)
	}

	b.PutUint32(out, uint32(len(out)))

	return out
}

// with is r changed.
func with(r record, change func(*record)) record {
	change(&r)

	return r
}

// aFile and aFolder are records of a plain file and folder.
func aFile(name string) record {
	return record{
		name: name, objType: vReg, dev: 16777234,
		born: unix.Timespec{Sec: 1e9, Nsec: 5}, mod: unix.Timespec{Sec: 2e9, Nsec: 7},
		ino: 4242, alloc: 8192, links: 1, length: 5000,
	}
}

func aFolder(name string) record {
	r := aFile(name)
	r.objType = vDir

	return r
}

// withRecords makes the bulk call give the records of each call in
// turn, then 0; err, when not nil, comes instead of the call after them.
func withRecords(t *testing.T, err error, calls ...[][]byte) {
	t.Helper()

	before := bulkCall

	t.Cleanup(func() { bulkCall = before })

	i := 0

	bulkCall = func(_ int, _ *unix.Attrlist, buf []byte, _ uint64) (int, error) {
		if i == len(calls) {
			if err != nil {
				return 0, err
			}

			return 0, nil
		}

		n := 0
		buf = buf[:0:len(buf)]

		for _, rec := range calls[i] {
			buf = append(buf, rec...)
			n++
		}

		i++

		return n, nil
	}
}

// listed reads the records as the walk does.
type listedEntry struct {
	name string
	st   unix.Stat_t
	full bool
}

func listRecords(t *testing.T) ([]listedEntry, error) {
	t.Helper()

	var out []listedEntry

	err := readBulk(-1, make([]byte, bulkBufSize), func(name []byte, st *unix.Stat_t, full bool) {
		out = append(out, listedEntry{string(name), *st, full})
	})

	return out, err
}

func TestBulkRecordsAreReadAsTheyAreLaidOut(t *testing.T) {
	file := aFile("a file")
	withRecords(t, nil, [][]byte{file.bytes(), aFolder("a folder").bytes()})

	got, err := listRecords(t)
	require.NoError(t, err)
	require.Len(t, got, 2)

	f := got[0]
	assert.Equal(t, "a file", f.name)
	assert.True(t, f.full)
	assert.Equal(t, int32(16777234), f.st.Dev)
	assert.Equal(t, uint16(unix.S_IFREG), f.st.Mode)
	assert.Equal(t, unix.Timespec{Sec: 1e9, Nsec: 5}, f.st.Btim)
	assert.Equal(t, unix.Timespec{Sec: 2e9, Nsec: 7}, f.st.Mtim)
	assert.Equal(t, uint64(4242), f.st.Ino)
	assert.Equal(t, int64(16), f.st.Blocks)
	assert.Equal(t, uint16(1), f.st.Nlink)
	assert.Equal(t, int64(5000), f.st.Size)

	assert.Equal(t, "a folder", got[1].name)
	assert.True(t, got[1].full)
	assert.Equal(t, uint16(unix.S_IFDIR), got[1].st.Mode)
}

// What the walk must not take as it is: each is examined on its own.
func TestBulkRecordsLackingSomethingAreExaminedOnTheirOwn(t *testing.T) {
	cases := map[string]record{
		"an entry with an error of its own": with(aFile("x"), func(r *record) { r.err = uint32(unix.EACCES) }),
		"a firmlink":                        with(aFolder("x"), func(r *record) { r.flags = unix.SF_FIRMLINK }),
		"a mount point":                     with(aFolder("x"), func(r *record) { r.mounts = dirMountPoint }),
		"an automount trigger":              with(aFolder("x"), func(r *record) { r.mounts = dirMountTrigger }),
		"no folder attributes":              with(aFolder("x"), func(r *record) { r.noDir = true }),
		"no file attributes":                with(aFile("x"), func(r *record) { r.noFile = true }),
		"an unknown type":                   with(aFile("x"), func(r *record) { r.objType = 9 }),
		"no identity":                       with(aFile("x"), func(r *record) { r.noCommon = unix.ATTR_CMN_FILEID }),
		"no device":                         with(aFile("x"), func(r *record) { r.noCommon = unix.ATTR_CMN_DEVID }),
		"no flags":                          with(aFile("x"), func(r *record) { r.noCommon = unix.ATTR_CMN_FLAGS }),
		"no times":                          with(aFile("x"), func(r *record) { r.noCommon = unix.ATTR_CMN_CRTIME }),
	}

	for name, rec := range cases {
		t.Run(name, func(t *testing.T) {
			withRecords(t, nil, [][]byte{rec.bytes()})

			got, err := listRecords(t)
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, "x", got[0].name)
			assert.False(t, got[0].full)
		})
	}
}

func TestBulkRecordsAreConvertedAsStatWouldGiveThem(t *testing.T) {
	odd := aFile("x")
	odd.alloc = 4097 // not a multiple of the block: rounded up, as stat(2) does

	many := aFile("y")
	many.links = 70000 // st_nlink is 16 bits

	neg := aFile("z")
	neg.born = unix.Timespec{Sec: -5, Nsec: 999999999}

	withRecords(t, nil, [][]byte{odd.bytes(), many.bytes(), neg.bytes()})

	got, err := listRecords(t)
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, int64(9), got[0].st.Blocks)
	assert.Equal(t, uint16(0xffff), got[1].st.Nlink)
	assert.Equal(t, unix.Timespec{Sec: -5, Nsec: 999999999}, got[2].st.Btim)
}

// A record that does not read stops the listing: the walk then lists
// the folder by name.
func TestBulkRecordsThatDoNotReadStopTheListing(t *testing.T) {
	good := aFile("good").bytes()

	shortHead := []byte{1, 0}
	pastBuffer := aFile("x").bytes()
	binary.LittleEndian.PutUint32(pastBuffer, bulkBufSize+4)

	shorterThanItsHead := aFile("x").bytes()[:recordHead]
	binary.LittleEndian.PutUint32(shorterThanItsHead, recordHead-4)

	emptyName := aFile("").bytes()
	noNUL := with(aFile("x"), func(r *record) { r.nameLen, r.setLen = 1, true }).bytes() // the NUL alone
	zeroLength := with(aFile("x"), func(r *record) { r.nameLen, r.setLen = 0, true }).bytes()
	beforeTheRecord := with(aFile("x"), func(r *record) { r.nameOff = -4096 }).bytes()
	pastTheRecord := with(aFile("x"), func(r *record) { r.nameOff = 4096 }).bytes()
	truncated := aFile("truncated").bytes()
	binary.LittleEndian.PutUint32(truncated, 40)

	cases := map[string][]byte{
		"a head too short for a length": shortHead,
		"a length past the buffer":      pastBuffer,
		"a length shorter than a head":  shorterThanItsHead,
		"an empty name":                 emptyName,
		"a name of its NUL alone":       noNUL,
		"a name of no length":           zeroLength,
		"a name before the record":      beforeTheRecord,
		"a name past the record":        pastTheRecord,
		"a record cut in its fields":    truncated,
	}

	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			withRecords(t, nil, [][]byte{good, bad})

			_, err := listRecords(t)
			require.ErrorIs(t, err, errBulkRecord)
		})
	}
}

// A call that says it gave more records than its buffer holds: the
// last one starts too near the end to hold even its length.
func TestABulkCallCountingMoreRecordsThanItGaveStopsTheListing(t *testing.T) {
	before := bulkCall

	t.Cleanup(func() { bulkCall = before })

	calls := 0
	bulkCall = func(_ int, _ *unix.Attrlist, buf []byte, _ uint64) (int, error) {
		calls++
		if calls > 1 {
			return 0, nil
		}

		// One record, said to fill the buffer but for two bytes.
		rec := aFile("first").bytes()
		copy(buf, rec)
		binary.LittleEndian.PutUint32(buf, uint32(len(buf)-2))

		return 2, nil
	}

	got, err := listRecords(t)
	require.ErrorIs(t, err, errBulkRecord)
	require.Len(t, got, 1)
}

func TestTheBulkCallIsRetriedWhenInterruptedAndFailsOtherwise(t *testing.T) {
	before := bulkCall

	t.Cleanup(func() { bulkCall = before })

	calls := 0
	bulkCall = func(_ int, _ *unix.Attrlist, buf []byte, _ uint64) (int, error) {
		calls++

		switch calls {
		case 1:
			return 0, unix.EINTR
		case 2:
			copy(buf, aFile("after").bytes())

			return 1, nil
		default:
			return 0, nil
		}
	}

	got, err := listRecords(t)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, 3, calls)

	withRecords(t, unix.EIO, [][]byte{aFile("one").bytes()})

	got, err = listRecords(t)
	require.ErrorIs(t, err, unix.EIO)
	require.Len(t, got, 1, "what came before the error was given; the walk drops it")
}

// On APFS the walk lists in bulk, and takes what the listing describes
// as it is: neither "never in bulk" nor "every entry examined again"
// would show in its answers, only in its time.
func TestTheWalkListsInBulkOnAPFS(t *testing.T) {
	root := t.TempDir()
	if !listsInBulk(root) {
		t.Skip("the temporary folder is not on APFS or HFS+")
	}

	for _, name := range []string{"a/1", "a/2", "b/c/3", "4"} {
		envtest.Write(t, filepath.Join(root, name), 100)
	}

	res, err := Scan(t.Context(), root, nil, fixedNow)
	require.NoError(t, err)
	assert.Equal(t, int64(7), res.described.Load(), "every entry described by the listing")
	assert.Zero(t, res.examined.Load(), "none examined again")

	res, err = scanWith(t.Context(), root, nil, fixedNow, walkOptions{byName: true})
	require.NoError(t, err)
	assert.Zero(t, res.described.Load())
	assert.Equal(t, int64(7), res.examined.Load())
}

// gcPercent reads the collector's target without changing it.
func gcPercent() int64 {
	sample := []metrics.Sample{{Name: "/gc/gogc:percent"}}
	metrics.Read(sample)

	return int64(sample[0].Value.Uint64())
}

func TestTheCollectorsTargetIsLoweredWhileAWalkRunsOnly(t *testing.T) {
	before := debug.SetGCPercent(100)

	t.Cleanup(func() { debug.SetGCPercent(before) })

	root := t.TempDir()
	envtest.Write(t, filepath.Join(root, "a", "b"), 10)

	t.Run("lowered during a walk, put back after it", func(t *testing.T) {
		var during int64

		restore := lessHeadroom()

		during = gcPercent()

		restore()

		assert.Equal(t, int64(walkGCPercent), during)
		assert.Equal(t, int64(100), gcPercent())

		_, err := Scan(t.Context(), root, nil, fixedNow)
		require.NoError(t, err)
		assert.Equal(t, int64(100), gcPercent())
	})

	t.Run("put back after a walk called off", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := Scan(ctx, root, nil, fixedNow)
		require.True(t, err == nil || errors.Is(err, context.Canceled))
		assert.Equal(t, int64(100), gcPercent())
	})

	t.Run("two walks at once", func(t *testing.T) {
		first := lessHeadroom()
		second := lessHeadroom()

		first()
		assert.Equal(t, int64(walkGCPercent), gcPercent(), "the second still runs")

		second()
		assert.Equal(t, int64(100), gcPercent())
	})

	t.Run("a lower target of the user is kept", func(t *testing.T) {
		debug.SetGCPercent(10)

		restore := lessHeadroom()

		assert.Equal(t, int64(10), gcPercent())
		restore()
		assert.Equal(t, int64(10), gcPercent())

		debug.SetGCPercent(100)
	})

	t.Run("the collector switched off is kept", func(t *testing.T) {
		debug.SetGCPercent(-1)

		restore := lessHeadroom()
		off := debug.SetGCPercent(-1)

		restore()

		after := debug.SetGCPercent(100)

		assert.Equal(t, -1, off)
		assert.Equal(t, -1, after)
	})
}
