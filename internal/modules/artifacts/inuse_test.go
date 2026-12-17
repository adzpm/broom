package artifacts

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseLsof(t *testing.T) {
	out := "p100\ncnode\nfcwd\nn/Users/u/code/app\nftxt\nn/Users/u/code/app/node_modules/.bin/vite\n" +
		"f12\nnpipe\np200\nczsh\nfcwd\nn/Users/u/code/other/src\n\n"

	assert.Equal(t, []Open{
		{Path: "/Users/u/code/app", Command: "node", Cwd: true},
		{Path: "/Users/u/code/app/node_modules/.bin/vite", Command: "node"},
		{Path: "/Users/u/code/other/src", Command: "zsh", Cwd: true},
	}, parseLsof([]byte(out)), "names that are not paths are skipped")
}

func TestOpenIndex(t *testing.T) {
	x := newOpenIndex([]Open{
		{Path: "/h/code/app-old/node_modules/x", Command: "vim"},
		{Path: "/h/code/app/node_modules-backup/y", Command: "cat"},
		{Path: "/h/code/lib/src", Command: "zsh", Cwd: true},
		{Path: "/h/code/lib/node_modules/z.js", Command: "node"},
	})

	holder, inProject := x.holder("/h/code/app/node_modules", "/h/code/app")
	assert.Empty(t, holder, "names that only begin alike")
	assert.False(t, inProject)

	holder, inProject = x.holder("/h/code/lib/node_modules", "/h/code/lib")
	assert.Equal(t, "node", holder, "a file inside, before a process working in the project")
	assert.False(t, inProject)

	holder, inProject = x.holder("/h/code/lib/target", "/h/code/lib")
	assert.Equal(t, "zsh", holder)
	assert.True(t, inProject)
}
