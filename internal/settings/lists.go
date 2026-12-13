package settings

import (
	"errors"
	"slices"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// exclusionsKey handles a key on the list of exclusions.
func (s *Screen) exclusionsKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	k := s.keys
	n := len(s.cfg.Exclude)

	switch {
	case key.Matches(msg, k.Back):
		s.view, s.problem = viewMain, ""
	case key.Matches(msg, k.Up):
		s.excluded = max(s.excluded-1, 0)
		s.exBand.To(s.excluded)
	case key.Matches(msg, k.Down):
		s.excluded = max(min(s.excluded+1, n-1), 0)
		s.exBand.To(s.excluded)
	case key.Matches(msg, k.Add):
		s.startEdit("~/")
	case key.Matches(msg, k.Remove):
		if s.excluded >= n {
			return s, nil
		}

		path := s.cfg.Exclude[s.excluded]
		if slices.Contains(s.cfg.Inherited.Exclude, path) {
			s.problem = i18n.T("settings.inherited_exclusion")

			return s, nil
		}

		// Taking an exclusion away is the one change that lets broom
		// reach more: it is asked.
		s.removing = path
	}

	return s, nil
}

// answer handles the answer to "stop protecting this path?".
func (s *Screen) answer(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(msg, s.keys.Yes):
		next := s.cfg.Clone()
		path := s.removing
		s.removing = ""

		err := next.RemoveExclusion(s.env, path)
		if err != nil {
			s.problem = i18n.Text(err.Error())

			return nil
		}

		cmd := s.save(next)
		s.excluded = max(min(s.excluded, len(s.cfg.Exclude)-1), 0)

		return cmd
	case key.Matches(msg, s.keys.No):
		s.removing = ""
	}

	return nil
}

func (s *Screen) addExclusion(value string) tea.Cmd {
	next := s.cfg.Clone()

	err := next.AddExclusion(s.env, value)

	switch {
	case errors.Is(err, config.ErrExclusionPattern):
		s.problem = i18n.T("settings.exclusion_pattern")

		return nil
	case errors.Is(err, config.ErrRelativeExclusion):
		s.problem = i18n.T("settings.exclusion_relative")

		return nil
	case err != nil:
		s.problem = i18n.Text(err.Error())

		return nil
	}

	s.editing = nil
	cmd := s.save(next)

	if i := slices.Index(s.cfg.Exclude, mustClean(s, value)); i >= 0 {
		s.excluded = i
		s.exBand.To(i)
	}

	return cmd
}

func mustClean(s *Screen, value string) string {
	clean, _ := config.CheckExclusion(s.env, value)

	return clean
}

// buildRules makes the tree of rules: a group per module, a leaf per
// rule, checked when the rule is on.
func (s *Screen) buildRules() {
	var roots []*ui.Node

	s.rulesRows = map[string]*ui.Node{}

	for _, m := range s.opts.Modules {
		rules := m.Rules(s.env)
		if len(rules) == 0 {
			continue
		}

		group := &ui.Node{Label: i18n.Text(m.Info().Title), Expanded: true}

		for _, r := range rules {
			if _, seen := s.rulesRows[r.ID]; seen {
				continue
			}

			leaf := &ui.Node{
				Label:   i18n.Text(r.Title),
				Search:  r.ID,
				Checked: s.cfg.Enabled(r.ID),
				Data:    r.ID,
			}

			if slices.Contains(s.cfg.Inherited.Off, r.ID) {
				leaf.Disabled, leaf.Badge = true, i18n.T("settings.badge_old_file")
			}

			s.rulesRows[r.ID] = leaf
			group.Children = append(group.Children, leaf)
		}

		roots = append(roots, group)
	}

	cursor := ""
	if s.rules != nil {
		if n := s.rules.Current(); n != nil {
			cursor, _ = n.Data.(string)
		}
	}

	s.rules = ui.NewTree(roots, s.theme)
	s.rules.HideSizes = true
	s.rules.Keys.Toggle = s.keys.Toggle

	if leaf := s.rulesRows[cursor]; leaf != nil {
		for s.rules.Current() != leaf && s.rules.Len() > 0 {
			before := s.rules.Current()
			s.rules.Update(tea.KeyPressMsg{Code: tea.KeyDown})

			if s.rules.Current() == before {
				break
			}
		}
	}
}

// rulesKey handles a key on the tree of rules: a switch is saved as
// soon as it is flipped.
func (s *Screen) rulesKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	if key.Matches(msg, s.keys.Back) {
		s.view, s.problem = viewMain, ""

		return s, nil
	}

	// Of the tree's own keys, those that check many at once do not
	// apply here: every switch is one decision.
	if key.Matches(msg, s.rules.Keys.All) || key.Matches(msg, s.rules.Keys.None) {
		return s, nil
	}

	s.rules.Update(msg)

	next := s.cfg.Clone()
	changed := false

	for id, leaf := range s.rulesRows {
		if leaf.Checked == s.cfg.Enabled(id) {
			continue
		}

		err := next.SetRule(id, leaf.Checked)
		if err != nil {
			leaf.Checked = !leaf.Checked
			s.problem = i18n.T("settings.inherited_rule")

			continue
		}

		changed = true
	}

	if !changed {
		return s, nil
	}

	return s, s.save(next)
}
