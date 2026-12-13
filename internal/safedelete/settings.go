package safedelete

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/adzpm/broom/internal/env"
)

// The settings file is the one file broom writes that is not the
// removal log, and writing over a file destroys what it held: so it is
// written here, where every change to the disk is made, and only to the
// one place it belongs. This changes nothing of the engine.

// ErrSettingsPath is returned when the settings file, or a folder on
// the way to it, is not what it should be (a symbolic link, a folder
// where the file should be), so it is not written over.
var ErrSettingsPath = errors.New("the settings file is not a plain file in a plain folder")

// The modes of the settings file and of the folder made for it: the
// user's alone.
const (
	settingsMode    fs.FileMode = 0o600
	settingsDirMode fs.FileMode = 0o700
)

// WriteSettings saves the settings of an environment to
// e.ConfigPath(), atomically: the text goes into a new file in the
// same folder, which is synced and then renamed over the old one, so
// that the file is at every moment either the old settings or the new
// ones, never half of each. The file is the user's alone (0600). The
// folder is made when it is missing; a symbolic link on the way from
// the home folder, or anything but a plain file at the path, is
// refused. Inside a test binary only a home in the temporary
// directory is written to.
func WriteSettings(e env.Env, data []byte) error {
	path := e.ConfigPath()
	dir := filepath.Dir(path)

	err := settingsPlace(e, dir)
	if err != nil {
		return err
	}

	err = guard(dir)
	if err != nil {
		return err
	}

	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: %s", ErrSettingsPath, path)
	}

	tmp, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return fmt.Errorf("cannot save the settings: %w", err)
	}

	done := false

	defer func() {
		if !done {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	err = writeSynced(tmp, data)
	if err != nil {
		return fmt.Errorf("cannot save the settings: %w", err)
	}

	err = os.Rename(tmp.Name(), path)
	if err != nil {
		return fmt.Errorf("cannot save the settings: %w", err)
	}

	done = true

	syncDir(dir)

	return nil
}

func writeSynced(f *os.File, data []byte) error {
	err := f.Chmod(settingsMode)
	if err == nil {
		_, err = f.Write(data)
	}

	if err == nil {
		err = f.Sync()
	}

	if cerr := f.Close(); err == nil {
		err = cerr
	}

	return err
}

// settingsPlace makes the folder of the settings, and checks that no
// folder from the home folder down to it is a symbolic link.
func settingsPlace(e env.Env, dir string) error {
	rel, err := filepath.Rel(e.Home, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("%w: %s is not inside the home folder", ErrSettingsPath, dir)
	}

	err = guard(dir)
	if err != nil {
		return err
	}

	at := e.Home

	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		at = filepath.Join(at, part)

		_, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			err = os.Mkdir(at, settingsDirMode)
			if err != nil && !errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("cannot save the settings: %w", err)
			}
		}

		// Looked at again after it was made: what is there now is
		// what the file goes into.
		fi, err := os.Lstat(at)
		if err != nil {
			return fmt.Errorf("cannot save the settings: %w", err)
		}

		if !fi.IsDir() {
			return fmt.Errorf("%w: %s", ErrSettingsPath, at)
		}
	}

	return nil
}

// syncDir makes the rename last: a crash right after it does not bring
// the old file back.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}

	_ = d.Sync()
	_ = d.Close()
}
