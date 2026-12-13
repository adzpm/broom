package dupes

import (
	"charm.land/bubbles/v2/key"

	"github.com/adzpm/broom/internal/i18n"
)

// keys are the bindings of the screen, besides those of its tree.
type keys struct {
	// Setup.
	Search, Add, Drop, Smaller, Larger, Up, Down key.Binding
	// Size stands for Smaller and Larger in the footer.
	Size key.Binding
	// Searching and moving.
	Stop, Cancel key.Binding
	// Review.
	Keep, Smart, Filter, Move, Rescan, Back key.Binding
	// The smart selection menu.
	MenuApply, MenuClose key.Binding
	// Confirmation.
	Confirm, Decline                           key.Binding
	ListUp, ListDown, ListPageUp, ListPageDown key.Binding
	// Summary.
	Again key.Binding
	// The text field.
	InputApply, InputCancel key.Binding
}

func defaultKeys() keys {
	return keys{
		Search:  key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.search"))),
		Add:     key.NewBinding(key.WithKeys("a"), key.WithHelp("a", i18n.T("keys.add_folder"))),
		Drop:    key.NewBinding(key.WithKeys("d", "x", "backspace", "delete"), key.WithHelp("d", i18n.T("keys.drop_folder"))),
		Smaller: key.NewBinding(key.WithKeys("-", "["), key.WithHelp("-", i18n.T("keys.compare_smaller_files_too"))),
		Larger:  key.NewBinding(key.WithKeys("+", "=", "]"), key.WithHelp("+", i18n.T("keys.compare_larger_files_only"))),
		Size:    key.NewBinding(key.WithKeys("-", "+"), key.WithHelp("-/+", i18n.T("keys.size"))),
		Up:      key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.up"))),
		Down:    key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.down"))),

		Stop:   key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.stop"))),
		Cancel: key.NewBinding(key.WithKeys("esc", "q", "ctrl+c"), key.WithHelp("esc", i18n.T("keys.stop"))),

		Keep:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.keep_this"))),
		Smart:  key.NewBinding(key.WithKeys("s"), key.WithHelp("s", i18n.T("keys.smart_select"))),
		Filter: key.NewBinding(key.WithKeys("/"), key.WithHelp("/", i18n.T("keys.filter"))),
		Move:   key.NewBinding(key.WithKeys("c"), key.WithHelp("c", i18n.T("keys.to_trash"))),
		Rescan: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", i18n.T("keys.search_again"))),
		Back:   key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.back"))),

		MenuApply: key.NewBinding(key.WithKeys("enter", "space"), key.WithHelp("enter", i18n.T("keys.apply"))),
		MenuClose: key.NewBinding(key.WithKeys("esc", "s"), key.WithHelp("esc", i18n.T("keys.close"))),

		Confirm:      key.NewBinding(key.WithKeys("y"), key.WithHelp("y", i18n.T("keys.yes_move_to_trash"))),
		Decline:      key.NewBinding(key.WithKeys("n", "esc"), key.WithHelp("n/esc", i18n.T("keys.go_back"))),
		ListUp:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.scroll_the_list_up"))),
		ListDown:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.scroll_the_list_down"))),
		ListPageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", i18n.T("keys.page_up"))),
		ListPageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdn", i18n.T("keys.page_down"))),

		Again: key.NewBinding(key.WithKeys("enter", "r"), key.WithHelp("enter", i18n.T("keys.search_again"))),

		InputApply:  key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.accept"))),
		InputCancel: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.cancel"))),
	}
}

// Keys lists the bindings of the current state: the first group for
// the footer, all of them for the help overlay.
func (s *Screen) Keys() [][]key.Binding {
	k, t := s.keys, s.tree.Keys

	if s.typing != typingNothing {
		return [][]key.Binding{{k.InputApply, k.InputCancel}}
	}

	switch s.state {
	case stateSetup:
		return [][]key.Binding{{k.Search, k.Add, k.Drop, k.Size}, {k.Up, k.Down, k.Smaller, k.Larger, k.Back}}
	case stateSearching:
		return [][]key.Binding{{k.Stop}}
	case stateReview:
		return s.reviewKeys()
	case stateConfirm:
		return [][]key.Binding{
			{k.Confirm, k.Decline},
			{k.ListUp, k.ListDown, k.ListPageUp, k.ListPageDown},
		}
	case stateMoving:
		return [][]key.Binding{{k.Cancel}}
	case stateSummary:
		return [][]key.Binding{{k.Again, k.Back}}
	default:
		return [][]key.Binding{{t.Up, t.Down}}
	}
}

func (s *Screen) reviewKeys() [][]key.Binding {
	k, t := s.keys, s.tree.Keys

	switch {
	case s.menu:
		return [][]key.Binding{{k.MenuApply, k.MenuClose}, {k.Up, k.Down}}
	case s.result == nil || len(s.result.Groups) == 0:
		return [][]key.Binding{{k.Rescan, k.Back}}
	}

	// Enter keeps the copy under the cursor, and opens or closes a group.
	enter := t.Expand
	if s.current() != nil {
		enter = k.Keep
	}

	return [][]key.Binding{
		{t.Toggle, enter, k.Smart, k.Move},
		{t.Up, t.Down, t.PageUp, t.PageDown, t.Top, t.Bottom, t.Open, t.Close},
		{t.All, t.None, k.Filter, k.Rescan, k.Back},
	}
}
