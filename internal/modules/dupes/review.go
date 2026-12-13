package dupes

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// Badges of the rows of the review. A row never says what it is by
// color alone.
const (
	badgeStays    = "stays"
	badgeHardLink = "hard link"
	badgeNoAccess = "no access"
	badgeMarked   = "tags differ"
)

// unsearched is the data of a row that stands for a folder the search
// did not enter.
type unsearched struct {
	path string
	// denied is set when the system refused access.
	denied bool
	why    string
}

// buildTree arranges the result as a tree: a group per set of
// identical files with its copies below, then the folders that were
// not searched. Nothing is checked: which copies go is for the user
// to say.
func (s *Screen) buildTree() {
	s.rows = make(map[*Copy]*ui.Node)
	s.owner = make(map[*Copy]*Group)
	s.nodes = make(map[*Group]*ui.Node)
	s.labelWidth = 0

	roots := make([]*ui.Node, 0, len(s.result.Groups)+1)

	for _, g := range s.result.Groups {
		node := &ui.Node{Data: g, Expanded: true}

		for _, c := range g.Copies {
			row := &ui.Node{Data: c, Search: c.Path + " " + s.show(c.Path)}

			s.rows[c] = row
			s.owner[c] = g

			node.Children = append(node.Children, row)
		}

		s.nodes[g] = node
		s.dress(g, node)

		roots = append(roots, node)
	}

	if left := s.unsearchedNode(); left != nil {
		roots = append(roots, left)
	}

	s.tree = ui.NewTree(roots, s.theme)
	s.tree.Keys.All = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", i18n.T("keys.select_every_extra_copy")))
	s.tree.Keys.Expand = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.open_close")))
}

// unsearchedNode lists the folders the search did not enter.
func (s *Screen) unsearchedNode() *ui.Node {
	node := &ui.Node{Label: "Not searched", Expanded: true}

	for _, dir := range s.result.Denied {
		node.Children = append(node.Children, &ui.Node{
			Label: s.show(dir), Search: dir, Disabled: true,
			Badge: badgeNoAccess, Tone: ui.ToneBad, Data: &unsearched{path: dir, denied: true},
		})
	}

	for _, u := range s.result.Unsearched {
		node.Children = append(node.Children, &ui.Node{
			Label: s.show(u.Path), Search: u.Path, Disabled: true,
			Badge: u.Why, Tone: ui.ToneWarn, Data: &unsearched{path: u.Path, why: u.Why},
		})
	}

	if len(node.Children) == 0 {
		return nil
	}

	return node
}

// dress sets what the rows of a group show, from which copy stays.
// The copy that stays cannot be checked; that is the one place the
// choice of what goes is made, and plan checks it again.
func (s *Screen) dress(g *Group, node *ui.Node) {
	node.Label = fmt.Sprintf("%s · %d copies of %s", printable(g.Label()), len(g.Copies), core.FormatBytes(g.Size))

	for i, c := range g.Copies {
		row := s.rows[c]

		row.Disabled, row.Reserved, row.Solo = false, false, false
		row.Badge, row.Tone = "", ui.ToneMuted
		row.Size = c.Frees()

		switch {
		case i == g.Keep:
			row.Disabled, row.Checked = true, false
			row.Badge = badgeStays
			row.Size = 0
		case c.Links > 1:
			// Moving one name of a file with other names frees nothing:
			// a decision about this row alone.
			row.Reserved, row.Solo = true, true
			row.Badge, row.Tone = badgeHardLink, ui.ToneWarn
		case g.Marked(c):
			// It would take its Finder tags or comment along.
			row.Reserved, row.Solo = true, true
			row.Badge, row.Tone = badgeMarked, ui.ToneWarn
		}
	}
}

