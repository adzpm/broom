package artifacts

import (
	"cmp"
	"math"
	"path/filepath"
	"slices"
	"time"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// expandAllUpTo is the number of folders up to which every group
// opens on its own; above it only the first few do.
const (
	expandAllUpTo = 200
	expandFirst   = 10
)

// Group data, to tell the rows apart.
type (
	// projectGroup is the group of a project: its folder.
	projectGroup string
	// kindGroup is the group of the folders of one tool.
	kindGroup string
	// deniedGroup is the group of places that could not be read.
	deniedGroup struct{}
	// unsearchedGroup is the group of folders of the configuration
	// that were not searched.
	unsearchedGroup struct{}
)

// listed is a finding on its way into the tree.
type listed struct {
	finding  *core.Finding
	artifact *Artifact
}

// group arranges the findings for the review tree: by project or by
// tool, largest or oldest first. Places that could not be read come
// last.
func (s *Screen) group(findings []core.Finding, _ map[string]core.Rule) []*ui.Node {
	var denied, unsearched []*core.Finding

	items := make([]listed, 0, len(findings))

	for i := range findings {
		f := &findings[i]

		a := s.artifact(f)

		switch {
		case s.whyNotSearched(f.Path) != "":
			unsearched = append(unsearched, f)

			continue
		case f.Access == core.AccessNone || a == nil:
			denied = append(denied, f)

			continue
		}

		items = append(items, listed{finding: f, artifact: a})
	}

	var roots []*ui.Node
	if s.byKind {
		roots = s.byKindNodes(items)
	} else {
		roots = s.byProjectNodes(items)
	}

	for i, g := range roots {
		g.Expanded = len(items) <= expandAllUpTo || i < expandFirst
	}

	return append(roots, s.leftOut(denied, unsearched)...)
}

// leftOut are the groups of places that could not be read and of
// folders of the configuration that were not searched.
func (s *Screen) leftOut(denied, unsearched []*core.Finding) []*ui.Node {
	var roots []*ui.Node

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

	if len(unsearched) > 0 {
		group := &ui.Node{Label: i18n.T("dupes.not_searched"), Expanded: true, Data: unsearchedGroup{}}

		for _, f := range unsearched {
			group.Children = append(group.Children, &ui.Node{
				Label: s.deps.Env.Tilde(f.Path), Search: f.Path, Data: f, Disabled: true, Reserved: true,
				Tone: ui.ToneWarn,
			})
		}

		roots = append(roots, group)
	}

	return roots
}

// order sorts by size, largest first, or by when the project last
// changed, oldest first.
func (s *Screen) order(a, b listed) int {
	bySize := cmp.Compare(b.finding.Size, a.finding.Size)
	byAge := a.artifact.Changed.Compare(b.artifact.Changed)

	if s.byAge {
		return cmp.Or(byAge, bySize, cmp.Compare(a.finding.Path, b.finding.Path))
	}

	return cmp.Or(bySize, byAge, cmp.Compare(a.finding.Path, b.finding.Path))
}

// byProjectNodes makes a group per project, with its age, and in it a
// row per folder, with its tool.
func (s *Screen) byProjectNodes(items []listed) []*ui.Node {
	slices.SortStableFunc(items, s.order)

	tools := 0
	for _, it := range items {
		tools = max(tools, ui.StringWidth(it.artifact.Kind.Tool))
	}

	var roots []*ui.Node

	groups := make(map[string]*ui.Node)
	changed := make(map[*ui.Node]time.Time)

	for _, it := range items {
		project := it.artifact.Project

		g, ok := groups[project]
		if !ok {
			g = &ui.Node{
				Label:  ui.PadLeft(s.age(it.artifact), ageColumn) + "  " + s.deps.Env.Tilde(project),
				Search: project, Data: projectGroup(project),
			}
			groups[project] = g
			changed[g] = it.artifact.Changed
			roots = append(roots, g)
		}

		rel, err := filepath.Rel(project, it.finding.Path)
		if err != nil {
			rel = it.finding.Path
		}

		g.Children = append(g.Children, s.leaf(it, ui.PadRight(it.artifact.Kind.Tool, tools)+"  "+rel))
	}

	if !s.byAge {
		// By size, a project of many large folders goes before one with
		// a single larger one.
		sizes := make(map[*ui.Node]int64, len(roots))
		for _, g := range roots {
			_, _, _, sizes[g] = g.Totals()
		}

		slices.SortStableFunc(roots, func(a, b *ui.Node) int { return cmp.Compare(sizes[b], sizes[a]) })
	} else {
		slices.SortStableFunc(roots, func(a, b *ui.Node) int { return changed[a].Compare(changed[b]) })
	}

	return roots
}

// byKindNodes makes a group per tool, and in it a row per folder, with
// the age of its project.
func (s *Screen) byKindNodes(items []listed) []*ui.Node {
	slices.SortStableFunc(items, s.order)

	var roots []*ui.Node

	groups := make(map[string]*ui.Node)

	for _, it := range items {
		tool := it.artifact.Kind.Tool

		g, ok := groups[tool]
		if !ok {
			g = &ui.Node{Label: tool, Data: kindGroup(tool)}
			groups[tool] = g
			roots = append(roots, g)
		}

		g.Children = append(g.Children, s.leaf(it, ui.PadLeft(s.age(it.artifact), ageColumn)+"  "+
			s.deps.Env.Tilde(it.finding.Path)))
	}

	sizes := make(map[*ui.Node]int64, len(roots))
	for _, g := range roots {
		_, _, _, sizes[g] = g.Totals()
	}

	slices.SortStableFunc(roots, func(a, b *ui.Node) int { return cmp.Compare(sizes[b], sizes[a]) })

	return roots
}

// ageColumn is the width of the column of ages.
const ageColumn = 5

// leaf is the row of one folder. Nothing is checked to begin with.
func (s *Screen) leaf(it listed, label string) *ui.Node {
	n := &ui.Node{
		Label:    label,
		Search:   it.finding.Path + " " + it.artifact.Kind.Tool,
		Size:     it.finding.Size,
		Data:     it.finding,
		Disabled: !it.finding.Selectable(),
		Reserved: true,
		Solo:     it.finding.RunningApp != "",
	}

	switch {
	case it.finding.RunningApp != "":
		n.Badge, n.Tone = "in use", ui.ToneWarn
	case it.finding.Access == core.AccessPartial:
		// A move to the Trash refuses a folder it cannot look through
		// in full,
		n.Disabled, n.Badge, n.Tone = true, "partly readable", ui.ToneWarn
	case it.finding.Access == core.AccessHeld:
		// another user's folder (a node_modules of root's, after sudo
		// npm install),
		n.Disabled, n.Badge, n.Tone = true, "another user's", ui.ToneWarn
	case it.finding.Access == core.AccessLocked:
		// and a locked one.
		n.Disabled, n.Badge, n.Tone = true, "locked", ui.ToneWarn
	}

	return n
}

// age is how long ago the project of an artifact last changed, for a
// column.
func (s *Screen) age(a *Artifact) string {
	if a.Changed.IsZero() {
		return "?"
	}

	return shortAge(max(s.deps.Env.Now().Sub(a.Changed), 0))
}

// details describes the row under the cursor.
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
		if why := s.whyNotSearched(data.Path); why != "" {
			add(th.Title.Render(s.deps.Env.Tilde(data.Path)))
			add(th.Warn.Render(i18n.T("dupes.not_searched_why", "why", i18n.Text(why))))

			return lines
		}

		a := s.artifact(data)
		if a == nil {
			add(th.Title.Render(s.deps.Env.Tilde(data.Path)))
			add(th.Warn.Render(i18n.Text(core.FullDiskAccessHint)))

			return lines
		}

		s.artifactDetails(add, a)
	case projectGroup, kindGroup, deniedGroup, unsearchedGroup:
		s.groupDetails(add, n, data)
	default:
		return nil
	}

	return lines
}

