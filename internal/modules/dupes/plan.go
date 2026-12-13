package dupes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/safedelete"
)

const (
	// ModuleID is the identifier of the duplicate finder.
	ModuleID = "dupes"
	// RuleID is the one rule of the module.
	RuleID = "dupes-files"
)

// title names the module, its rule and its screen.
const title = "Duplicate files"

// estimateNote says why the freed size is not exact.
const estimateNote = "Freed space is an estimate: APFS clones share blocks."

// baseRule is the rule without roots: before a search, and whenever
// nothing was found, it covers no path at all, and the engine refuses
// whatever it is handed.
func baseRule() core.Rule {
	return core.Rule{
		ID:          RuleID,
		Title:       title,
		Description: "Files with exactly the same content as another file, which stays where it is.",
		Category:    "Duplicates",
		Risk:        core.RiskCaution,
		Caution: "These are your own files. One copy of each stays where it is; the others go to the " +
			"Trash, and 'broom undo' brings them back.",
		Disposal: core.DisposalTrash,
	}
}

// pick is one extra copy chosen to go, with the copy that stays.
type pick struct {
	group  *Group
	extra  *Copy
	keeper *Copy
}

// Reasons a copy is left where it is. They are what the user reads.
var (
	errKeeperGone    = errors.New("the copy that was to stay is gone")
	errKeeperChanged = errors.New("the copy that was to stay changed since the scan")
	errKeeperOffline = errors.New("the copy that was to stay is no longer downloaded")
	errKeeperDenied  = errors.New("the copy that was to stay cannot be read")
	errDiffers       = errors.New("no longer identical to the copy that stays")
	errSameFile      = errors.New("it and the copy that stays are one file now")
	errNotPicked     = errors.New("not an extra copy chosen from the scan")
)

// removal is what the engine is handed: the rule, narrowed to exactly
// the copies that go, and one item for each.
type removal struct {
	rule  core.Rule
	items []safedelete.Item
}

// plan builds the removal of the picked copies.
//
// The rule declares, folder by folder, the names of the extra copies
// and nothing else, so the engine refuses any other path, the copies
// that stay included. Its guard compares each extra copy with the
// copy that stays, byte for byte, right before the engine moves it.
//
// A pick of a copy that stays in any group, or of every copy of a
// group, is a bug in the caller; plan drops such a group whole rather
// than trust it.
func plan(e env.Env, picks []pick) removal {
	picks = sound(e, picks)

	byPath := make(map[string]pick, len(picks))
	names := make(map[string][]string)

	var dirs []string

	for _, p := range picks {
		byPath[p.extra.Path] = p

		dir := filepath.Dir(p.extra.Path)
		if _, ok := names[dir]; !ok {
			dirs = append(dirs, dir)
		}

		names[dir] = append(names[dir], literal(filepath.Base(p.extra.Path)))
	}

	// The engine asks the first root that holds a path, so a folder
	// comes before the folders above it: an extra copy in a subfolder
	// of another extra copy's folder is declared by its own folder.
	slices.Sort(dirs)
	slices.Reverse(dirs)

	rule := baseRule()

	for _, dir := range dirs {
		rule.Roots = append(rule.Roots, core.Root{Path: dir, Entries: names[dir]})
	}

	rule.Guard = func(ctx context.Context, f core.Finding) error {
		p, ok := byPath[f.Path]
		if !ok {
			return errNotPicked
		}

		return verify(ctx, p)
	}

	out := removal{rule: rule, items: make([]safedelete.Item, 0, len(picks))}

	for _, p := range picks {
		out.items = append(out.items, safedelete.Item{Rule: rule, Finding: finding(e, p)})
	}

	return out
}

// sound returns the picks of the groups that keep a live copy: no
// pick is a copy that stays, no group has all its copies picked, and
// the copy that stays is not in the Trash or another place that gets
// emptied. The search never looks there; this is the second line.
func sound(e env.Env, picks []pick) []pick {
	keepers := make(map[string]bool)
	picked := make(map[*Group]int)

	for _, p := range picks {
		keepers[p.keeper.Path] = true
		picked[p.group]++
	}

	bad := make(map[*Group]bool)

	for _, p := range picks {
		if keepers[p.extra.Path] || p.extra == p.keeper || picked[p.group] >= len(p.group.Copies) ||
			!slices.Contains(p.group.Copies, p.keeper) || !slices.Contains(p.group.Copies, p.extra) ||
			perishable(e, p.keeper.Path) {
			bad[p.group] = true
		}
	}

	return slices.DeleteFunc(slices.Clone(picks), func(p pick) bool { return bad[p.group] })
}

