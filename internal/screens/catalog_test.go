package screens

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Screen is one capture: the window, what is done to the sandbox before
// the interface opens, and the keys that are pressed.
type Screen struct {
	// Name is the name of the file, below docs/screens: "01-home",
	// "diskusage/00-main".
	Name       string
	Cols, Rows int
	// NoColor is a screen that is drawn as for NO_COLOR.
	NoColor bool
	// Environment is what else scripts/screens.sh sets for the screen.
	Environment string
	// Before is a shell command run on the sandbox before the interface
	// opens (S is the sandbox, H its home folder).
	Before string
	// Terminal is a screen that only a terminal captures (see
	// scripts/screens.sh).
	Terminal bool
	// Keys are the keys, as screens.sh gives them to key.
	Keys []string
}

// Catalog reads the screens from scripts/screens.sh --list, in the
// repository at root: the script is the one list of them, for both ways
// of capturing.
func Catalog(root string) ([]Screen, error) {
	cmd := exec.CommandContext(context.Background(), "bash", filepath.Join(root, "scripts", "screens.sh"), "--list")

	var out, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &out, &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("scripts/screens.sh --list: %w\n%s", err, stderr.String())
	}

	var list []Screen

	for line := range strings.SplitSeq(strings.TrimRight(out.String(), "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 7 {
			return nil, fmt.Errorf("%w: %q", ErrCatalog, line)
		}

		cols, errCols := strconv.Atoi(f[1])
		rows, errRows := strconv.Atoi(f[2])

		if errCols != nil || errRows != nil {
			return nil, fmt.Errorf("%w: %q", ErrCatalog, line)
		}

		var keys []string
		if f[6] != "" {
			keys = strings.Split(strings.TrimSuffix(f[6], "\x1f"), "\x1f")
		}

		list = append(list, Screen{
			Name:        f[0],
			Cols:        cols,
			Rows:        rows,
			NoColor:     strings.Contains(f[3], "NO_COLOR="),
			Environment: f[3],
			Before:      f[4],
			Terminal:    f[5] == "1",
			Keys:        keys,
		})
	}

	return list, nil
}

// ErrCatalog is returned when scripts/screens.sh --list says something
// that is not a screen.
var ErrCatalog = errors.New("not a line of screens.sh --list")

// Root finds the repository from the folder of a test: the one with the
// go.mod.
func Root() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", os.ErrNotExist
		}

		dir = parent
	}
}