func (s *Screen) artifactDetails(add func(string), a *Artifact) {
	th := s.theme
	f := &a.Finding

	rel, err := filepath.Rel(a.Project, f.Path)
	if err != nil {
		rel = filepath.Base(f.Path)
	}

	add(th.Title.Render(rel) + th.Muted.Render("  "+s.deps.Env.Tilde(a.Project)))
	add(a.Kind.Tool + th.Muted.Render(" · ") + th.Accent.Render(i18n.Bytes(f.Size)) +
		th.Muted.Render(" · "+i18n.N("flow.items", int(f.Files))+" · "+i18n.T("flow.fate_trash")))

	switch {
	case a.Holder == unknownHolder:
		add(th.Warn.Render(i18n.T("artifacts.open_unknown")))
	case a.Holder != "" && a.InProject:
		add(th.Warn.Render(i18n.T("artifacts.works_in", "app", i18n.Text(a.Holder))))
	case a.Holder != "":
		add(th.Warn.Render(i18n.T("artifacts.open_in", "app", i18n.Text(a.Holder))))
	}

	if f.Access == core.AccessPartial {
		add(th.Warn.Render(i18n.T("artifacts.partly_read")))
	}

	add(s.changedLine(a))

	var why []string

	switch {
	case a.Evidence != "" && a.Kind.Holds != nil:
		why = append(why, i18n.T("artifacts.why_holds", "file", a.Evidence))
	case a.Evidence != "":
		why = append(why, i18n.T("artifacts.why_next", "file", a.Evidence))
	default:
		why = append(why, i18n.T("artifacts.why_python"))
	}

	why = append(why, gitLine(a.Git))

	if a.Tagged {
		why = append(why, i18n.T("artifacts.why_tagged"))
	}

	for _, w := range why {
		add(th.Muted.Render(w))
	}

	if a.Kind.Again != "" {
		add(th.Muted.Render(i18n.T("artifacts.made_again", "command", a.Kind.Again)))
	}
}