// perishable reports whether a path lies in the Trash or in another
// place whose content comes and goes, judged by the path alone.
func perishable(e env.Env, path string) bool {
	if slices.ContainsFunc(strings.Split(path, string(filepath.Separator)), trashName) {
		return true
	}

	return slices.ContainsFunc(emptied(e), func(dir string) bool { return within(path, dir) })
}

// literal turns a file name into a pattern that matches only it.
func literal(name string) string {
	var b strings.Builder

	for _, r := range name {
		if strings.ContainsRune(`\*?[`, r) {
			b.WriteByte('\\')
		}

		b.WriteRune(r)
	}

	return b.String()
}

// finding describes an extra copy to the engine and the command line.
func finding(e env.Env, p pick) core.Finding {
	note := "Identical to " + printable(e.Tilde(p.keeper.Path)) + ", which stays. "

	switch {
	case p.extra.Links > 1:
		note += "This file has other names (hard links), so moving this one frees nothing."
	case p.group.Marked(p.extra):
		note += "It has Finder tags or a comment that the copy that stays does not have."
	default:
		note += estimateNote
	}

	return core.Finding{
		Module:   ModuleID,
		RuleID:   RuleID,
		Path:     p.extra.Path,
		Size:     p.extra.Frees(),
		Files:    1,
		Risk:     core.RiskCaution,
		Disposal: core.DisposalTrash,
		Note:     note,
		Stamp:    p.extra.Stamp,
	}
}

// suggested picks every extra copy under the current choice of what
// stays that is one to offer, see Group.Suggested.
func suggested(groups []*Group) []pick {
	var picks []pick

	for _, g := range groups {
		for _, c := range g.Extras() {
			if g.Suggested(c) {
				picks = append(picks, pick{group: g, extra: c, keeper: g.Keeper()})
			}
		}
	}

	return picks
}

// verify checks, right before an extra copy goes, that the copy that
// stays is still there, is still the file the scan saw, and that the
// two are still identical, byte for byte. Hashes from the scan are
// not trusted here: both files are read again.
func verify(ctx context.Context, p pick) error {
	keeper, err := open(p.keeper.Path, p.keeper.Stamp.Dev, p.keeper.Stamp.Ino, p.group.Size)
	if err != nil {
		return keeperError(err)
	}

	defer func() { _ = keeper.Close() }()

	extra, err := open(p.extra.Path, p.extra.Stamp.Dev, p.extra.Stamp.Ino, p.group.Size)
	if err != nil {
		return err
	}

	defer func() { _ = extra.Close() }()

	var before, after [2]unix.Stat_t

	err = stat(&before, keeper.Fd(), extra.Fd())
	if err != nil {
		return err
	}

	switch {
	case stampOf(&before[0]) != p.keeper.Stamp:
		return errKeeperChanged
	case stampOf(&before[1]) != p.extra.Stamp:
		return errMoved
	case devOf(&before[0]) == devOf(&before[1]) && before[0].Ino == before[1].Ino:
		return errSameFile
	}

	same, err := identical(ctx, keeper, extra, p.group.Size)
	if err == nil && same {
		same, err = sameFork(keeper.Fd(), extra.Fd())
	}

	if err != nil {
		return err
	}

	if !same {
		return errDiffers
	}

	// Neither may have been written to while they were compared.
	err = stat(&after, keeper.Fd(), extra.Fd())
	if err != nil {
		return err
	}

	switch {
	case touched(&before[0], &after[0]):
		return errKeeperChanged
	case touched(&before[1], &after[1]):
		return errMoved
	}

	return nil
}

// sameFork compares the resource forks of two open files.
func sameFork(keeper, extra uintptr) (bool, error) {
	a, err := fdAttr(int(keeper), resourceFork)
	if err != nil {
		return false, err
	}

	b, err := fdAttr(int(extra), resourceFork)
	if err != nil {
		return false, err
	}

	return bytes.Equal(a, b), nil
}

// stat takes the state of the two open files.
func stat(into *[2]unix.Stat_t, keeper, extra uintptr) error {
	err := unix.Fstat(int(keeper), &into[0])
	if err != nil {
		return err
	}

	return unix.Fstat(int(extra), &into[1])
}

// touched reports whether a file was written to between two stats.
func touched(before, after *unix.Stat_t) bool {
	return before.Size != after.Size || before.Mtim != after.Mtim
}

// keeperError words a failure to open the copy that stays.
func keeperError(err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errKeeperGone
	case errors.Is(err, errOffline):
		return errKeeperOffline
	case fsscan.Denied(err):
		return errKeeperDenied
	case errors.Is(err, errMoved), errors.Is(err, errNotRegular), errors.Is(err, unix.ELOOP),
		errors.Is(err, unix.ENOTDIR):
		return errKeeperChanged
	default:
		return fmt.Errorf("%w: %w", errKeeperDenied, err)
	}
}