// keep makes a copy the one that stays in its group. The copy that
// stayed until now becomes an extra one, unchecked.
func (s *Screen) keep(c *Copy) {
	g := s.owner[c]

	// Which rows are a decision of their own depends on what stays: a
	// copy with tags that the new one lacks becomes one.
	solo := make(map[*Copy]bool, len(g.Copies))
	for _, other := range g.Copies {
		solo[other] = s.rows[other].Solo
	}

	for i, other := range g.Copies {
		if other == c {
			g.Keep = i
		}
	}

	s.dress(g, s.nodes[g])

	// A check made before the row became such a decision was not that
	// decision: it does not outlive the change.
	for _, other := range g.Copies {
		if row := s.rows[other]; row.Solo && !solo[other] {
			row.Checked = false
		}
	}
}

// relabel cuts the path of every copy to the width of its row, in the
// middle: the end of a path is what tells two copies apart.
func (s *Screen) relabel(width int) {
	// The cursor, the box, the indent and the marker on the left; the
	// size on the right; room for the longest badge.
	const taken = 10 + 9 + 12

	room := max(width-taken, 8) //nolint:mnd // a few characters at least
	if room == s.labelWidth {
		return
	}

	s.labelWidth = room

	for c, row := range s.rows {
		row.Label = ui.FitMiddle(s.show(c.Path), room)
	}
}

// shown reports whether the filter of the tree shows a copy: its
// path matches, or the name of its group does.
func (s *Screen) shown(c *Copy) bool {
	filter := s.tree.Filter()
	if filter == "" {
		return true
	}

	return strings.Contains(strings.ToLower(s.rows[c].Search), filter) ||
		strings.Contains(strings.ToLower(s.nodes[s.owner[c]].Label), filter)
}

// strategy is one way to choose what stays in every group at once.
type strategy struct {
	label string
	// keeper returns the index of the copy that stays, or false to
	// leave the group as it is.
	keeper func(g *Group) (int, bool)
	// needsFolder asks for a folder first.
	needsFolder bool
	// folder is that folder, once given. Every copy in it stays
	// unchecked, not only the one that stays.
	folder string
	// selects tells whether the extra copies are checked afterwards.
	selects bool
}

// strategies are the entries of the smart selection menu.
func strategies() []strategy {
	return []strategy{
		{
			label:   "Keep the oldest copy of each, select the others",
			keeper:  func(g *Group) (int, bool) { return g.Oldest(), true },
			selects: true,
		},
		{
			label:   "Keep the newest copy of each, select the others",
			keeper:  func(g *Group) (int, bool) { return g.Newest(), true },
			selects: true,
		},
		{
			label:       "Keep the copies in a folder, select the others…",
			needsFolder: true,
			selects:     true,
		},
		{
			label:   "Keep what is marked, select every other copy",
			keeper:  func(g *Group) (int, bool) { return g.Keep, true },
			selects: true,
		},
		{
			label:  "Select nothing",
			keeper: func(g *Group) (int, bool) { return g.Keep, true },
		},
	}
}

func (s *Screen) menuKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	all := strategies()

	switch {
	case key.Matches(msg, s.keys.MenuClose):
		s.menu = false
	case key.Matches(msg, s.keys.Up):
		s.menuCursor = max(s.menuCursor-1, 0)
	case key.Matches(msg, s.keys.Down):
		s.menuCursor = min(s.menuCursor+1, len(all)-1)
	case key.Matches(msg, s.keys.MenuApply):
		chosen := all[s.menuCursor]
		s.menu = false

		if chosen.needsFolder {
			return s, s.ask(typingKeepIn, "Keep the copies in: ", s.folderOf())
		}

		s.apply(chosen)
	}

	return s, nil
}

// keepInKey handles a key while the folder whose copies stay is typed.
func (s *Screen) keepInKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch {
	case key.Matches(msg, s.keys.InputCancel):
		s.answered()

		return s, nil
	case key.Matches(msg, s.keys.InputApply):
		folder := filepath.Clean(s.deps.Env.Expand(s.answered()))
		if !filepath.IsAbs(folder) {
			s.notice = "Not a folder: give a path that starts with / or ~/."

			return s, nil
		}

		s.apply(strategy{
			keeper:  func(g *Group) (int, bool) { return g.In(folder) },
			folder:  folder,
			selects: true,
		})

		return s, nil
	}

	var cmd tea.Cmd

	s.input, cmd = s.input.Update(msg)

	return s, cmd
}

