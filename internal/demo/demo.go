// Package demo holds what a build with the "demo" tag changes, for the
// recordings of the README (scripts/demo.tape): it draws a sandbox as
// a user sees broom on their own Mac. Build is a constant set by the
// build tag, so no variable of the environment, no flag and no
// -ldflags can turn it on in any other build.
package demo

// The disk of a recording: the same as the captures of docs/screens,
// so that a recording shows nothing of the Mac it is made on and comes
// out the same on every Mac.
const (
	VolumeSize int64 = 494_000_000_000
	VolumeFree int64 = 163_000_000_000
)

// Volume is the size and the free space, in that order, of the disk
// of a recording, whatever the path.
func Volume(string) (int64, int64) { return VolumeSize, VolumeFree }

// Recording reports whether this run is a recording: a demo build in a
// sandbox. Only then is the disk fixed and the sandbox chip left out;
// every guard of the sandbox holds as in any other build.
func Recording(sandboxed bool) bool { return Build && sandboxed }
