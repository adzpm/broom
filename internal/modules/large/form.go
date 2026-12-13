package large

import (
	"strconv"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/ui"
)

// limitsForm edits the settings of the next scan.
type limitsForm struct {
	inputs  []textinput.Model
	current int
	err     string
}

// The fields of the form, in order.
const (
	fieldMinSize = iota
	fieldOlderThan
	fieldOldMinSize
	fieldCount
)

// Widths of the form's columns.
const (
	labelWidth = 38
	inputWidth = 12
)

func newLimitsForm(s Settings) *limitsForm {
	values := [fieldCount]string{
		fieldMinSize:    core.FormatBytes(s.MinSize),
		fieldOlderThan:  shortSetting(s.OlderThan),
		fieldOldMinSize: core.FormatBytes(s.OldMinSize),
	}

	f := &limitsForm{}

	for _, v := range values {
		in := textinput.New()
		in.Prompt = ""
		in.CharLimit = 20
		in.SetWidth(inputWidth)
		in.SetValue(v)
		f.inputs = append(f.inputs, in)
	}

	return f
}

func (f *limitsForm) focusCmd() tea.Cmd {
	for i := range f.inputs {
		f.inputs[i].Blur()
	}

	return f.inputs[f.current].Focus()
}

func (f *limitsForm) next(back bool) tea.Cmd {
	step := 1
	if back {
		step = fieldCount - 1
	}

	f.current = (f.current + step) % fieldCount

	return f.focusCmd()
}

func (f *limitsForm) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd

	f.inputs[f.current], cmd = f.inputs[f.current].Update(msg)

	// Typing clears the complaint; the cursor blinking does not.
	if _, typed := msg.(tea.KeyPressMsg); typed {
		f.err = ""
	}

	return cmd
}

// settings reads the form.
func (f *limitsForm) settings() (Settings, error) {
	var s Settings

	minSize, err := ParseSize(f.inputs[fieldMinSize].Value())
	if err != nil {
		f.current = fieldMinSize

		return s, err
	}

	olderThan, err := ParseAge(f.inputs[fieldOlderThan].Value())
	if err != nil {
		f.current = fieldOlderThan

		return s, err
	}

	oldMinSize, err := ParseSize(f.inputs[fieldOldMinSize].Value())
	if err != nil {
		f.current = fieldOldMinSize

		return s, err
	}

	return Settings{MinSize: minSize, OlderThan: olderThan, OldMinSize: oldMinSize}, nil
}

func (f *limitsForm) view(th ui.Theme, width int) []string {
	field := func(i int, label string) string {
		mark := "  "
		if i == f.current {
			mark = th.Accent.Render("▌ ")
		}

		return margin + mark + ui.Fit(label, labelWidth) + "[" + f.inputs[i].View() + "]"
	}

	lines := []string{
		"",
		margin + th.Title.Render("Limits of the scan"),
		"",
		field(fieldMinSize, "Large files: at least"),
		field(fieldOlderThan, "Old files: not opened or changed for"),
		field(fieldOldMinSize, "Old files: at least"),
		"",
	}

	for _, l := range ui.Wrap("Sizes like 100MB or 1.5GB. Ages like 1y, 18m (months), 6w or 90d. "+
		"The age of a file goes by the last time it was opened or read where the disk records it, "+
		"else by when it was last changed.", width-2*len(margin)) {
		lines = append(lines, margin+th.Muted.Render(l))
	}

	if f.err != "" {
		lines = append(lines, "", margin+th.Bad.Render(f.err))
	}

	return append(lines, "", margin+th.Key.Render("enter")+" scan again    "+th.Key.Render("tab")+
		" next field    "+th.Key.Render("esc")+" cancel")
}

// shortSetting renders an age the way it is typed.
func shortSetting(d time.Duration) string {
	switch {
	case d >= year && d%year == 0:
		return strconv.Itoa(int(d/year)) + "y"
	case d >= month && d%month == 0:
		return strconv.Itoa(int(d/month)) + "m"
	default:
		return strconv.Itoa(int(d/day)) + "d"
	}
}
