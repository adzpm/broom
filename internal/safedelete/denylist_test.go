package safedelete

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// homeRule may touch anything below the home directory, as far as the
// rule is concerned. Only the denylist stands in its way.
func homeRule(f *fixture) core.Rule {
	return core.Rule{ID: "everything", Roots: []core.Root{{Path: f.env.Home, AllowSelf: true}}}
}

func TestDenylistWinsOverEveryRule(t *testing.T) {
	f := newFixture(t)
	rule := homeRule(f)
	home := f.env.HomePath

	for _, path := range []string{
		home("Documents", "thesis.txt"),
		home("Desktop", "todo.txt"),
		home("Downloads", "installer.dmg"),
		home("Pictures", "Photos Library.photoslibrary", "database", "Photos.sqlite"),
		home("Movies", "holiday.mov"),
		home("Music", "song.mp3"),
		home(".ssh", "id_ed25519"),
		home(".gnupg", "private-keys-v1.d", "key"),
		home(".aws", "credentials"),
		home("Library", "Keychains", "login.keychain-db"),
		home("Library", "Mobile Documents", "com~apple~CloudDocs", "file"),
		home("Library", "CloudStorage", "Dropbox", "file"),
		home("Library", "Mail", "V10", "mbox"),
		home("Library", "Messages", "chat.db"),
		home("Library", "Logs", "broom", "removals.jsonl"),
		home("Library", "Preferences", "com.example.plist"),
		home("Library", "Application Support", "App", "data"),
		home("Projects", "Backups.backupdb", "mac", "file"),
		home("plain", "file"),
	} {
		envtest.Write(t, path, 10)
	}

	const (
		permanent = core.DisposalPermanent
		trash     = core.DisposalTrash
	)

	tests := []struct {
		name     string
		path     string
		disposal core.Disposal
		denied   bool
	}{
		// The directories themselves, whatever the disposal.
		{"home itself", f.env.Home, trash, true},
		{"Documents itself", home("Documents"), trash, true},
		{"Desktop itself", home("Desktop"), permanent, true},
		{"Library itself", home("Library"), trash, true},
		{"Application Support itself", home("Library", "Application Support"), trash, true},
		{"Preferences itself", home("Library", "Preferences"), permanent, true},

		// The user's own files: never permanently, Trash is allowed.
		{"file in Documents, permanent", home("Documents", "thesis.txt"), permanent, true},
		{"file in Documents, trash", home("Documents", "thesis.txt"), trash, false},
		{"file in Desktop, permanent", home("Desktop", "todo.txt"), permanent, true},
		{"file in Downloads, permanent", home("Downloads", "installer.dmg"), permanent, true},
		{"file in Movies, permanent", home("Movies", "holiday.mov"), permanent, true},
		{"file in Movies, trash", home("Movies", "holiday.mov"), trash, false},
		{"file in Music, permanent", home("Music", "song.mp3"), permanent, true},

		// Trees nothing may enter.
		{"ssh key, trash", home(".ssh", "id_ed25519"), trash, true},
		{"ssh directory", home(".ssh"), trash, true},
		{"gnupg key", home(".gnupg", "private-keys-v1.d", "key"), permanent, true},
		{"aws credentials", home(".aws", "credentials"), trash, true},
		{"keychain", home("Library", "Keychains", "login.keychain-db"), trash, true},
		{"iCloud Drive", home("Library", "Mobile Documents", "com~apple~CloudDocs", "file"), trash, true},
		{"cloud storage", home("Library", "CloudStorage", "Dropbox", "file"), trash, true},
		{"mail store", home("Library", "Mail", "V10", "mbox"), trash, true},
		{"messages", home("Library", "Messages", "chat.db"), permanent, true},
		{"broom's own log", home("Library", "Logs", "broom", "removals.jsonl"), permanent, true},

		// Protected by name, wherever they are.
		{
			"inside a photo library",
			home("Pictures", "Photos Library.photoslibrary", "database", "Photos.sqlite"), trash, true,
		},
		{"a photo library itself", home("Pictures", "Photos Library.photoslibrary"), trash, true},
		{"inside a Time Machine store", home("Projects", "Backups.backupdb", "mac", "file"), trash, true},

		// Entries inside the containers are fine when a rule covers them.
		{"a preference file", home("Library", "Preferences", "com.example.plist"), permanent, false},
		{"application data", home("Library", "Application Support", "App"), trash, false},
		{"an ordinary file", home("plain", "file"), permanent, false},

		// Other spellings of a protected path.
		{"letter case", home("documents", "thesis.txt"), permanent, true},
		{"letter case of a tree", home(".SSH", "id_ed25519"), trash, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := f.itemFor(rule, tt.path, tt.disposal)
			err := f.engine.Plan([]Item{it})[0].Err

			if tt.denied {
				require.ErrorIs(t, err, ErrProtected)

				var denied *DeniedError
				require.ErrorAs(t, err, &denied)
				assert.NotEmpty(t, denied.Reason)

				return
			}

			// Spellings that only exist on a case-insensitive volume
			// vanish elsewhere; anything but a protection error is fine.
			assert.NotErrorIs(t, err, ErrProtected)
		})
	}

	// Run all of the denied ones for real: nothing may move.
	var items []Item

	for _, tt := range tests {
		if tt.denied {
			items = append(items, f.itemFor(rule, tt.path, tt.disposal))
		}
	}

	for _, r := range f.run(items...) {
		assert.NotEqual(t, OutcomeRemoved, r.Outcome, r.Item.Finding.Path)
		assert.NotEqual(t, OutcomeTrashed, r.Outcome, r.Item.Finding.Path)
	}

	assert.FileExists(t, home("Documents", "thesis.txt"))
	assert.FileExists(t, home(".ssh", "id_ed25519"))
	assert.FileExists(t, home("Library", "Keychains", "login.keychain-db"))
}

