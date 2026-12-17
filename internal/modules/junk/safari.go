package junk

import "github.com/adzpm/broom/internal/core"

// safari adds the rules over Safari's history and cookies. They name
// exactly the files they take: the history database with the files
// SQLite keeps next to it, and the cookie file in Safari's container.
// Bookmarks (Bookmarks.plist), the Reading List, passwords (in the
// keychain), extensions, tabs and settings are other files, which no
// pattern matches. Both places are protected by macOS: without Full
// Disk Access for the terminal they are listed as "no access".
//
// Safari keeps the state of its iCloud sync of the history, and the
// removals it still has to send, inside History.db itself (the tables
// metadata and history_tombstones). What Safari does when the file is
// gone, on this Mac and on the user's other devices, Apple does not
// document, and it was not tried on a real account: the caution says
// so, and points at Safari's own command, which Apple documents as
// clearing the history on every device.
func (b *builder) safari(safari core.App) {
	b.add(caution("safari-history", "Safari history", catBrowsers,
		"The list of pages visited in Safari: History.db in ~/Library/Safari, with its -wal, -shm and -lock files. "+
			"Bookmarks, the Reading List, passwords and extensions stay.",
		"The browsing history of this Mac is gone, and the address bar stops suggesting visited pages. "+
			"With Safari in iCloud, broom cannot tell what follows on your other devices: "+
			"Safari may download the history again, or the removal may reach them too. "+
			"To clear it everywhere, use History > Clear History in Safari instead.",
		safari),
		b.at("Library/Safari", "History.db"),
		b.at("Library/Safari", "History.db-wal"),
		b.at("Library/Safari", "History.db-shm"),
		b.at("Library/Safari", "History.db-lock"))
	b.add(caution("safari-cookies", "Safari cookies", catBrowsers,
		"Cookies of Safari: Cookies.binarycookies in Safari's container.",
		"You are signed out of websites and they forget their settings.",
		safari),
		b.at("Library/Containers/com.apple.Safari/Data/Library/Cookies", "Cookies.binarycookies"))
}
