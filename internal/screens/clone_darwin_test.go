//go:build darwin

package screens

import "golang.org/x/sys/unix"

// clone makes dst a copy of the directory src that takes no room and no
// time to speak of: an APFS clone shares the data of the files until one
// of them is written. Hard links are not kept; Fixture makes them again.
func clone(src, dst string) error {
	return unix.Clonefile(src, dst, 0)
}