// apply runs a strategy over the groups the filter shows. In each it
// sets the copy that stays, then checks the other copies the filter
// shows, or unchecks them. A copy with other names is never checked
// for the user, and with a folder given, neither is a copy in it.
func (s *Screen) apply(st strategy) {
	var groups, checked int

	for _, g := range s.result.Groups {
		if !s.anyShown(g) {
			continue
		}

		keep, ok := st.keeper(g)
		if !ok {
			continue // no copy of this group is in the folder: left as it is
		}

		groups++

		s.keep(g.Copies[keep])

		for _, c := range g.Extras() {
			if !s.shown(c) {
				continue
			}

			row := s.rows[c]
			row.Checked = st.selects && !row.Solo && (st.folder == "" || !within(c.Path, st.folder))

			if row.Checked {
				checked++
			}
		}
	}

	switch {
	case st.folder != "" && groups == 0:
		s.notice = "No group has a copy in " + s.show(st.folder) + ". Nothing was changed."
	case st.folder != "":
		s.notice = fmt.Sprintf("Kept the copies in %s in %s; selected %s.", s.show(st.folder),
			core.Plural(groups, "group"), plural(checked, "other copy", "other copies"))
	case st.selects:
		s.notice = fmt.Sprintf("Selected %s in %s.", plural(checked, "extra copy", "extra copies"),
			core.Plural(groups, "group"))
	default:
		s.notice = "Nothing is selected."
	}
}

func (s *Screen) anyShown(g *Group) bool {
	return slices.ContainsFunc(g.Copies, s.shown)
}

// plural is core.Plural for nouns that do not take an s.
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}

	return fmt.Sprintf("%d %s", n, many)
}

// picks are the checked copies, each with the copy that stays in its
// group. A checked row that is the copy that stays cannot exist (the
// row is disabled); should one appear, it is not picked.
func (s *Screen) picks() []pick {
	var picks []pick

	for _, n := range s.tree.Checked() {
		c, ok := n.Data.(*Copy)
		if !ok {
			continue
		}

		g := s.owner[c]
		if g == nil || c == g.Keeper() {
			continue
		}

		picks = append(picks, pick{group: g, extra: c, keeper: g.Keeper()})
	}

	return picks
}

// makePlan asks the engine about every checked copy and opens the
// confirmation. What the engine already refuses is named there and
// not handed over.
func (s *Screen) makePlan() {
	picks := s.picks()
	if len(picks) == 0 {
		s.notice = "Nothing is selected. Check the copies to move with space, or press s."

		return
	}

	byPath := make(map[string]pick, len(picks))
	for _, p := range picks {
		byPath[p.extra.Path] = p
	}

	var accepted []pick

	s.refused = nil

	for _, check := range s.deps.Engine.Plan(plan(s.deps.Env, picks).items) {
		if check.Err != nil {
			s.refused = append(s.refused, check)

			continue
		}

		accepted = append(accepted, byPath[check.Item.Finding.Path])
	}

	// The rule is built again from what the engine accepts, so that it
	// declares exactly the copies about to be named on screen.
	s.removal = plan(s.deps.Env, accepted)
	s.list = s.confirmLines(accepted)
	s.listTop = 0
	s.state = stateConfirm
}

// selection counts the checked copies and what moving them frees.
func (s *Screen) selection() (int, int64) {
	var (
		count int
		frees int64
	)

	for _, p := range s.picks() {
		count++
		frees += p.extra.Frees()
	}

	return count, frees
}

// refusedReasons summarizes why the engine refuses some copies.
func refusedReasons(checks []safedelete.Check) string {
	var order []string

	seen := make(map[string]bool)

	for _, c := range checks {
		text := safedelete.Explain(c.Err)
		if !seen[text] {
			seen[text] = true

			order = append(order, text)
		}
	}

	return strings.Join(order, "; ")
}
