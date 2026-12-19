package screens

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ErrTemplateChanged is returned when the sandbox a copy would be made
// from is not as it was built: something outside the test changed it,
// and no screen is drawn from it.
var ErrTemplateChanged = errors.New("the template of the sandbox changed since it was built")

// ErrNotMac is returned where the sandbox cannot be built: its scripts,
// and the extended attributes and the disk images they use, are macOS.
var ErrNotMac = errors.New("the screens are captured on macOS only")

// Pin is the moment the interface believes it is: the clock of every
// capture starts here, so that "6.9 years ago" and a time of day on a
// screen are the same on every machine and in every year.
var Pin = time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)

// Fixture is the sandbox of scripts/sandbox.sh, built once and copied
// (cloned: it costs no time and no room) for every screen. It lives in
// a short path of its own, /tmp/bs.XXXX/s, as it does when screens.sh
// runs, so that a path on a screen is as long as in the other capture.
type Fixture struct {
	// Sandbox is where a screen finds its sandbox.
	Sandbox string
	// Token is what is random in the path (bs.XXXX).
	Token string

	work     string
	template string
	// built is what the template looked like when it was made.
	built uint64
	links [][]string // groups of names of one file

	// clean is what Sandbox looked like when it was made, to know
	// whether a screen changed it: a screen that did not leaves the same
	// sandbox to the next. gone numbers the sandboxes that wait to be
	// removed, which happens in the background.
	clean   uint64
	haveOne bool
	gone    int
	reaping sync.WaitGroup
}

// NewFixture builds the sandbox with the script of the repository in
// root. Close it when done.
func NewFixture(root string) (*Fixture, error) {
	if runtime.GOOS != "darwin" {
		return nil, ErrNotMac
	}

	// A test binary acts only inside the temporary directory
	// (safedelete's guard), which is the folder of the sandbox here, as
	// it is for screens.sh. The guard stays what it is; this is where
	// the sandbox is.
	if err := os.Setenv("TMPDIR", "/tmp"); err != nil {
		return nil, err
	}

	// The captures are in UTC, as Pin is: a date on a screen, and the
	// dates the script writes (touch -t), are the same in every time
	// zone. The processes the test starts read TZ; the interface reads
	// time.Local, which was set when the process started.
	if err := os.Setenv("TZ", "UTC"); err != nil {
		return nil, err
	}

	time.Local = time.UTC //nolint:gosmopolitan // the captures are in UTC, on purpose

	// Motion is off, as screens.sh has it, so that a capture never
	// catches a screen half way in.
	if err := os.Setenv("BROOM_REDUCED_MOTION", "1"); err != nil {
		return nil, err
	}

	// The uninstaller looks at what command line tools the machine has
	// (the folders of PATH): the screens do not depend on the user's.
	if err := os.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin"); err != nil {
		return nil, err
	}

	work, token, err := workDir()
	if err != nil {
		return nil, err
	}

	f := &Fixture{
		Sandbox:  filepath.Join(work, "s"),
		Token:    token,
		work:     work,
		template: filepath.Join(work, "template"),
	}

	if err := f.build(root); err != nil {
		_ = f.close()

		return nil, err
	}

	if f.built, err = fingerprint(f.template); err != nil {
		_ = f.close()

		return nil, err
	}

	return f, nil
}

// workDir makes /tmp/bs.NNNN and returns it with its name, like the mktemp of the script (a short
// place, so that the paths of the sandbox on screen are short). Every
// run has a directory of its own: runs go in parallel.
func workDir() (string, string, error) {
	const digits = "0123456789" // not letters: a language may write those in its own letters

	const attempts, length = 100, 4

	var err error

	for range attempts {
		b := make([]byte, length)
		for i := range b {
			b[i] = digits[rand.IntN(len(digits))]
		}

		token := "bs." + string(b)
		dir := filepath.Join("/tmp", token)

		if err = os.Mkdir(dir, 0o700); err == nil {
			return dir, token, nil
		}

		if !errors.Is(err, fs.ErrExist) {
			break
		}
	}

	return "", "", err
}

