package large

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The arguments broom gives lsof make it print the program of each
// process (the descriptor and the name fields, without which there is
// no "txt" entry to read): run as broom runs it, lsof names the program
// of a child process this test starts.
func TestLsofNamesTheProgramOfAProcess(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	path := filepath.Join(dir, "held.log")
	require.NoError(t, os.WriteFile(path, []byte("x\n"), 0o600))

	child := exec.CommandContext(t.Context(), "/usr/bin/tail", "-f", path)
	require.NoError(t, child.Start())
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })

	require.Eventually(t, func() bool {
		out, err := exec.CommandContext(t.Context(), lsofPath, openFilesArgs(os.Getuid())...).Output()
		if err != nil {
			return false
		}

		r := lsofReader{open: map[fileKey]string{}, programs: map[int]string{}}

		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			if line := sc.Text(); line != "" {
				r.field(line[0], line[1:])
			}
		}

		r.process()

		return r.programs[child.Process.Pid] == "/usr/bin/tail"
	}, 5*time.Second, 50*time.Millisecond, "lsof did not name the program of process %d", child.Process.Pid)
}