func TestDirectoriesAboveAProtectedPathAreProtected(t *testing.T) {
	f := newFixture(t)
	rule := core.Rule{ID: "whole-disk", Roots: []core.Root{{Path: f.env.Root, AllowSelf: true}}}

	envtest.Write(t, f.env.HomePath(".ssh", "id"), 10)

	for _, path := range []string{
		f.env.Root,
		filepath.Dir(f.env.Home), // /Users
		f.env.Home,
		f.env.HomePath(".ssh"),
	} {
		results := f.run(f.itemFor(rule, path, core.DisposalTrash))
		require.ErrorIs(t, results[0].Err, ErrProtected, path)
	}

	assert.FileExists(t, f.env.HomePath(".ssh", "id"))
}

func TestDenylistByIdentity(t *testing.T) {
	// A second name for a protected directory is caught by what the
	// directory is, not by how the path is spelled.
	f := newFixture(t)

	docs := f.env.HomePath("Documents")
	envtest.Write(t, filepath.Join(docs, "thesis.txt"), 10)
	envtest.Write(t, f.env.HomePath(".ssh", "id"), 10)

	// A symbolic link above the rule root that leads into Documents.
	sideDoor := filepath.Join(f.env.Root, "side-door")
	keys := filepath.Join(f.env.Root, "keys")

	envtest.Symlink(t, docs, sideDoor)
	envtest.Symlink(t, f.env.HomePath(".ssh"), keys)

	f.engine.deny.refresh()

	for _, tt := range []struct {
		root, path string
		disposal   core.Disposal
	}{
		{sideDoor, filepath.Join(sideDoor, "thesis.txt"), core.DisposalPermanent},
		{keys, filepath.Join(keys, "id"), core.DisposalTrash},
	} {
		rule := core.Rule{ID: "door", Roots: []core.Root{{Path: tt.root}}}
		results := f.run(f.itemFor(rule, tt.path, tt.disposal))
		require.ErrorIs(t, results[0].Err, ErrProtected, tt.path)
	}

	assert.FileExists(t, filepath.Join(docs, "thesis.txt"))
	assert.FileExists(t, f.env.HomePath(".ssh", "id"))
}

