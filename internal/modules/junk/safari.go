package junk

import (
	"context"
	"errors"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// safariItself is Safari, and nothing that runs from inside its bundle:
// Safari's own executable, by its bundle identifier or by its place in
// the bundle. A helper that lives in Safari.app (SafariLinkExtension in
// Contents/Extensions) runs while Safari is closed, and holds neither
// file of these rules; matching on the bundle's name alone made both
// rules "in use" all the time.
var safariItself = core.App{
	Name: "Safari", BundleIDs: []string{"com.apple.Safari"}, Bundles: []string{"Safari.app/Contents/MacOS"},
}

// heldOpenError is a file of a rule that a process holds open right now, or
// Safari itself running.
type heldOpenError struct{ by string }

func (h heldOpenError) Error() string { return h.by + " has it open: quit it first" }

// errMaybeOpen is the reason when nobody could tell who holds a file.
var errMaybeOpen = errors.New("the list of open files is unavailable, so it may be open")

// safari adds the rules over Safari's history and cookies, of the
// default profile: the only one whose files could be seen here. They
// name exactly the files they take: the history database with the
// files SQLite keeps next to it, and the cookie file in Safari's
// container. Bookmarks (Bookmarks.plist), the Reading List, passwords
// (in the keychain), extensions, tabs and settings are other files,
// which no pattern matches. Both places are protected by macOS: without
// Full Disk Access for the terminal they are listed as "no access".
//
// In use means Safari itself runs, or any process holds one of the
// files open (lsof), at the scan and again right before each file goes.
//
// Safari keeps the state of its iCloud sync of the history, and the
// removals it still has to send, inside History.db itself (the tables
// metadata and history_tombstones). What Safari does when the file is
// gone, on this Mac and on the user's other devices, Apple does not
// document, and it was not tried on a real account: the caution says
// so, and points at Safari's own command, which Apple documents as
// clearing the history on every device.
func (b *builder) safari() {
	history := caution("safari-history", "Safari history (default profile)", catBrowsers,
		"The list of pages visited in Safari's default profile: History.db in ~/Library/Safari, "+
			"with its -wal, -shm and -lock files. Bookmarks, the Reading List, passwords and extensions stay.",
		"The browsing history of this Mac is gone, and the address bar stops suggesting visited pages. "+
			"With Safari in iCloud, broom cannot tell what follows on your other devices: "+
			"Safari may download the history again, or the removal may reach them too. "+
			"To clear it everywhere, use History > Clear History in Safari instead.",
		safariItself)
	history.inspect = openNow(b.env)
	history.Guard = notOpen(b.env)
	b.add(history,
		b.at("Library/Safari", "History.db"),
		b.at("Library/Safari", "History.db-wal"),
		b.at("Library/Safari", "History.db-shm"),
		b.at("Library/Safari", "History.db-lock"))

	cookies := caution("safari-cookies", "Safari cookies (default profile)", catBrowsers,
		"Cookies of Safari's default profile: Cookies.binarycookies in Safari's container.",
		"You are signed out of websites and they forget their settings.",
		safariItself)
	cookies.inspect = openNow(b.env)
	cookies.Guard = notOpen(b.env)
	b.add(cookies, b.at("Library/Containers/com.apple.Safari/Data/Library/Cookies", "Cookies.binarycookies"))
}

// noteMaybeOpen is the note of an entry when nobody could tell which
// processes hold it open.
const noteMaybeOpen = "broom could not tell whether a process holds it open, so it is not selected for you."

// openNow marks an entry a process holds open as in use, by the name of
// that process.
func openNow(e env.Env) func(ctx context.Context, c candidate, f *core.Finding, _ env.Snapshot) {
	return func(ctx context.Context, c candidate, f *core.Finding, _ env.Snapshot) {
		if f.RunningApp != "" || f.Access == core.AccessNone {
			return
		}

		held, err := holdersFor(e)(ctx, []string{c.path})

		switch {
		case err != nil:
			f.RunningApp, f.Note = "an application that may be running", noteMaybeOpen
		case held[c.path] != "":
			f.RunningApp = held[c.path]
		}
	}
}

// notOpen is the guard of the two rules: right before a file goes,
// Safari must not run and no process may hold the file open.
func notOpen(e env.Env) func(context.Context, core.Finding) error {
	return func(ctx context.Context, f core.Finding) error {
		running, err := e.Running(ctx)
		if err != nil {
			return errNoProcesses
		}

		if running.App(safariItself) {
			return heldOpenError{by: safariItself.Name}
		}

		held, err := holdersFor(e)(ctx, []string{f.Path})
		if err != nil {
			return errMaybeOpen
		}

		if name := held[f.Path]; name != "" {
			return heldOpenError{by: name}
		}

		return nil
	}
}
