package large

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/ui"
)

// expandAllUpTo is the number of files up to which every folder group
// opens on its own; above it only the first few do.
const (
	expandAllUpTo = 300
	expandFirst   = 10
)

// listedFile is a finding on its way into the tree.
type listedFile struct {
	finding *core.Finding
	file    *File
}

// group arranges the findings for the review tree: by type or by
// folder, sorted by size or by age, at most maxListed files. Places
// that could not be read come last.
func (s *Screen) group(findings []core.Finding, _ map[string]core.Rule) []*ui.Node {
	var (
		files  []listedFile
		denied []*core.Finding
	)

	for i := range findings {
		f := &findings[i]

		meta := s.file(f)
		if f.Access == core.AccessNone || meta == nil {
			denied = append(denied, f)

			continue
		}

		files = append(files, listedFile{finding: f, file: meta})
	}

	slices.SortStableFunc(files, s.order)

	s.listed, s.omitted, s.omittedSize = len(files), 0, 0

	if len(files) > s.limit {
		for _, f := range files[s.limit:] {
			s.omittedSize += f.finding.Size
		}

		s.listed, s.omitted = s.limit, len(files)-s.limit
		files = files[:s.limit]
	}

	var roots []*ui.Node
	if s.byFolder {
		roots = s.byFolderNodes(files)
	} else {
		roots = s.byKindNodes(files)
	}

	if len(denied) > 0 {
		group := &ui.Node{Label: "Could not be read", Expanded: true, Data: deniedGroup{}}

		for _, f := range denied {
			group.Children = append(group.Children, &ui.Node{
				Label: s.deps.Env.Tilde(f.Path), Search: f.Path, Data: f, Disabled: true, Reserved: true,
				Badge: "no access", Tone: ui.ToneBad,
			})
		}

		roots = append(roots, group)
	}

	return roots
}

// deniedGroup marks the group of places that could not be read.
type deniedGroup struct{}

// kindGroup marks a group of files of one type.
type kindGroup Kind

// order sorts files by size, largest first, or by age, oldest first.
func (s *Screen) order(a, b listedFile) int {
	bySize := cmp.Compare(b.finding.Size, a.finding.Size)
	byAge := a.file.LastUsed.Compare(b.file.LastUsed)

	if s.byAge {
		return cmp.Or(byAge, bySize, cmp.Compare(a.finding.Path, b.finding.Path))
	}

	return cmp.Or(bySize, byAge, cmp.Compare(a.finding.Path, b.finding.Path))
}

func (s *Screen) byKindNodes(files []listedFile) []*ui.Node {
	groups := make(map[Kind]*ui.Node)

	for _, f := range files {
		g, ok := groups[f.file.Kind]
		if !ok {
			g = &ui.Node{Label: f.file.Kind.String(), Expanded: true, Data: kindGroup(f.file.Kind)}
			groups[f.file.Kind] = g
		}

		g.Children = append(g.Children, s.leaf(f, s.deps.Env.Tilde(f.finding.Path), false))
	}

	var roots []*ui.Node

	for _, k := range Kinds {
		if g, ok := groups[k]; ok {
			roots = append(roots, g)
		}
	}

	return roots
}

func (s *Screen) byFolderNodes(files []listedFile) []*ui.Node {
	var roots []*ui.Node

	groups := make(map[string]*ui.Node)

	// Files arrive in the chosen order, so folders do too: the folder
	// of the largest (or oldest) file first.
	for _, f := range files {
		dir := filepath.Dir(f.finding.Path)

		g, ok := groups[dir]
		if !ok {
			g = &ui.Node{Label: s.deps.Env.Tilde(dir), Search: dir, Data: dir}
			groups[dir] = g
			roots = append(roots, g)
		}

		g.Children = append(g.Children, s.leaf(f, filepath.Base(f.finding.Path), true))
	}

	if !s.byAge {
		// By size, a folder of many large files goes before one with a
		// single larger one.
		sizes := make(map[*ui.Node]int64, len(roots))
		for _, g := range roots {
			_, _, _, sizes[g] = g.Totals()
		}

		slices.SortStableFunc(roots, func(a, b *ui.Node) int { return cmp.Compare(sizes[b], sizes[a]) })
	}

	for i, g := range roots {
		g.Expanded = len(files) <= expandAllUpTo || i < expandFirst
	}

	return roots
}

// leaf is the row of one file: its age, its type when the groups do
// not say it, and its name or path. Nothing is checked to begin with.
// Columns of a file's row before its name.
const (
	ageColumn  = 5
	kindColumn = 7
)

func (s *Screen) leaf(f listedFile, name string, withKind bool) *ui.Node {
	age := ShortAge(f.file.Age(s.deps.Env.Now()))
	if f.file.Basis == BasisUnknown {
		age = "?"
	}

	// Columns are padded by width as it is seen, whatever the language.
	label := ui.PadLeft(age, ageColumn) + "  "
	if withKind {
		label += ui.PadRight(f.file.Kind.Short(), kindColumn) + "  "
	}

	n := &ui.Node{
		Label:    label + name,
		Search:   f.finding.Path + " " + f.file.Kind.String(),
		Size:     f.finding.Size,
		Data:     f.finding,
		Disabled: !f.finding.Selectable(),
		Reserved: true,
		Solo:     f.finding.RunningApp != "",
	}

	if f.finding.RunningApp != "" {
		n.Badge, n.Tone = "in use", ui.ToneWarn
	}

	return n
}

