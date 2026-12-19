package artifacts

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A reader of macOS that only reads a file to index or draw it holds
// nothing open in a project: neither the file it reads, nor the folder
// it works in. One that only carries its name does, wherever it runs
// from; so does a process that set its argv[0] to the reader's path
// (lsof names it by its own program), and an editor. lsof's answer is
// given: nothing here runs a process.
func TestOnlyTheSystemsReadersHoldNothingInAProject(t *testing.T) {
	const importer = "/System/Library/Frameworks/CoreServices.framework/Versions/A/Frameworks/" +
		"Metadata.framework/Versions/A/Support/mdworker_shared"

	file := "/Users/test/web/node_modules/left-pad/index.js"

	proc := func(pid int, command, exe, cwd string) string {
		return fmt.Sprintf("p%d\nc%s\nfcwd\nn%s\nftxt\nn%s\nftxt\nn/usr/lib/dyld\nf3r\nn%s\n", pid, command, cwd, exe, file)
	}

	holders := func(out string) []string {
		opens, err := readLsof([]byte(out))
		require.NoError(t, err)

		var names []string

		for _, o := range opens {
			if o.Path == file {
				names = append(names, o.Command)
			}
		}

		return names
	}

	assert.Empty(t, holders(proc(1, "mdworker_shared", importer, "/Users/test/web")))
	assert.Equal(t, []string{"mdworker_shared"},
		holders(proc(2, "mdworker_shared", "/Users/test/bin/mdworker_shared", "/")))
	assert.Equal(t, []string{"tail"}, holders(proc(3, "tail", "/usr/bin/tail", "/")))
	assert.Equal(t, []string{"Code"},
		holders(proc(4, "Code", "/Applications/Visual Studio Code.app/Contents/MacOS/Code", "/")))
	assert.Equal(t, []string{"Code"},
		holders(proc(1, "mdworker_shared", importer, "/")+
			proc(4, "Code", "/Applications/Visual Studio Code.app/Contents/MacOS/Code", "/")))

	// Nor does the importer work in the project for broom.
	opens, err := readLsof([]byte(proc(1, "mdworker_shared", importer, "/Users/test/web")))
	require.NoError(t, err)
	assert.Empty(t, opens)
}
