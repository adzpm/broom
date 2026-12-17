// Package env describes the world a scan or a cleanup runs in: where
// the filesystem root and the home directory are, which processes are
// running and what time it is. Production code gets the real machine
// from System; tests and sandbox runs build an Env over a temporary
// directory, so nothing outside it can be reached.
package env

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SandboxVar names the environment variable that points broom at a
// fixture tree instead of the real machine.
const SandboxVar = "BROOM_SANDBOX"

// sandboxHome is the home directory inside a sandbox root.
const sandboxHome = "Users/sandbox"

// ErrNoHome is returned when the home directory cannot be determined.
var ErrNoHome = errors.New("cannot determine the home directory")

// Env is the environment every module, the engine and the interfaces
// work in. The zero value is not usable; build one with System or
// Sandbox.
type Env struct {
	// Root is the filesystem root: "/" on the real machine, a temporary
	// directory in tests. System-wide paths are built with SysPath.
	Root string
	// Home is the user's home directory, an absolute path below Root.
	Home string
	// ConfigDir holds the user configuration file: ~/Library/Application
	// Support/broom. The settings are saved there.
	ConfigDir string
	// LegacyConfigDirs are where earlier versions kept the
	// configuration: ~/.config/broom, and $XDG_CONFIG_HOME/broom when
	// the variable points somewhere else. A file there is still read,
	// never written.
	LegacyConfigDirs []string
	// UID is the numeric id of the user, used for per-volume Trash folders.
	UID int
	// Procs lists running processes.
	Procs ProcessLister
	// Now is the clock.
	Now func() time.Time
	// Sandboxed is true when Root is not the real filesystem root.
	Sandboxed bool
	// Vars reads an environment variable of the user's session, such as
	// OLLAMA_MODELS, through Var. Nil reads none: a sandbox and a test
	// never see the variables of the real machine.
	Vars func(name string) string
}

// Var returns the value of an environment variable of the session, or
// "" when there is none or the environment reads none.
func (e Env) Var(name string) string {
	if e.Vars == nil {
		return ""
	}

	return e.Vars(name)
}

// System returns the environment of the real machine, or a sandbox
// when the BROOM_SANDBOX variable points at a directory.
func System() (Env, error) {
	if dir := os.Getenv(SandboxVar); dir != "" {
		return Sandbox(dir)
	}

	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return Env{}, ErrNoHome
	}

	home = filepath.Clean(home)

	// The variable is set per shell, so the same user may have run
	// broom with and without it: both places stay candidates.
	legacy := []string{filepath.Join(home, ".config", "broom")}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(xdg) {
		if dir := filepath.Join(filepath.Clean(xdg), "broom"); dir != legacy[0] {
			legacy = append(legacy, dir)
		}
	}

	return Env{
		Root:             "/",
		Home:             home,
		ConfigDir:        SettingsDir(home),
		LegacyConfigDirs: legacy,
		UID:              os.Getuid(),
		Procs:            SystemProcesses{},
		Now:              time.Now,
		Sandboxed:        false,
		Vars:             os.Getenv,
	}, nil
}

// Sandbox returns an environment rooted at dir. The home directory is
// dir/Users/sandbox. Running processes are read from dir/processes.json
// when that file exists; otherwise nothing is running.
func Sandbox(dir string) (Env, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Env{}, err
	}

	// The engine compares resolved paths, so resolve the sandbox root
	// once here (on macOS /var and /tmp are symlinks into /private).
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return Env{}, err
	}

	home := filepath.Join(resolved, sandboxHome)

	return Env{
		Root:             resolved,
		Home:             home,
		ConfigDir:        SettingsDir(home),
		LegacyConfigDirs: []string{filepath.Join(home, ".config", "broom")},
		UID:              os.Getuid(),
		Procs:            fileProcesses{path: filepath.Join(resolved, "processes.json")},
		Now:              time.Now,
		Sandboxed:        true,
	}, nil
}

// SettingsDir is where broom keeps its settings in a home directory:
// ~/Library/Application Support/broom, where a Mac application keeps
// what it is not asked to keep anywhere else.
func SettingsDir(home string) string {
	return filepath.Join(home, "Library", "Application Support", "broom")
}

// HomePath joins elements onto the home directory.
func (e Env) HomePath(elem ...string) string {
	return filepath.Join(append([]string{e.Home}, elem...)...)
}

// SysPath joins elements onto the filesystem root: SysPath("Applications")
// is "/Applications" on the real machine.
func (e Env) SysPath(elem ...string) string {
	return filepath.Join(append([]string{e.Root}, elem...)...)
}

// LogDir is where the removal log lives.
func (e Env) LogDir() string {
	return e.HomePath("Library", "Logs", "broom")
}

// TrashDir is the user's Trash on the home volume.
func (e Env) TrashDir() string {
	return e.HomePath(".Trash")
}

// ConfigPath is the user configuration file.
func (e Env) ConfigPath() string {
	return filepath.Join(e.ConfigDir, "config.json")
}

// Tilde shortens a path below the home directory to the ~ form for display.
func (e Env) Tilde(path string) string {
	if path == e.Home {
		return "~"
	}

	if rest, ok := strings.CutPrefix(path, e.Home+string(filepath.Separator)); ok {
		return "~/" + rest
	}

	return path
}

// Expand turns a leading ~ into the home directory. Other paths are
// returned unchanged.
func (e Env) Expand(path string) string {
	if path == "~" {
		return e.Home
	}

	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(e.Home, rest)
	}

	return path
}

// Running takes a snapshot of the running processes. A failure to list
// processes yields an empty snapshot and the error: callers show the
// error and treat every application as not running.
func (e Env) Running(ctx context.Context) (Snapshot, error) {
	if e.Procs == nil {
		return Snapshot{}, nil
	}

	procs, err := e.Procs.Processes(ctx)
	if err != nil {
		return Snapshot{}, err
	}

	return Snapshot{procs: procs}, nil
}
