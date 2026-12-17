package safedelete

import (
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
)

// Level is how strongly a path is protected.
type Level int

const (
	// ProtectSelf means the path itself is never removed or moved.
	// Entries below it may go when a rule root covers them.
	ProtectSelf Level = iota + 1
	// ProtectData is ProtectSelf, and nothing below is ever removed
	// permanently. Entries below may still be moved to the Trash, which
	// is what modules that work on user files do.
	ProtectData
	// ProtectTree means nothing at or below the path is ever touched.
	ProtectTree
)

// Protected is one entry of the denylist.
type Protected struct {
	Path   string
	Level  Level
	Reason string
}

const (
	reasonSystem      = "part of the operating system"
	reasonContainer   = "a folder that holds everything else"
	reasonUserData    = "holds the user's own files"
	reasonCredentials = "holds keys or credentials" //nolint:gosec // a description, not a credential
	reasonCloud       = "synced storage: removing here removes everywhere"
	reasonPersonal    = "holds personal data that cannot be regenerated"
	reasonBroom       = "broom's own data"
	reasonExcluded    = "excluded in the broom configuration"
	reasonLibrary     = "inside a library package or a backup store"
)

// HardDenylist returns the protections that no rule and no user setting
// can lift, for a filesystem rooted at root with the given home
// directory. A path on the list also protects every directory above
// it: removing a parent would remove the path.
func HardDenylist(root, home string) []Protected {
	sys := func(elem ...string) string { return filepath.Join(append([]string{root}, elem...)...) }
	usr := func(elem ...string) string { return filepath.Join(append([]string{home}, elem...)...) }

	return slices.Concat(containers(sys, usr), userData(usr), trees(sys, usr), caskroomFolders(root))
}

// caskroomFolders protect Homebrew's Caskrooms themselves: only the
// record of one cask inside goes, never the folder of all of them
// (see caskroom.go).
func caskroomFolders(root string) []Protected {
	rooms := caskrooms(root)
	list := make([]Protected, 0, len(rooms))

	for _, room := range rooms {
		list = append(list, Protected{Path: room, Level: ProtectSelf, Reason: reasonCaskroom})
	}

	return list
}

// join builds a path below a base directory.
type join func(elem ...string) string

// containers are the directories that hold everything else.
func containers(sys, usr join) []Protected {
	paths := []string{
		sys(),
		sys("Applications"),
		sys("Library"),
		sys("Users"),
		sys("Users", "Shared"),
		sys("Volumes"),
		sys("opt"),
		sys("opt", "homebrew"),
		sys("private"),
		sys("private", "var"),
		sys("private", "tmp"),
		usr(),
		usr("Applications"),
		usr("Library"),
		usr("Library", "Application Support"),
		usr("Library", "Caches"),
		usr("Library", "Containers"),
		usr("Library", "Developer"),
		usr("Library", "Group Containers"),
		usr("Library", "Logs"),
		usr("Library", "Preferences"),
		usr("Public"),
		usr(".Trash"),
		usr(".config"),
		usr(".local"),
	}

	list := make([]Protected, 0, len(paths))
	for _, path := range paths {
		list = append(list, Protected{Path: path, Level: ProtectSelf, Reason: reasonContainer})
	}

	return list
}

// userData are the folders of the user's own files: never removed
// permanently.
func userData(usr join) []Protected {
	names := []string{"Desktop", "Documents", "Downloads", "Movies", "Music", "Pictures"}

	list := make([]Protected, 0, len(names))
	for _, name := range names {
		list = append(list, Protected{Path: usr(name), Level: ProtectData, Reason: reasonUserData})
	}

	return list
}

