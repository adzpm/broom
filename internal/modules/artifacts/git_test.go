package artifacts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTrackedIn(t *testing.T) {
	out := strings.Join([]string{
		"dist/app.js", "Vendor/lib/x.go", "build-tools/run.sh", "café/x", "",
	}, "\x00")

	got, err := trackedIn(strings.NewReader(out),
		[]string{"dist", "vendor", "build", "node_modules", "café"})
	require.NoError(t, err)

	assert.Equal(t, map[string]bool{"dist": true, "vendor": true, "café": true}, got,
		"in any letter case, accents written either way; build-tools is not build")

	_, err = trackedIn(strings.NewReader("dist/app.js\x00half"), []string{"dist"})
	require.ErrorIs(t, err, errGitOutput, "output cut short is not an answer")
}

// The real git, when there is one: it answers for what the index
// holds, takes a name with * in it as itself, and runs nothing the
// repository's configuration names: a file system monitor configured
// in .git/config would run a program on every ls-files.
func TestTheRealGitRunsNothingOfTheRepository(t *testing.T) {
	g, ok := systemGit().(commandGit)
	if !ok || g.program == "" {
		t.Skip("no git where broom looks for one")
	}

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	gitIn := func(args ...string) {
		t.Helper()

		cmd := exec.CommandContext(context.Background(), g.program, args...)
		cmd.Dir = dir

		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")

		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}

	for _, rel := range []string{"dist/app.js", "build/out.js", "odd*name/x", "oddXname/y"} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o644))
	}

	gitIn("init", "-q")
	gitIn("add", "dist/app.js", "odd*name/x")

	// What the repository would run, if git were let.
	marker := filepath.Join(dir, "ran")
	hook := filepath.Join(dir, "monitor.sh")
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+marker+"'\necho\n"), 0o755))
	gitIn("config", "core.fsmonitor", hook)
	gitIn("config", "core.hooksPath", dir)

	got, err := g.Tracked(context.Background(), dir, []string{"dist", "DIST", "build", "odd*name", "oddXname"})
	require.NoError(t, err)

	assert.Equal(t, map[string]bool{"dist": true, "DIST": true, "odd*name": true}, got)
	assert.NoFileExists(t, marker, "git ran a program the repository's configuration names")

	_, err = g.Tracked(context.Background(), t.TempDir(), []string{"dist"})
	require.Error(t, err, "outside a repository git cannot tell")
}
