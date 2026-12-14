package large

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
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
		group := &ui.Node{Label: i18n.T("large.could_not_be_read"), Expanded: true, Data: deniedGroup{}}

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
		for _, l := range ui.Wrap(text, width-len(margin)-len(margin)) {
			lines = append(lines, margin+l)
		}
	}

	switch data := n.Data.(type) {
	case *core.Finding:
		meta := s.file(data)
		if meta == nil {
			add(th.Title.Render(s.deps.Env.Tilde(data.Path)))
			add(th.Warn.Render(i18n.Text(data.Note)))

			return lines
		}

		s.fileDetails(add, data, meta)
	case kindGroup, string, deniedGroup:
		_, total, _, size := n.Totals()

		add(th.Title.Render(n.Label))
		add(th.Muted.Render(i18n.N("large.files_size", total, "size", i18n.Bytes(size))))

		if _, ok := data.(deniedGroup); ok {
			add(th.Warn.Render(i18n.Text(core.FullDiskAccessHint)))

			return lines
		}

		add(th.Muted.Render(i18n.T("large.files_matching_hint", "describe", s.settings.Describe())))

		if s.omitted > 0 {
			add(th.Warn.Render(i18n.N("large.omitted", s.omitted, "listed", s.listed, "total", s.listed+s.omitted,
				"size", i18n.Bytes(s.omittedSize))))
		}

		s.mu.Lock()
		placeholders := s.extra.placeholders
		s.mu.Unlock()

		if placeholders > 0 {
			add(th.Muted.Render(i18n.N("large.icloud_left_out", placeholders)))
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
	add(meta.Kind.String() + th.Muted.Render(" · ") + th.Accent.Render(i18n.Bytes(f.Size)) +
		th.Muted.Render(" · "+i18n.T("flow.fate_trash")))

	switch f.RunningApp {
	case "":
	case unknownHolder:
		add(th.Warn.Render(i18n.T("large.open_unknown")))
	default:
		add(th.Warn.Render(i18n.T("large.open_in", "app", i18n.Text(f.RunningApp))))
	}

	if meta.Names > 1 {
		add(th.Warn.Render(i18n.N("large.hard_links", meta.Names)))
	}

	switch meta.Basis {
	case BasisOpened:
		add(i18n.T("large.last_opened", "ago", ago(meta.Age(now)), "date", date(meta.LastUsed)))
	case BasisModified:
		add(i18n.T("large.last_changed", "ago", ago(meta.Age(now)), "date", date(meta.LastUsed)))
	case BasisUnknown:
		add(th.Warn.Render(i18n.T("large.age_unknown", "why", untrusted(meta, now, s.settings.OlderThan))))
	}

	var why []string
	if meta.Large {
		why = append(why, i18n.T("large.why_large", "size", i18n.Bytes(s.settings.MinSize)))
	}

	if meta.Old {
		if meta.Basis == BasisOpened {
			why = append(why, i18n.T("large.why_old_opened", "age", FormatAge(s.settings.OlderThan)))
		} else {
			why = append(why, i18n.T("large.why_old_changed", "age", FormatAge(s.settings.OlderThan)))
		}
	}

	add(th.Muted.Render(i18n.T("large.listed_as", "why", strings.Join(why, i18n.T("large.and")),
		"date", date(meta.Modified))))
}

// untrusted says why a file's own dates do not tell its age.
func untrusted(f *File, now time.Time, window time.Duration) string {
	switch {
	case f.Modified.Before(plausibleSince):
		return i18n.T("large.untrusted_year", "year", f.Modified.UTC().Format("2006"))
	case now.Sub(f.Changed) < window:
		return i18n.T("large.untrusted_moved", "date", date(f.Changed))
	default:
		return i18n.T("large.untrusted_disagree")
	}
}

// ago renders an age as a time in the past.
func ago(d time.Duration) string {
	if d < day {
		return i18n.T("large.today")
	}

	return i18n.T("large.ago", "age", FormatAge(d))
}

// date renders a day for the details pane, in the user's time zone.
func date(t time.Time) string { return i18n.Date(t.In(time.Local)) } //nolint:gosmopolitan // the user's day