// trees are the directories nothing may enter.
func trees(sys, usr join) []Protected {
	return []Protected{
		// The operating system.
		{sys("System"), ProtectTree, reasonSystem},
		{sys("bin"), ProtectTree, reasonSystem},
		{sys("sbin"), ProtectTree, reasonSystem},
		{sys("usr"), ProtectTree, reasonSystem},
		{sys("etc"), ProtectTree, reasonSystem},
		{sys("private", "etc"), ProtectTree, reasonSystem},
		{sys("private", "var", "db"), ProtectTree, reasonSystem},
		{sys("Library", "Keychains"), ProtectTree, reasonCredentials},

		// Keys and credentials.
		{usr(".ssh"), ProtectTree, reasonCredentials},
		{usr(".gnupg"), ProtectTree, reasonCredentials},
		{usr(".aws"), ProtectTree, reasonCredentials},
		{usr(".kube"), ProtectTree, reasonCredentials},
		{usr(".password-store"), ProtectTree, reasonCredentials},
		{usr(".netrc"), ProtectTree, reasonCredentials},
		// Tokens and passwords that command-line tools keep in plain
		// files: GitHub CLI and hub, Docker, git, npm, PyPI, Gradle,
		// Maven, Cargo, RubyGems, Composer, Azure, Google Cloud,
		// Terraform, Vault, PostgreSQL, MySQL, GitLab CLI.
		{usr(".config", "gh"), ProtectTree, reasonCredentials},
		{usr(".config", "hub"), ProtectTree, reasonCredentials},
		{usr(".config", "glab-cli"), ProtectTree, reasonCredentials},
		{usr(".config", "gcloud"), ProtectTree, reasonCredentials},
		{usr(".config", "composer", "auth.json"), ProtectTree, reasonCredentials},
		{usr(".docker", "config.json"), ProtectTree, reasonCredentials},
		{usr(".git-credentials"), ProtectTree, reasonCredentials},
		{usr(".npmrc"), ProtectTree, reasonCredentials},
		{usr(".pypirc"), ProtectTree, reasonCredentials},
		{usr(".gradle", "gradle.properties"), ProtectTree, reasonCredentials},
		{usr(".m2", "settings.xml"), ProtectTree, reasonCredentials},
		{usr(".m2", "settings-security.xml"), ProtectTree, reasonCredentials},
		{usr(".cargo", "credentials"), ProtectTree, reasonCredentials},
		{usr(".cargo", "credentials.toml"), ProtectTree, reasonCredentials},
		{usr(".gem", "credentials"), ProtectTree, reasonCredentials},
		{usr(".composer", "auth.json"), ProtectTree, reasonCredentials},
		{usr(".azure"), ProtectTree, reasonCredentials},
		{usr(".terraform.d", "credentials.tfrc.json"), ProtectTree, reasonCredentials},
		{usr(".vault-token"), ProtectTree, reasonCredentials},
		{usr(".pgpass"), ProtectTree, reasonCredentials},
		{usr(".my.cnf"), ProtectTree, reasonCredentials},
		{usr("Library", "Keychains"), ProtectTree, reasonCredentials},

		// Synced storage.
		{usr("Library", "Mobile Documents"), ProtectTree, reasonCloud},
		{usr("Library", "CloudStorage"), ProtectTree, reasonCloud},

		// Personal data kept by system applications.
		{usr("Library", "Accounts"), ProtectTree, reasonPersonal},
		{usr("Library", "Application Support", "AddressBook"), ProtectTree, reasonPersonal},
		{usr("Library", "Calendars"), ProtectTree, reasonPersonal},
		{usr("Library", "Group Containers", "group.com.apple.notes"), ProtectTree, reasonPersonal},
		{usr("Library", "Mail"), ProtectTree, reasonPersonal},
		{usr("Library", "Messages"), ProtectTree, reasonPersonal},

		// broom's own removal log and configuration.
		{usr("Library", "Logs", "broom"), ProtectTree, reasonBroom},
		{usr(".config", "broom"), ProtectTree, reasonBroom},
	}
}

// protectedSuffixes are directory name endings of library packages and
// backup stores. Removing single files inside corrupts the whole.
var protectedSuffixes = []string{
	".photoslibrary",
	".musiclibrary",
	".tvlibrary",
	".imovielibrary",
	".fcpbundle",
	".sparsebundle",
	".backupbundle",
}

// protectedNames are names of volume-level stores that are never touched.
var protectedNames = []string{
	"Backups.backupdb",
	".Spotlight-V100",
	".fseventsd",
	".DocumentRevisions-V100",
}

// ProtectedName reports whether a single path component is protected
// by its name alone (library packages, backup stores), wherever it is.
// A scan uses it to stay out of what the engine would refuse anyway.
func ProtectedName(name string) bool { return protectedName(name) }

// protectedName reports whether a single path component is protected
// by its name alone.
func protectedName(name string) bool {
	lower := strings.ToLower(name)

	if slices.ContainsFunc(protectedSuffixes, func(suffix string) bool {
		return strings.HasSuffix(lower, suffix)
	}) {
		return true
	}

	return slices.ContainsFunc(protectedNames, func(n string) bool {
		return strings.EqualFold(name, n)
	})
}

