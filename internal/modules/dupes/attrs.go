package dupes

import (
	"crypto/sha256"
	"errors"

	"golang.org/x/sys/unix"
)

// resourceFork is the extended attribute through which macOS shows
// the resource fork of a file: a second stream of content next to the
// data. Old fonts, aliases and custom icons live there. Two files are
// identical only when both streams are.
const resourceFork = "com.apple.ResourceFork"

// markAttrs are extended attributes in which the user says something
// about a file: Finder tags and the Finder comment. They are not
// content, so files that differ in them are still copies; but the
// copy that goes takes its marks along, and the screen says so.
var markAttrs = []string{
	"com.apple.metadata:_kMDItemUserTags",
	"com.apple.metadata:kMDItemFinderComment",
}

// attrTries is how often an attribute that changes its length while
// it is read is read again.
const attrTries = 3

// errAttrChanging: an attribute kept changing while it was read.
var errAttrChanging = errors.New("an attribute changed while it was read")

// readAttr reads an extended attribute with get, which is given a
// buffer and reports the length. An attribute that is not there, or a
// volume that keeps none, yields nothing.
func readAttr(get func(dest []byte) (int, error)) ([]byte, error) {
	for range attrTries {
		size, err := get(nil)

		switch {
		case absent(err):
			return nil, nil
		case err != nil:
			return nil, err
		case size == 0:
			return nil, nil
		}

		buf := make([]byte, size)

		n, err := get(buf)

		switch {
		case absent(err):
			return nil, nil
		case errors.Is(err, unix.ERANGE):
			continue // it grew in between
		case err != nil:
			return nil, err
		}

		return buf[:n], nil
	}

	return nil, errAttrChanging
}

// absent reports whether an error says that there is no such
// attribute.
func absent(err error) bool {
	return errors.Is(err, errNoAttr) || errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP)
}

// pathAttr reads an attribute of the file at path, never through a
// symbolic link.
func pathAttr(path, name string) ([]byte, error) {
	return readAttr(func(dest []byte) (int, error) { return unix.Lgetxattr(path, name, dest) })
}

// fdAttr reads an attribute of an open file.
func fdAttr(fd int, name string) ([]byte, error) {
	return readAttr(func(dest []byte) (int, error) { return unix.Fgetxattr(fd, name, dest) })
}

// sideContent hashes what a file holds besides its data and what the
// user marked it with. Files without either hash to zero.
//
//nolint:nonamedreturns // two hashes of the same type need their names
func sideContent(path string) (fork, marks [sumSize]byte, err error) {
	rsrc, err := pathAttr(path, resourceFork)
	if err != nil {
		return fork, marks, err
	}

	if len(rsrc) > 0 {
		fork = sha256.Sum256(rsrc)
	}

	h := sha256.New()
	marked := false

	for _, name := range markAttrs {
		value, err := pathAttr(path, name)
		if err != nil {
			return fork, marks, err
		}

		if len(value) > 0 {
			marked = true

			_, _ = h.Write([]byte(name))
			_, _ = h.Write([]byte{0})
			_, _ = h.Write(value)
		}
	}

	if marked {
		marks = [sumSize]byte(h.Sum(nil))
	}

	return fork, marks, nil
}
