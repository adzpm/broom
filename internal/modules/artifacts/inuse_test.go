package artifacts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadLsof(t *testing.T) {
	out := "p100\ncnode\nfcwd\nn/Users/u/code/app\nftxt\nn/Users/u/code/app/node_modules/.bin/vite\n" +
		"f12\nnpipe\np200\nczsh\nfcwd\nn/Users/u/code/other/src\n"

	opens, err := readLsof([]byte(out))
	require.NoError(t, err)
	assert.Equal(t, []Open{
		{Path: "/Users/u/code/app", Command: "node", Cwd: true},
		{Path: "/Users/u/code/app/node_modules/.bin/vite", Command: "node"},
		{Path: "/Users/u/code/other/src", Command: "zsh", Cwd: true},
	}, opens, "names that are not paths are skipped")
}

// What lsof printed in part, or what is not its field output, is not a
// list of open files.
func TestReadLsofRefusesWhatItCannotRead(t *testing.T) {
	for name, out := range map[string]string{
		"nothing":                  "",
		"a line cut short":         "p100\ncnode\nf3\nn/Users/u/code/ap",
		"a field it did not ask":   "p100\ncnode\nf3\nt/Users/u/x\n",
		"a process that is no pid": "pabc\ncnode\n",
		"a name before a process":  "n/Users/u/x\n",
		"an empty line":            "p100\n\ncnode\n",
		"a warning":                "lsof: WARNING: can't stat() nfs file system\n",
	} {
		_, err := readLsof([]byte(out))
		require.ErrorIs(t, err, errLsofOutput, name)
	}
}

func TestDecodingLsofNames(t *testing.T) {
	for printed, want := range map[string][]Open{
		`/h/tab\tdir/x`:           {{Path: "/h/tab\tdir/x"}},
		`/h/line\nfeed/x`:         {{Path: "/h/line\nfeed/x"}},
		`/h/back\\slash/x`:        {{Path: `/h/back\slash/x`}},
		`/h/\xd0\x9f\xd1\x80/x`:   {{Path: "/h/Пр/x"}},
		"/h/Проект/x":             {{Path: "/h/Проект/x"}},
		`/h/c^Aret/x`:             {{Path: "/h/c\x01ret/x"}, {Path: "/h/c^Aret/x"}},
		`/h/a^Ab^Bc/x`:            {{Path: "/h/a\x01b\x02c/x"}, {Path: "/h/a^Ab^Bc/x"}, {Path: "/h", Uncertain: true}},
		`/h/bad\q/x`:              {{Path: "/h", Uncertain: true}},
		`/h/cut\x4`:               {{Path: "/h", Uncertain: true}},
		`/h/fine^/x`:              {{Path: "/h/fine^/x"}},
		"pipe":                    nil,
		`/h/end\`:                 {{Path: "/h", Uncertain: true}},
		`/h/dir/caret^A/and/\xZZ`: {{Path: "/h/dir/caret\x01/and", Uncertain: true}},
	} {
		assert.Equal(t, want, decoded(printed, "", false), printed)
	}
}

func TestOpenIndex(t *testing.T) {
	x := newOpenIndex([]Open{
		{Path: "/h/code/app-old/node_modules/x", Command: "vim"},
		{Path: "/h/code/app/node_modules-backup/y", Command: "cat"},
		{Path: "/h/code/lib/src", Command: "zsh", Cwd: true},
		{Path: "/h/code/lib/node_modules/z.js", Command: "node"},
		{Path: "/h/code/odd", Command: "python", Uncertain: true},
		{Path: "/h/code/deep/node_modules/x", Command: "ruby", Uncertain: true},
		{Path: "/h/work", Command: "fish", Cwd: true, Uncertain: true},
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

	holder, _ = x.holder("/h/code/odd/thing/node_modules", "/h/code/odd/thing")
	assert.Equal(t, unknownHolder, holder, "a name that could not be read may lie below the folder")

	holder, _ = x.holder("/h/code/deep/node_modules", "/h/code/deep")
	assert.Equal(t, "ruby", holder, "what could be read of the name already lies inside")

	holder, _ = x.holder("/h/work/app/target", "/h/work/app")
	assert.Equal(t, unknownHolder, holder, "a process may work in the project")
}

// fakeLsof puts a script in lsof's place for the test.
func fakeLsof(t *testing.T, script string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "lsof")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755))

	was := lsofCommand
	lsofCommand = func(ctx context.Context, args []string) *exec.Cmd {
		return exec.CommandContext(ctx, path, args...)
	}

	t.Cleanup(func() { lsofCommand = was })
}

// An lsof that was stopped, failed or printed what broom cannot read
// gives no list, whatever it had printed; and an error is "may be in
// use", never "not in use".
func TestAnLsofThatDidNotFinishGivesNoList(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands for lsof")
	}

	good := `printf 'p1\ncsh\nf3\nn/h/code/app/node_modules/x\n'`

	for name, script := range map[string]string{
		"stopped at the deadline": good + "\nexec sleep 30\n",
		"failed after printing":   good + "\nexit 1\n",
		"killed by a signal":      good + "\nkill -9 $$\n",
		"printed a warning":       good + "\necho 'lsof: WARNING: something'\n",
		"cut short":               `printf 'p1\ncsh\nf3\nn/h/code/app/node'`,
	} {
		t.Run(name, func(t *testing.T) {
			fakeLsof(t, script)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if name == "stopped at the deadline" {
				ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
				defer cancel()
			}

			_, err := systemOpenFiles(501)(ctx)
			require.ErrorIs(t, err, ErrNoOpenFiles)

			arts := []Artifact{{Project: "/h/other/app"}}
			arts[0].Finding.Path = "/h/other/app/node_modules"
			markInUse(ctx, arts, systemOpenFiles(501))
			assert.Equal(t, unknownHolder, arts[0].Finding.RunningApp, "could not be checked, so may be in use")
		})
	}

	fakeLsof(t, good+"\n")

	opens, err := systemOpenFiles(501)(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Open{{Path: "/h/code/app/node_modules/x", Command: "sh"}}, opens)
}

// lsof runs with a UTF-8 locale and nothing else of broom's
// environment, whatever broom was started with.
func TestLsofRunsInAFixedLocale(t *testing.T) {
	out := filepath.Join(t.TempDir(), "env")
	fakeLsof(t, "env > '"+out+"'\nprintf 'p1\\ncsh\\n'\n")

	t.Setenv("LC_ALL", "C")
	t.Setenv("LANG", "")
	t.Setenv("SECRET", "x")

	_, err := systemOpenFiles(501)(t.Context())
	require.NoError(t, err)

	env, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Contains(t, string(env), "LC_ALL=en_US.UTF-8")
	assert.NotContains(t, string(env), "SECRET")
}
