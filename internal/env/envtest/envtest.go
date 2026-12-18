// Package envtest builds throwaway environments for tests: a fake
// filesystem root with a home directory inside the test's temporary
// directory, a fixed process list and a fixed clock.
package envtest

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/adzpm/broom/internal/env"
)

// Modes of what the helpers create.
const (
	dirMode  = 0o755
	fileMode = 0o644
)

// Epoch is the time every test environment reports.
var Epoch = time.Date(2026, time.January, 2, 15, 4, 5, 0, time.UTC)

// New returns an environment rooted in a fresh temporary directory.
// The home directory exists; nothing else does.
func New(t *testing.T, procs ...env.Proc) env.Env {
	t.Helper()

	// On macOS the temporary directory is reached through a symbolic
	// link (/var -> /private/var); the engine works on resolved paths.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	return At(t, root, procs...)
}

// At returns an environment rooted in root, a directory whose path has
// no symbolic link in it. The home directory exists.
func At(t *testing.T, root string, procs ...env.Proc) env.Env {
	t.Helper()

	home := filepath.Join(root, "Users", "test")
	Mkdir(t, home)

	return env.Env{
		Root:             root,
		Home:             home,
		ConfigDir:        env.SettingsDir(home),
		LegacyConfigDirs: []string{filepath.Join(home, ".config", "broom")},
		UID:              os.Getuid(),
		Procs:            env.StaticProcesses(procs),
		Now:              func() time.Time { return Epoch },
		Sandboxed:        true,
	}
}

// Mkdir creates a directory and its parents.
func Mkdir(t *testing.T, path string) {
	t.Helper()

	err := os.MkdirAll(path, dirMode)
	if err != nil {
		t.Fatal(err)
	}
}

// Write creates a file of the given size, and its parent directories.
func Write(t *testing.T, path string, size int) {
	t.Helper()

	Mkdir(t, filepath.Dir(path))

	err := os.WriteFile(path, make([]byte, size), fileMode)
	if err != nil {
		t.Fatal(err)
	}
}

// Symlink creates a symbolic link at path pointing to target.
func Symlink(t *testing.T, target, path string) {
	t.Helper()

	Mkdir(t, filepath.Dir(path))

	err := os.Symlink(target, path)
	if err != nil {
		t.Fatal(err)
	}
}

// Exists reports whether path exists, without following a final link.
func Exists(t *testing.T, path string) bool {
	t.Helper()

	_, err := os.Lstat(path)

	return err == nil
}
