package junk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// holdOpen starts a child process that holds the file at path open,
// and returns the name lsof gives it. The child goes with the test.
func holdOpen(t *testing.T, path string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "/usr/bin/tail", "-f", path)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	// tail opens the file right after it starts.
	require.Eventually(t, func() bool {
		open, err := systemOpenFiles(context.Background(), os.Getuid())

		return err == nil && open[path] != ""
	}, 5*time.Second, 50*time.Millisecond, "the child never held %s open", path)

	return "tail"
}

// scratch is a folder for the files of a test, its path without a link.
func scratch(t *testing.T) string {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	return dir
}

// lsof, as broom runs it, lists a file another process holds open, by
// its path, with that process as its holder; and no longer once that
// process is gone. It only reads.
func TestLsofListsAFileAnotherProcessHoldsOpen(t *testing.T) {
	path := filepath.Join(scratch(t), "agent.log")
	require.NoError(t, os.WriteFile(path, []byte("x\n"), 0o600))

	cmd := exec.CommandContext(t.Context(), "/usr/bin/tail", "-f", path)
	require.NoError(t, cmd.Start())

	require.Eventually(t, func() bool {
		open, err := systemOpenFiles(context.Background(), os.Getuid())

		return err == nil && open[path] == "tail"
	}, 5*time.Second, 50*time.Millisecond)

	require.NoError(t, cmd.Process.Kill())
	_ = cmd.Wait()

	open, err := systemOpenFiles(context.Background(), os.Getuid())
	require.NoError(t, err)
	assert.Empty(t, open[path], "once the process is gone, nobody holds it")
}

// What broom itself holds open, and the folder it works in (which its
// lsof works in too), is nobody's hold: broom started from inside a
// cache folder does not keep that folder for itself.
func TestBroomsOwnFilesAreNobodysHold(t *testing.T) {
	dir := scratch(t)
	path := filepath.Join(dir, "own.log")

	file, err := os.Create(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = file.Close() })

	t.Chdir(dir)

	open, err := systemOpenFiles(context.Background(), os.Getuid())
	require.NoError(t, err)
	assert.Empty(t, open[path], "a file broom holds")
	assert.Empty(t, open[dir], "the folder broom and its lsof work in")
}

// A name of letters outside ASCII is printed as it is, in the fixed
// UTF-8 locale broom gives lsof, and so compares with the entry's path.
// A name with a line feed, a tab or a backslash, which lsof prints
// escaped, is read back to the name it is.
func TestNamesLsofPrintsOtherwiseAreSeenOpen(t *testing.T) {
	dir := scratch(t)

	for _, name := range []string{"Журнал café.log", "new\nline.log", "tab\tx.log", `back\slash.log`} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("x\n"), 0o600))

		assert.Equal(t, "tail", holdOpen(t, path), name)
	}
}

// lsof that does not answer in time is no answer.
func TestLsofThatHangsIsNoAnswer(t *testing.T) {
	before, timeout := lsofCommand, lsofTimeout

	t.Cleanup(func() { lsofCommand, lsofTimeout = before, timeout })

	lsofCommand = func(ctx context.Context, _ []string) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sleep", "30")
	}
	lsofTimeout = 200 * time.Millisecond

	start := time.Now()
	_, err := systemOpenFiles(context.Background(), os.Getuid())

	require.ErrorIs(t, err, errNoOpenFiles)
	assert.Less(t, time.Since(start), 10*time.Second)
}

// In the fixed locale broom gives it, lsof prints a name outside ASCII
// as it is, not as \xNN escapes: what it prints is the path itself.
// (unescapeName reads the escapes back too, should a locale ever print
// them.)
func TestTheFixedLocalePrintsANameAsItIs(t *testing.T) {
	t.Setenv("LC_ALL", "C")

	path := filepath.Join(scratch(t), "Журнал café.log")
	require.NoError(t, os.WriteFile(path, []byte("x\n"), 0o600))

	child := exec.CommandContext(t.Context(), "/usr/bin/tail", "-f", path)
	require.NoError(t, child.Start())
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })

	require.Eventually(t, func() bool {
		cmd := lsofCommand(context.Background(), []string{"-n", "-P", "-w", "-a", "-p",
			strconv.Itoa(child.Process.Pid), "-F", "n"})
		cmd.Env = lsofEnv

		out, err := cmd.Output()

		return err == nil && strings.Contains(string(out), "\nn"+path+"\n")
	}, 5*time.Second, 50*time.Millisecond, "lsof did not print %q as it is", path)
}

// broom gives the lsof it runs its own fixed locale, whatever locale
// broom was started in: a stand-in for lsof that prints its LC_ALL as
// an open file shows what it was given.
func TestLsofIsRunInTheFixedLocale(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	t.Setenv("LANG", "C")

	before := lsofCommand

	t.Cleanup(func() { lsofCommand = before })

	lsofCommand = func(ctx context.Context, _ []string) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sh", "-c", `printf 'p1\ncenv\nn/%s\n' "$LC_ALL"`)
	}

	open, err := systemOpenFiles(context.Background(), os.Getuid())
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"/en_US.UTF-8": "env"}, open)
}

// The arguments broom gives lsof for every open file make it print the
// program of each process (the descriptor field, without which there
// is no "txt" entry to read): run as broom runs it, lsof names the
// program of a child process this test starts.
func TestLsofNamesTheProgramOfAProcess(t *testing.T) {
	path := filepath.Join(scratch(t), "held.log")
	require.NoError(t, os.WriteFile(path, []byte("x\n"), 0o600))

	child := exec.CommandContext(t.Context(), "/usr/bin/tail", "-f", path)
	require.NoError(t, child.Start())
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })

	require.Eventually(t, func() bool {
		cmd := lsofCommand(context.Background(), openFilesArgs(os.Getuid()))
		cmd.Env = lsofEnv

		out, err := cmd.Output()
		if err != nil {
			return false
		}

		for _, p := range readProcesses(out) {
			if p.pid == child.Process.Pid {
				return p.exe == "/usr/bin/tail"
			}
		}

		return false
	}, 5*time.Second, 50*time.Millisecond, "lsof did not name the program of process %d", child.Process.Pid)
}