// build runs scripts/sandbox.sh at the place a sandbox will be, and puts
// the result aside as the template. The links of the sandbox (a link to
// a folder in it) name the place it is built at, which is where every
// copy goes.
func (f *Fixture) build(root string) error {
	started := time.Now()

	cmd := exec.CommandContext(context.Background(), "sh", filepath.Join(root, "scripts", "sandbox.sh"), f.Sandbox)

	cmd.Env = append(os.Environ(), "LC_ALL=C")

	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("scripts/sandbox.sh: %w\n%s", err, out)
	}

	finished := time.Now()

	if err := os.Rename(f.Sandbox, f.template); err != nil {
		return err
	}

	if err := trimAllocation(f.template); err != nil {
		return err
	}

	// What the script just made is new, and the clock of the captures
	// stands at Pin: move it to just before Pin, in the same order and
	// at the same distances. What it made old (a file from 2019) stays.
	//
	// An empty folder is not moved: it keeps the time it was made. The
	// sandbox lives in /tmp, and macOS's daily cleaner of /tmp
	// (/usr/libexec/tmp_cleaner, launchd's com.apple.tmp_cleaner, at
	// midnight) removes every empty folder there not changed in three
	// days, by the real clock, not the one of the captures: a run that
	// crossed midnight lost the empty folders of the repositories, and
	// git no longer saw them. A file is safe: the cleaner takes one only
	// when its status changed three days ago as well, which a file made
	// now never has (see cleanedFromTmp).
	shift := Pin.Sub(finished)

	return filepath.WalkDir(f.template, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		if info.Mode().Type() == fs.ModeSymlink {
			return nil
		}

		if d.IsDir() && isEmpty(path) {
			return nil
		}

		if mod := info.ModTime(); !mod.Before(started) {
			at := mod.Add(shift)
			if err := os.Chtimes(path, at, at); err != nil {
				return err
			}
		}

		return f.noteLinks(path, info)
	})
}

// noteLinks remembers the names of a file that has several, to make
// them again in a copy: a clone of a folder keeps each name apart.
func (f *Fixture) noteLinks(path string, info fs.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || st.Nlink < 2 {
		return nil
	}

	rel, err := filepath.Rel(f.template, path)
	if err != nil {
		return err
	}

	for i, group := range f.links {
		other, err := os.Lstat(filepath.Join(f.template, group[0]))
		if err != nil {
			return err
		}

		if os.SameFile(other, info) {
			f.links[i] = append(group, rel)

			return nil
		}
	}

	f.links = append(f.links, []string{rel})

	return nil
}

// Fresh returns a sandbox that is as the template is: the one the last
// screen used, when that screen changed nothing in it, and a new copy
// otherwise. A copy takes no time and no room, but removing the one it
// replaces does, so that is left to the background.
func (f *Fixture) fresh() (string, error) {
	if f.haveOne {
		now, err := fingerprint(f.Sandbox)
		if err == nil && now == f.clean {
			return f.Sandbox, nil
		}

		if err := f.discard(); err != nil {
			return "", err
		}
	}

	if now, err := fingerprint(f.template); err != nil || now != f.built {
		return "", fmt.Errorf("%w (%s)", ErrTemplateChanged, f.template)
	}

	if err := clone(f.template, f.Sandbox); err != nil {
		return "", err
	}

	for _, group := range f.links {
		first := filepath.Join(f.Sandbox, group[0])

		for _, name := range group[1:] {
			path := filepath.Join(f.Sandbox, name)
			if err := os.Remove(path); err != nil {
				return "", err
			}

			if err := os.Link(first, path); err != nil {
				return "", err
			}
		}
	}

	var err error

	if f.clean, err = fingerprint(f.Sandbox); err != nil {
		return "", err
	}

	f.haveOne = true

	return f.Sandbox, nil
}

// discard sets the sandbox aside and has it removed in the background,
// whatever it did to the permissions of what is in it (a folder without
// access, files that are not to be written).
func (f *Fixture) discard() error {
	f.gone++
	aside := filepath.Join(f.work, fmt.Sprintf("gone.%d", f.gone))

	if err := os.Rename(f.Sandbox, aside); err != nil {
		return err
	}

	f.haveOne = false

	f.reaping.Go(func() { _ = removeAll(aside) })

	return nil
}

// fingerprint says what is in a tree, as far as a screen may change it:
// the names, the kinds, the permissions, the sizes, the times of
// change. Reading a tree changes none of them.
func fingerprint(root string) (uint64, error) {
	h := fnv.New64a()

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// A folder without access: it is part of the picture.
			fmt.Fprintf(h, "%s\x00!\n", path)

			return filepath.SkipDir
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		var links any
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			links = st.Nlink // its type is that of the system's
		}

		fmt.Fprintf(h, "%s\x00%o\x00%d\x00%d\x00%v\n", path, info.Mode(), info.Size(), info.ModTime().UnixNano(), links)

		return nil
	})

	return h.Sum64(), err
}

// Close removes everything the fixture made.
func (f *Fixture) close() error {
	if f.work == "" || !strings.HasPrefix(filepath.Base(f.work), "bs.") {
		return nil
	}

	f.reaping.Wait()

	return removeAll(f.work)
}

// removeAll removes a tree whose folders may have lost their
// permissions. Only what is under path.
func removeAll(path string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	// A folder is made writable before it is read, so that what is in
	// it can go.
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, _ error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}

		return nil
	})

	return os.RemoveAll(path)
}

// isEmpty reports whether a folder holds nothing.
func isEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)

	return err == nil && len(entries) == 0
}