// details describes the node under the cursor.
func (s *Screen) details(n *ui.Node, width int) []string {
	th := s.theme

	var lines []string

	add := func(text string) {
		for _, l := range ui.Wrap(text, width-len(margin)) {
			lines = append(lines, margin+l)
		}
	}

	switch data := n.Data.(type) {
	case *core.Finding:
		meta := s.file(data)
		if meta == nil {
			add(th.Title.Render(s.deps.Env.Tilde(data.Path)))
			add(th.Warn.Render(data.Note))

			return lines
		}

		s.fileDetails(add, data, meta)
	case kindGroup, string, deniedGroup:
		_, total, _, size := n.Totals()

		add(th.Title.Render(n.Label))
		add(th.Muted.Render(fmt.Sprintf("%s, %s", core.Plural(total, "file"), core.FormatBytes(size))))

		if _, ok := data.(deniedGroup); ok {
			add(th.Warn.Render(core.FullDiskAccessHint))

			return lines
		}

		add(th.Muted.Render("Files " + s.settings.Describe() + ". Press t to change the limits."))

		if s.omitted > 0 {
			add(th.Warn.Render(fmt.Sprintf("Only the first %d of %d files are listed; the other %d take %s. "+
				"Raise the limits to see the rest.", s.listed, s.listed+s.omitted, s.omitted,
				core.FormatBytes(s.omittedSize))))
		}

		s.mu.Lock()
		placeholders := s.extra.placeholders
		s.mu.Unlock()

		if placeholders > 0 {
			add(th.Muted.Render(core.Plural(placeholders, "file") +
				" in iCloud and not downloaded to this Mac were left out."))
		}
	default:
		return nil
	}

	return lines
}

func (s *Screen) fileDetails(add func(string), f *core.Finding, meta *File) {
	th := s.theme
	now := s.deps.Env.Now()

	add(th.Title.Render(filepath.Base(f.Path)))
	add(th.Muted.Render(s.deps.Env.Tilde(filepath.Dir(f.Path))))
	add(meta.Kind.String() + th.Muted.Render(" · ") + th.Accent.Render(core.FormatBytes(f.Size)) +
		th.Muted.Render(" · moved to Trash"))

	switch f.RunningApp {
	case "":
	case unknownHolder:
		add(th.Warn.Render("Whether this file is open could not be checked. It is not selected for you."))
	default:
		add(th.Warn.Render("Open in " + f.RunningApp + ". It is not selected for you; select it on its own " +
			"row to take it anyway."))
	}

	if meta.Names > 1 {
		add(th.Warn.Render(fmt.Sprintf("This file has %d names (hard links). Trashing this one frees no "+
			"space while another remains.", meta.Names)))
	}

	switch meta.Basis {
	case BasisOpened:
		add(fmt.Sprintf("Last opened %s, %s, as macOS recorded it.", ago(meta.Age(now)), date(meta.LastUsed)))
	case BasisModified:
		add(fmt.Sprintf("Last changed %s, %s. macOS has no later record of it being opened, so the age goes "+
			"by the change.", ago(meta.Age(now)), date(meta.LastUsed)))
	case BasisUnknown:
		add(th.Warn.Render("When it was last used is not known: macOS has no record of it being opened, and " +
			"its dates do not tell (" + untrusted(meta, now, s.settings.OlderThan) + "). It is never listed as old."))
	}

	var why []string
	if meta.Large {
		why = append(why, "large: at least "+core.FormatBytes(s.settings.MinSize))
	}

	if meta.Old {
		if meta.Basis == BasisOpened {
			why = append(why, "old: not opened for "+FormatAge(s.settings.OlderThan)+" or more")
		} else {
			why = append(why, "old: last changed "+FormatAge(s.settings.OlderThan)+" or more ago")
		}
	}

	add(th.Muted.Render("Listed as " + strings.Join(why, ", and ") + ". Modified " + date(meta.Modified) + "."))
}

// untrusted says why a file's own dates do not tell its age.
func untrusted(f *File, now time.Time, window time.Duration) string {
	switch {
	case f.Modified.Before(plausibleSince):
		return "it says it was changed in " + f.Modified.UTC().Format("2006") + ", as files unpacked from " +
			"archives often do"
	case now.Sub(f.Changed) < window:
		return "it was moved, copied or changed here on " + date(f.Changed)
	default:
		return "its dates disagree"
	}
}

// ago renders an age as a time in the past.
func ago(d time.Duration) string {
	if d < day {
		return "today"
	}

	return FormatAge(d) + " ago"
}

// date renders a day for the details pane.
func date(t time.Time) string { return t.In(time.Local).Format("2 Jan 2006") } //nolint:gosmopolitan // the user's day
