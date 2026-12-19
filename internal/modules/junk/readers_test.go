package junk

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	spotlightImporter = "/System/Library/Frameworks/CoreServices.framework/Versions/A/Frameworks/" +
		"Metadata.framework/Versions/A/Support/mdworker_shared"
	quickLookPreview = "/System/Library/Frameworks/Quartz.framework/Versions/A/Frameworks/QuickLookUI.framework/" +
		"Versions/A/XPCServices/QuickLookUIService.xpc/Contents/MacOS/QuickLookUIService"
)

// lsofProc is what lsof -F pcfn prints of a process that runs exe, works
// in cwd and holds file open: the folder it works in first, then its
// program, then its files.
func lsofProc(pid int, command, exe, cwd, file string) string {
	return fmt.Sprintf("p%d\nc%s\nfcwd\nn%s\nftxt\nn%s\nftxt\nn/usr/lib/dyld\nf3r\nn%s\n", pid, command, cwd, exe, file)
}

// A reader of macOS that only reads a file to index or draw it does not
// hold it open for broom, whatever it holds; a program that only carries
// its name does, wherever it runs from; so does one that only set its
// argv[0] to the reader's path (lsof names it by its own program, as
// the kernel does); and so does a real application, and Quick Look's
// previewer, which the user has on screen. Nothing here runs a process:
// lsof's answer is given.
func TestOnlyTheSystemsReadersAreDisregarded(t *testing.T) {
	const log = "/Users/test/Library/Logs/agent.log"

	cases := []struct {
		what, out, holder string
	}{
		{"Spotlight's importer", lsofProc(10, "mdworker_shared", spotlightImporter, "/", log), ""},
		{"a copy of its name outside /System",
			lsofProc(11, "mdworker_shared", "/private/tmp/x/mdworker_shared", "/private/tmp/x", log), "mdworker_shared"},
		{"a process that set its argv[0] to the importer's path",
			lsofProc(12, "tail", "/usr/bin/tail", "/Users/test", log), "tail"},
		{"an application", lsofProc(13, "Xcode", "/Applications/Xcode.app/Contents/MacOS/Xcode", "/", log), "Xcode"},
		{"Quick Look's previewer", lsofProc(14, "QuickLookUIService", quickLookPreview, "/", log), "QuickLookUIService"},
		{"a process that works in the folder of the log",
			lsofProc(15, "zsh", "/bin/zsh", "/Users/test/Library/Logs", "/dev/ttys001"), "zsh"},
	}

	for _, tc := range cases {
		t.Run(tc.what, func(t *testing.T) {
			held := parseHolders([]byte(tc.out))

			o := &openFiles{now: time.Now, list: func(context.Context) (map[string]string, error) { return held, nil }}
			name, err := o.holder(context.Background(), "/Users/test/Library/Logs", onceAScan)
			require.NoError(t, err)
			assert.Equal(t, tc.holder, name)
		})
	}

	// Together: the importer's files are left out, the others' kept.
	held := parseHolders([]byte(cases[0].out + cases[3].out))
	assert.Equal(t, "Xcode", held[log])
}

// Through the command broom runs: what lsof prints of the readers is
// left out there too.
func TestTheReadersAreLeftOutOfWhatLsofPrints(t *testing.T) {
	before := lsofCommand

	t.Cleanup(func() { lsofCommand = before })

	out := lsofProc(10, "mdworker_shared", spotlightImporter, "/", "/Users/test/Movies/a.mov") +
		lsofProc(11, "mdworker_shared", "/Users/test/mdworker_shared", "/", "/Users/test/Movies/b.mov")

	lsofCommand = func(ctx context.Context, _ []string) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/cat", writeTemp(t, out))
	}

	open, err := systemOpenFiles(context.Background(), os.Getuid())
	require.NoError(t, err)
	assert.Empty(t, open["/Users/test/Movies/a.mov"])
	assert.Equal(t, "mdworker_shared", open["/Users/test/Movies/b.mov"])
	assert.False(t, strings.HasPrefix(open["/Users/test/Movies/b.mov"], "/"))
}

func writeTemp(t *testing.T, text string) string {
	t.Helper()

	f, err := os.CreateTemp(t.TempDir(), "lsof")
	require.NoError(t, err)

	_, err = f.WriteString(text)
	require.NoError(t, err)
	require.NoError(t, f.Close())

	return f.Name()
}
