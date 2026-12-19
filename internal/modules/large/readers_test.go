package large

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

// lsofFile is what lsof -F pcfDin prints of one open file.
func lsofFile(fd string, dev, ino uint64, name string) string {
	return fmt.Sprintf("f%s\nD0x%x\ni%d\nn%s\n", fd, dev, ino, name)
}

// A reader of macOS that only reads a file to index or draw it does not
// hold it open: the large file it reads is not "open in" it. One that
// only carries its name, wherever it runs from, does; so does a process
// that set its argv[0] to the reader's path (lsof names it by its own
// program); so does an application, and Quick Look's previewer. lsof's
// answer is given: nothing here runs a process.
func TestOnlyTheSystemsReadersDoNotHoldALargeFile(t *testing.T) {
	const importer = "/System/Library/Frameworks/CoreServices.framework/Versions/A/Frameworks/" +
		"Metadata.framework/Versions/A/Support/mdworker_shared"

	movie := fileKey{dev: 0x1000011, ino: 4242}

	proc := func(pid int, command, exe string) string {
		return fmt.Sprintf("p%d\nc%s\n", pid, command) +
			lsofFile("cwd", 0x1000011, 2, "/") +
			lsofFile("txt", 0x1000010, 99, exe) +
			lsofFile("txt", 0x1000010, 98, "/usr/lib/dyld") +
			lsofFile("3r", movie.dev, movie.ino, "/Users/test/Movies/big.mov")
	}

	for exe, want := range map[string]string{
		importer:                          "",
		"/Users/test/bin/mdworker_shared": "mdworker_shared",
		"/System/Volumes/Data/Users/test/mdworker_shared": "mdworker_shared",
	} {
		assert.Equal(t, want, parseLsof([]byte(proc(7, "mdworker_shared", exe)))[movie], exe)
	}

	// Quick Look's previewer, which the user has on screen.
	assert.Equal(t, "QuickLookUIService", parseLsof([]byte(proc(6, "QuickLookUIService",
		"/System/Library/Frameworks/Quartz.framework/Versions/A/Frameworks/QuickLookUI.framework/Versions/A/"+
			"XPCServices/QuickLookUIService.xpc/Contents/MacOS/QuickLookUIService")))[movie])

	// A process that set its argv[0] to the importer's path: lsof names
	// its own program, and so does the kernel.
	assert.Equal(t, "tail", parseLsof([]byte(proc(8, "tail", "/usr/bin/tail")))[movie])
	// An application.
	const player = "/System/Applications/QuickTime Player.app/Contents/MacOS/QuickTime Player"

	assert.Equal(t, "QuickTime Player", parseLsof([]byte(proc(9, "QuickTime Player", player)))[movie])

	// Both at once: the importer's hold is left out, the player's kept.
	assert.Equal(t, "QuickTime Player", parseLsof([]byte(proc(7, "mdworker_shared", importer) +
		proc(9, "QuickTime Player", "/System/Applications/QuickTime Player.app/Contents/MacOS/QuickTime Player")))[movie])
}