// denylist checks paths against the protections twice: by name, and by
// file identity. Names catch paths that do not exist yet; identities
// catch every other spelling of the same directory (letter case on a
// case-insensitive volume, symbolic links, firmlinks).
type denylist struct {
	entries []entry

	self map[fileID]Protected // every entry and every directory above one
	data map[fileID]Protected // ProtectData entries
	tree map[fileID]Protected // ProtectTree entries
}

type entry struct {
	Protected

	comps []string
}

func newDenylist(list []Protected) *denylist {
	d := &denylist{entries: make([]entry, 0, len(list))}

	for _, p := range list {
		if !filepath.IsAbs(p.Path) {
			continue
		}

		p.Path = filepath.Clean(p.Path)
		d.entries = append(d.entries, entry{Protected: p, comps: splitPath(p.Path)})
	}

	d.refresh()

	return d
}

// refresh looks up the identity of every protected path that exists
// right now. It runs before each plan and each execution.
func (d *denylist) refresh() {
	d.self = make(map[fileID]Protected)
	d.data = make(map[fileID]Protected)
	d.tree = make(map[fileID]Protected)

	seen := make(map[string]bool)

	for _, e := range d.entries {
		var st unix.Stat_t

		// Stat follows symbolic links on purpose: the protection belongs
		// to the directory the name leads to.
		if unix.Stat(e.Path, &st) == nil {
			id := idOf(&st)

			switch e.Level {
			case ProtectTree:
				d.tree[id] = e.Protected
			case ProtectData:
				d.data[id] = e.Protected
			case ProtectSelf:
			}
		}

		for dir := e.Path; !seen[dir]; dir = filepath.Dir(dir) {
			seen[dir] = true

			if unix.Stat(dir, &st) == nil {
				if _, dup := d.self[idOf(&st)]; !dup {
					d.self[idOf(&st)] = e.Protected
				}
			}

			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
}

// byName checks a path by its spelling.
func (d *denylist) byName(path string, disposal core.Disposal) error {
	comps := splitPath(path)

	if slices.ContainsFunc(comps, protectedName) {
		return &DeniedError{Path: path, Reason: reasonLibrary}
	}

	for _, e := range d.entries {
		switch {
		case hasPrefixFold(e.comps, comps):
			// The entry is the path or lies below it: removing the path
			// would remove the entry.
			return &DeniedError{Path: e.Path, Reason: e.Reason}
		case hasPrefixFold(comps, e.comps) && e.covers(disposal):
			return &DeniedError{Path: e.Path, Reason: e.Reason}
		}
	}

	return nil
}

// covers reports whether the entry forbids the disposal for paths below it.
func (e entry) covers(disposal core.Disposal) bool {
	return e.Level == ProtectTree || (e.Level == ProtectData && disposal != core.DisposalTrash)
}

// above checks a directory that lies on the way to an entry about to
// be removed.
func (d *denylist) above(id fileID, disposal core.Disposal) error {
	if p, ok := d.tree[id]; ok {
		return &DeniedError{Path: p.Path, Reason: p.Reason}
	}

	if p, ok := d.data[id]; ok && disposal != core.DisposalTrash {
		return &DeniedError{Path: p.Path, Reason: p.Reason}
	}

	return nil
}

// itself checks an entry about to be removed, and every directory
// inside it about to be emptied: none may be a protected path or a
// directory that holds one.
func (d *denylist) itself(id fileID) error {
	if p, ok := d.self[id]; ok {
		return &DeniedError{Path: p.Path, Reason: p.Reason}
	}

	return nil
}

// abovePath checks dir and every directory above it by identity.
func (d *denylist) abovePath(dir string, disposal core.Disposal) error {
	for {
		var st unix.Stat_t

		if unix.Stat(dir, &st) == nil {
			err := d.above(idOf(&st), disposal)
			if err != nil {
				return err
			}
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}

		dir = parent
	}
}

func splitPath(path string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return nil
	}

	return strings.Split(trimmed, "/")
}

// hasPrefixFold reports whether comps begins with prefix, ignoring
// letter case: the default macOS volume is case-insensitive.
func hasPrefixFold(comps, prefix []string) bool {
	if len(prefix) > len(comps) {
		return false
	}

	for i, p := range prefix {
		if !strings.EqualFold(comps[i], p) {
			return false
		}
	}

	return true
}
