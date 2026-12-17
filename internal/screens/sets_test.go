package screens

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Kind says how much of the screens a language has captures of.
type Kind int

const (
	// Layout is the screens that show whether the words of a language
	// fit: the confirmations, the wide screens, the settings. Most
	// languages have these only.
	Layout Kind = iota
	// Full is every screen, as for English.
	Full
)

// layout names the screens of the Layout kind.
var layout = []string{
	"07-confirm-one", "08-confirm", "09-confirm-scrolled", "12-confirm-with-warnings", "containers-04-confirm",
	"containers-06-everything",
	"14-wide-no-color", "16-confirm-wide", "17-summary-wide",
	"diskusage/07-confirm", "diskusage/14-volume-confirm", "diskusage/18-wide", "diskusage/19-volume-page",
	"artifacts-09-confirm", "artifacts-11-wide-no-color",
	"diskusage/21-snapshot-selected", "diskusage/23-snapshot-confirm", "diskusage/24-snapshot-summary",
	"dupes-17-confirm", "dupes-18-confirm-small-scrolled", "dupes-21-confirm-before-change",
	"dupes-23-wide-no-color", "dupes-24-wide-confirm",
	"large-12-confirm", "large-15-wide-no-color",
	"settings-01-main", "settings-02-motion", "settings-03-limit", "settings-04-limit-refused",
	"settings-05-exclusions", "settings-06-stop-protecting", "settings-07-rules", "settings-08-wide",
	"settings-09-home-config-not-read", "settings-10-config-not-read",
	"startup-05-confirm-disable", "startup-08-confirm-enable", "startup-11-confirm-remove-broken",
	"startup-15-confirm-remove-empty", "startup-29-open-settings-in-sandbox", "startup-32-wide-no-color",
	"undo-09-confirm", "undo-10-confirm-keep-both", "undo-11-confirm-wide", "undo-12-list-wide",
	"undo-18-confirm-folder-first",
	"uninstall-14-confirm", "uninstall-15-confirm-scrolled", "uninstall-26-orphans-confirm", "uninstall-28-wide",
	"updates-04-checked", "updates-09-app-store-in-sandbox", "updates-11-wide-no-color",
}

// ByHand are the captures in docs/screens that no script makes: the
// output of commands, pasted.
var ByHand = []string{
	"startup-33-cli-list", "startup-34-cli-actions", "diskusage/26-cli-snapshots",
	"undo-cli-1-list", "undo-cli-2-dry-run", "undo-cli-3-list-after", "undo-cli-4-restore", "undo-cli-5-folder-first",
	"uninstall-29-command-line",
}

// Dir is where the captures of a language are: English is the folder
// of the screens itself, every other language has a folder of its own.
func Dir(root, language string) string {
	dir := filepath.Join(root, "docs", "screens")
	if language == "en" {
		return dir
	}

	return filepath.Join(dir, language)
}

// Languages lists the languages that have captures: English, and a folder
// for each of the others.
func Languages(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "docs", "screens"))
	if err != nil {
		return nil, err
	}

	list := []string{"en"}

	for _, e := range entries {
		if e.IsDir() && e.Name() != "diskusage" {
			list = append(list, e.Name())
		}
	}

	slices.Sort(list[1:])

	return list, nil
}

// KindOf says what a language has captures of: everything where it has
// the review of the junk cleanup, the layout screens otherwise.
func KindOf(root, language string) Kind {
	if _, err := os.Stat(filepath.Join(Dir(root, language), "02-review.txt")); err == nil {
		return Full
	}

	return Layout
}

// Set picks the screens of a kind from the catalog, those that a test
// can capture.
func Set(catalog []Screen, kind Kind) []Screen {
	var set []Screen

	for _, sc := range catalog {
		if sc.Terminal {
			continue
		}

		if kind == Full || slices.Contains(layout, sc.Name) {
			set = append(set, sc)
		}
	}

	return set
}

// Stale lists the captures of a language that no screen makes any more:
// files of the folder that are neither a screen of the catalog nor made
// by hand.
func Stale(root, language string, catalog []Screen) ([]string, error) {
	known := map[string]bool{}
	for _, sc := range catalog {
		known[sc.Name] = true
	}

	for _, name := range ByHand {
		known[name] = true
	}

	dir := Dir(root, language)

	var stale []string

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			// Another language's folder, below English.
			if language == "en" && path != dir && filepath.Base(filepath.Dir(path)) == "screens" && d.Name() != "diskusage" {
				return filepath.SkipDir
			}

			return nil
		}

		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}

		if name, ok := strings.CutSuffix(filepath.ToSlash(rel), ".txt"); ok && !known[name] {
			stale = append(stale, rel)
		}

		return nil
	})

	return stale, err
}