func TestDirectoryHoldingAProtectedPathIsNotEmptied(t *testing.T) {
	f := newFixture(t)

	// The rule covers the whole home and the finding is a directory
	// that happens to hold a photo library deep inside.
	dir := f.env.HomePath("stuff")
	envtest.Write(t, filepath.Join(dir, "junk"), 10)
	envtest.Write(t, filepath.Join(dir, "deep", "Family.photoslibrary", "db"), 10)

	results := f.run(f.itemFor(homeRule(f), dir, core.DisposalPermanent))

	assert.Equal(t, OutcomeFailed, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrProtected)
	assert.NoFileExists(t, filepath.Join(dir, "junk"))
	assert.FileExists(t, filepath.Join(dir, "deep", "Family.photoslibrary", "db"))
}

func TestRealMachineIsProtectedInsideASandbox(t *testing.T) {
	// The protections of the real machine apply on top of the sandbox's.
	e := envtest.New(t)
	d := New(e).deny

	for _, path := range []string{"/", "/System/Library", "/usr/bin/true", "/Library", "/Applications"} {
		require.ErrorIs(t, d.byName(path, core.DisposalTrash), ErrProtected, path)
	}
}

func TestExclusions(t *testing.T) {
	e := envtest.New(t)
	root := e.HomePath("Library", "Caches")
	keep := filepath.Join(root, "com.example.keep")

	f := newFixture(t)
	f.env, f.root = e, root
	f.engine = New(e, WithExclusions([]string{keep, filepath.Join(root, "group", "inner")}))
	f.rule.Roots = []core.Root{{Path: root}}

	envtest.Write(t, filepath.Join(keep, "data"), 10)
	envtest.Write(t, filepath.Join(root, "group", "inner", "data"), 10)
	envtest.Write(t, filepath.Join(root, "group", "other"), 10)
	envtest.Write(t, filepath.Join(root, "free"), 10)

	results := f.run(
		f.item(keep),                                  // the exclusion itself
		f.item(filepath.Join(keep, "data")),           // below it
		f.item(filepath.Join(root, "group")),          // above one
		f.item(filepath.Join(root, "group", "other")), // next to one
		f.item(filepath.Join(root, "free")),
	)

	require.ErrorIs(t, results[0].Err, ErrProtected)
	require.ErrorIs(t, results[1].Err, ErrProtected)
	require.ErrorIs(t, results[2].Err, ErrProtected)
	require.NoError(t, results[3].Err)
	require.NoError(t, results[4].Err)

	assert.FileExists(t, filepath.Join(keep, "data"))
	assert.FileExists(t, filepath.Join(root, "group", "inner", "data"))

	var denied *DeniedError
	require.ErrorAs(t, results[0].Err, &denied)
	assert.Contains(t, denied.Reason, "configuration")
}

func TestHardDenylistNamesWhatTheOwnerAskedFor(t *testing.T) {
	list := HardDenylist("/", "/Users/someone")
	levels := make(map[string]Level, len(list))

	for _, p := range list {
		levels[p.Path] = p.Level
		assert.NotEmpty(t, p.Reason, p.Path)
	}

	for _, path := range []string{
		"/", "/System", "/usr", "/bin", "/sbin", "/Library", "/Applications",
		"/Users/someone",
		"/Users/someone/Documents", "/Users/someone/Desktop", "/Users/someone/Pictures",
		"/Users/someone/Music", "/Users/someone/Movies",
		"/Users/someone/Library/Keychains", "/Users/someone/Library/Mobile Documents",
		"/Users/someone/.ssh", "/Users/someone/.gnupg",
	} {
		assert.Contains(t, levels, path)
	}

	for _, path := range []string{"/System", "/usr", "/bin", "/sbin", "/Users/someone/.ssh"} {
		assert.Equal(t, ProtectTree, levels[path], path)
	}
}
