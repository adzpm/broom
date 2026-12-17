package safedelete

import (
	"path/filepath"
	"slices"

	"github.com/adzpm/broom/internal/core"
)

// Homebrew keeps its record of every cask it installed in a folder of
// its Caskroom, <prefix>/Caskroom/<token>: Homebrew counts a cask as
// installed exactly while that folder is there. The uninstaller moves
// the record of a cask to the Trash together with the application the
// cask put into place, so that Homebrew no longer lists it, and broom
// undo brings both back.
//
// The Caskroom of Homebrew on Intel lies in /usr/local, inside /usr,
// which nothing may touch otherwise. That protection is lifted for one
// kind of entry and nothing else: a direct child of one of the two
// Caskrooms below, named by the rule letter for letter (a root that is
// the Caskroom itself, with literal entries), going to the Trash, and
// coming back from it. Nothing deeper inside a Caskroom, nothing
// permanent, and the Caskroom itself never. Everything else the engine
// checks (links, volumes, the user's exclusions, the rest of the
// denylist) holds as it does everywhere.

// reasonCaskroom is why the engine refuses an entry of a Caskroom that
// is not the whole record of one cask, named exactly.
const reasonCaskroom = "Homebrew's records of casks: only the record of one cask, named exactly, may go to the Trash"

// caskrooms are the Caskrooms of Homebrew's standard prefixes below a
// filesystem root: Apple silicon's and Intel's.
func caskrooms(root string) []string {
	return []string{
		filepath.Join(root, "opt", "homebrew", "Caskroom"),
		filepath.Join(root, "usr", "local", "Caskroom"),
	}
}

// caskroomOf returns the Caskroom a path lies strictly inside, by its
// spelling and in any letter case.
func (e *Engine) caskroomOf(path string) (string, bool) {
	comps := splitPath(path)

	for _, room := range caskrooms(e.env.Root) {
		if r := splitPath(room); len(comps) > len(r) && hasPrefixFold(comps, r) {
			return room, true
		}
	}

	return "", false
}

// caskRecord checks that an item inside a Caskroom is the record of
// one cask and nothing else: a direct child of the Caskroom, going to
// the Trash, under a root that is the Caskroom itself and names its
// entries literally.
func caskRecord(room string, root core.Root, f core.Finding) error {
	denied := &DeniedError{Path: room, Reason: reasonCaskroom}

	if len(splitPath(f.Path)) != len(splitPath(room))+1 || f.Disposal != core.DisposalTrash {
		return denied
	}

	pattern := func(entry string) bool { return !literal(entry) }

	if root.Path != room || len(root.Entries) == 0 || slices.ContainsFunc(root.Entries, pattern) {
		return denied
	}

	return nil
}

// literal reports whether a pattern of Root.Entries matches one name
// only: one segment, with every character path.Match treats as a
// pattern escaped.
func literal(pattern string) bool {
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++ // what follows is meant as it is
			if i == len(pattern) {
				return false
			}
		case '*', '?', '[', '/':
			return false
		}
	}

	return pattern != ""
}

// lifting returns the denylist an entry of a Caskroom is judged by:
// this one without the protection of the parts of the system the
// Caskroom lies in (/usr for Intel's), and with nothing else changed.
// The user's exclusions stay, and so does everything that is not an
// ancestor of the Caskroom.
func (d *denylist) lifting(room string) *denylist {
	comps := splitPath(room)
	list := make([]Protected, 0, len(d.entries))

	for _, e := range d.entries {
		if e.Level == ProtectTree && e.Reason == reasonSystem && len(e.comps) < len(comps) && hasPrefixFold(comps, e.comps) {
			continue
		}

		list = append(list, e.Protected)
	}

	return newDenylist(list)
}

// recordDenylist picks the denylist a path is judged by: the given one,
// or, for the record of a cask going to the Trash or coming back from
// it, the one with its Caskroom's part of the system lifted. Anything
// deeper inside a Caskroom is judged by the given list.
func (e *Engine) recordDenylist(d *denylist, path string, disposal core.Disposal) *denylist {
	room, inRoom := e.caskroomOf(path)
	if !inRoom || disposal != core.DisposalTrash || len(splitPath(path)) != len(splitPath(room))+1 {
		return d
	}

	return d.lifting(room)
}