// gitLine says what git established about a folder, and no more.
func gitLine(state GitState) string {
	switch state {
	case GitIgnored:
		return i18n.T("artifacts.why_ignored")
	case GitNotTracked:
		return i18n.T("artifacts.why_not_tracked")
	case GitUnanswered:
		return i18n.T("artifacts.why_git_unanswered")
	case GitOtherRepository:
		return i18n.T("artifacts.why_other_repository")
	case GitNoRepository:
		return i18n.T("artifacts.why_no_repository")
	default:
		return i18n.T("artifacts.why_no_repository")
	}
}

// whyNotSearched says why a folder of the configuration was not
// searched, or nothing.
func (s *Screen) whyNotSearched(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.unsearched[path]
}

// changedLine says when the project of an artifact last changed.
func (s *Screen) changedLine(a *Artifact) string {
	if a.Changed.IsZero() {
		return i18n.T("artifacts.changed_unknown")
	}

	d := max(s.deps.Env.Now().Sub(a.Changed), 0)
	ago := i18n.T("large.today")

	if d >= day {
		ago = i18n.T("large.ago", "age", formatAge(d))
	}

	day := i18n.Date(a.Changed.In(time.Local)) //nolint:gosmopolitan // the user's day

	return i18n.T("artifacts.changed", "ago", ago, "date", day)
}

func (s *Screen) groupDetails(add func(string), n *ui.Node, data any) {
	th := s.theme
	_, total, _, size := n.Totals()

	switch d := data.(type) {
	case projectGroup:
		add(th.Title.Render(s.deps.Env.Tilde(string(d))))
	case kindGroup:
		add(th.Title.Render(string(d)))
	default:
		add(th.Title.Render(n.Label))
	}

	if _, ok := data.(unsearchedGroup); ok {
		s.mu.Lock()
		warnings := slices.Clone(s.warnings)
		s.mu.Unlock()

		for _, w := range warnings {
			add(th.Warn.Render(i18n.Text(w) + "."))
		}

		return
	}

	add(th.Muted.Render(i18n.N("artifacts.folders_size", total, "size", i18n.Bytes(size))))

	if _, ok := data.(deniedGroup); ok {
		add(th.Warn.Render(i18n.Text(core.FullDiskAccessHint)))

		return
	}

	if p, ok := data.(projectGroup); ok && len(n.Children) > 0 {
		if f, isFinding := n.Children[0].Data.(*core.Finding); isFinding {
			if a := s.artifact(f); a != nil && a.Project == string(p) {
				add(s.changedLine(a))
			}
		}
	}

	add(th.Muted.Render(i18n.T("artifacts.hint")))

	s.mu.Lock()
	warnings := slices.Clone(s.warnings)
	s.mu.Unlock()

	for _, w := range warnings {
		add(th.Warn.Render(i18n.Text(w) + "."))
	}
}

// Ages.
const (
	day       = 24 * time.Hour
	week      = 7 * day
	year      = 365 * day
	month     = 30 * day
	tenYears  = 10
	precision = 10
)

// shortAge renders an age for a column: "2.5y", "8mo", "3w", "5d", in
// the words of the large-files module, which has the same column.
func shortAge(d time.Duration) string {
	switch {
	case d >= year:
		return i18n.T("large.short_years", "n", years(d))
	case d >= month:
		return i18n.T("large.short_months", "n", int(d/month))
	case d >= week:
		return i18n.T("large.short_weeks", "n", int(d/week))
	case d >= day:
		return i18n.T("large.short_days", "n", int(d/day))
	default:
		return i18n.T("large.short_today")
	}
}

// formatAge renders an age in words: "2 years", "3 months".
func formatAge(d time.Duration) string {
	switch {
	case d >= year:
		y := float64(d) / float64(year)
		if y >= tenYears || y == math.Trunc(y) {
			return i18n.N("large.years", int(y))
		}

		return i18n.T("large.years_fraction", "years", years(d))
	case d >= month:
		return i18n.N("large.months", int(d/month))
	case d >= week:
		return i18n.N("large.weeks", int(d/week))
	default:
		return i18n.N("large.days", int(d/day))
	}
}

// years is an age in years for a person: one decimal place below ten
// years, whole above.
func years(d time.Duration) string {
	y := float64(d) / float64(year)
	if y >= tenYears {
		return i18n.Itoa(int(y))
	}

	y = math.Round(y*precision) / precision
	if y == math.Trunc(y) {
		return i18n.Itoa(int(y))
	}

	return i18n.Decimal(y, 1)
}
