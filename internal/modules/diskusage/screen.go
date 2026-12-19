package diskusage

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

type state int

const (
	statePick state = iota
	stateScanning
	stateBrowse
	// stateVolume shows the volume of the measured place: its totals,
	// purgeable space, snapshots, and how to get space back.
	stateVolume
)

// wideKeys is the width from which the line of keys has room for the
// key of the volume page as well, in every language.
const wideKeys = 100

// refresh is how often the progress on screen is redrawn.
const refresh = 100 * time.Millisecond

type (
	tickMsg     struct{ run int }
	scanDoneMsg struct {
		run   int
		res   *Result
		vol   Volume
		known bool
		err   error
	}
	measureDoneMsg struct {
		run        int
		old, fresh *Dir
		err        error
	}
	// childClosedMsg tells that the confirmation flow went back.
	childClosedMsg struct{}
)

type keyMap struct {
	Up, Down, PageUp, PageDown, Top, Bottom key.Binding
	Open, Parent, Sort, Rescan, Trash       key.Binding
	Other, Back, Stop, Scan, Volume         key.Binding
	// On the page of a volume: select a snapshot, remove the selected.
	Select, Discard key.Binding
}

func defaultKeys() keyMap {
	return keyMap{
		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.up"))),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.down"))),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", i18n.T("keys.page_up"))),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdn", i18n.T("keys.page_down"))),
		Top:      key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("g/home", i18n.T("keys.first"))),
		Bottom:   key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("G/end", i18n.T("keys.last"))),
		Open:     key.NewBinding(key.WithKeys("enter", "right", "l"), key.WithHelp("enter", i18n.T("keys.open_folder"))),
		Parent:   key.NewBinding(key.WithKeys("backspace", "left", "h"), key.WithHelp("⌫", i18n.T("keys.up_a_folder"))),
		Sort:     key.NewBinding(key.WithKeys("s"), key.WithHelp("s", i18n.T("keys.sort"))),
		Rescan:   key.NewBinding(key.WithKeys("r"), key.WithHelp("r", i18n.T("keys.measure_again"))),
		Trash:    key.NewBinding(key.WithKeys("t", "delete"), key.WithHelp("t", i18n.T("keys.move_to_trash"))),
		Other:    key.NewBinding(key.WithKeys("o"), key.WithHelp("o", i18n.T("keys.other_location"))),
		Back:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.back"))),
		Stop:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.stop"))),
		Scan:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.measure"))),
		Volume:   key.NewBinding(key.WithKeys("v"), key.WithHelp("v", i18n.T("keys.volume"))),
		Select:   key.NewBinding(key.WithKeys("space"), key.WithHelp("space", i18n.T("keys.select"))),
		Discard:  key.NewBinding(key.WithKeys("x"), key.WithHelp("x", i18n.T("keys.remove_selected"))),
	}
}

// Screen is the disk usage view: choose a place, watch it being
// measured, walk its folders largest first, and move an entry to the
// Trash through the usual confirmation.
type Screen struct {
	deps  ui.Deps
	theme ui.Theme
	keys  keyMap
	spin  spinner.Model

	state         state
	width, height int
	run           int
	cancel        context.CancelFunc

	// Choosing a place.
	places []Location
	pick   int

	// Measuring.
	place    Location
	progress *Progress
	started  time.Time
	again    *Dir // the folder being measured again, if that is what runs
	scanErr  error

	// Browsing.
	res     *Result
	vol     Volume
	dir     *Dir
	order   order
	list    []Row
	cursor  int
	top     int
	rows    int // list rows on screen, as last drawn
	message string
	tone    tone

	// The volume of the measured place: whether it could be read, what
	// macOS says beyond its totals, and where its page is scrolled to.
	volKnown bool
	space    Space
	pageTop  int
	// q is what macOS is asked about the volume of a place, and for
	// which result (see questions); space is what the view shows of the
	// answer for the result on screen, kept in step by sync.
	q questions

	// Moving to the Trash: the confirmation flow, and what it acts on.
	child   *ui.Flow
	pending Row
	parent  *Dir

	// Removing snapshots, on the page of the volume: the Time Machine
	// snapshot under the cursor (an index into removable), those
	// selected by key (see snapKey), whether the page follows the
	// cursor, and the removal under way.
	snapCursor  int
	snapChecked map[string]bool
	snapFollow  bool
	snaps       *snapFlow

	// fromPage tells that the folder is measured again from the page of
	// the volume, which is shown again when it is done.
	fromPage bool

	// The cursor's bands, gliding between rows: of the folder, and of
	// the places to choose from.
	band, pickBand ui.Glide
}

func newScreen(deps ui.Deps) *Screen {
	return &Screen{
		deps:  deps,
		theme: ui.NewTheme(deps.Dark),
		keys:  defaultKeys(),
		spin:  ui.NewSpinner(ui.NewTheme(deps.Dark)),
		band:  ui.NewGlide(),

		pickBand:    ui.NewGlide(),
		snapChecked: make(map[string]bool),
	}
}

// Init measures the home folder right away.
func (s *Screen) Init() tea.Cmd {
	s.places = locations(s.deps.Env)

	return s.start(s.places[0])
}

// Title is the screen title.
func (s *Screen) Title() string { return title }

// Capturing reports text input; the view takes none.
func (s *Screen) Capturing() bool { return s.child != nil && s.child.Capturing() }

// Busy reports whether an entry is being moved, or a snapshot removed,
// right now.
func (s *Screen) Busy() bool {
	return s.child != nil && s.child.Busy() || s.snaps != nil && s.snaps.Busy()
}

// Status describes the state for the masthead.
func (s *Screen) Status() string {
	switch {
	case s.snaps != nil:
		return s.snaps.Status()
	case s.child != nil:
		return s.child.Status()
	case s.state == stateScanning:
		return i18n.T("diskusage.status_measuring")
	case (s.state == stateBrowse || s.state == stateVolume) && s.res != nil:
		return i18n.T("diskusage.status_measured", "time", seconds(s.res.Took))
	default:
		return ""
	}
}

// Keys lists the bindings of the current state.
func (s *Screen) Keys() [][]key.Binding {
	k := s.keys

	switch {
	case s.snaps != nil:
		return s.snaps.Keys()
	case s.child != nil:
		return s.child.Keys()
	case s.state == statePick:
		return [][]key.Binding{{k.Scan, k.Back}, {k.Up, k.Down}}
	case s.state == stateScanning:
		return [][]key.Binding{{k.Stop}}
	case s.state == stateVolume && len(s.removable()) > 0:
		return [][]key.Binding{{k.Select, k.Discard, k.Back}, {k.Up, k.Down}, {k.Rescan}}
	case s.state == stateVolume:
		return [][]key.Binding{{k.Back}, {k.Up, k.Down}, {k.Rescan}}
	case s.width >= wideKeys:
		// Room for the key of the volume page in the line of keys too.
		return [][]key.Binding{
			{k.Open, k.Parent, k.Trash, k.Sort, k.Volume},
			{k.Up, k.Down, k.PageUp, k.PageDown, k.Top, k.Bottom},
			{k.Rescan, k.Other, k.Back},
		}
	default:
		// The volume page is reached from the volume line, which shows
		// its key (volumeLine), and from the help.
		return [][]key.Binding{
			{k.Open, k.Parent, k.Trash, k.Sort},
			{k.Volume, k.Up, k.Down, k.PageUp, k.PageDown, k.Top, k.Bottom},
			{k.Rescan, k.Other, k.Back},
		}
	}
}

// Update handles a message.
func (s *Screen) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	if f, ok := msg.(ui.FrameMsg); ok {
		return s, s.frame(f)
	}

	if bg, ok := msg.(tea.BackgroundColorMsg); ok {
		s.theme = ui.NewTheme(bg.IsDark())
	}

	if handled, cmd := s.snapMsg(msg); handled {
		return s, cmd
	}

	if s.child != nil {
		child, cmd := s.child.Update(msg)
		if flow, ok := child.(*ui.Flow); ok {
			s.child = flow
		}

		return s, relay(cmd)
	}

	switch msg := msg.(type) {
	case spinner.TickMsg:
		if s.state != stateScanning {
			return s, nil
		}

		var cmd tea.Cmd

		s.spin, cmd = s.spin.Update(msg)

		return s, cmd
	case tickMsg:
		if msg.run != s.run || s.state != stateScanning {
			return s, nil
		}

		return s, s.tick()
	case scanDoneMsg:
		return s.scanDone(msg)
	case volumeMsg:
		s.answered(msg)

		return s, nil
	case measureDoneMsg:
		return s.measureDone(msg)
	case tea.KeyPressMsg:
		return s.key(msg)
	}

	return s, nil
}

// snapMsg takes the end of the confirmation flow of the Trash, and the
// messages of a removal of snapshots while one is open: everything but
// what macOS says of the volume, which still reaches the page below.
func (s *Screen) snapMsg(msg tea.Msg) (bool, tea.Cmd) {
	if _, ok := msg.(childClosedMsg); ok {
		s.closeChild()

		return true, nil
	}

	if closed, ok := msg.(snapClosedMsg); ok {
		return true, s.closeSnaps(closed.ran)
	}

	if s.snaps == nil {
		return false, nil
	}

	if answer, ok := msg.(volumeMsg); ok {
		s.answered(answer)

		return true, nil
	}

	return true, s.snaps.Update(msg)
}

// relay passes on the commands of the confirmation flow, and turns its
// request to close into a message for this screen: the flow is a part
// of this screen, not a screen of the shell.
func relay(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}

	return func() tea.Msg {
		msg := cmd()
		if _, ok := msg.(ui.BackMsg); ok {
			return childClosedMsg{}
		}

		return msg
	}
}

func (s *Screen) tick() tea.Cmd {
	run := s.run

	return tea.Tick(refresh, func(time.Time) tea.Msg { return tickMsg{run: run} })
}

// start measures a place from scratch.
func (s *Screen) start(place Location) tea.Cmd {
	ctx := s.begin()
	s.place, s.again, s.scanErr = place, nil, nil

	run, progress, now := s.run, s.progress, s.deps.Env.Now

	// macOS is asked about the volume while the place is measured, on
	// its own: the measure is shown when it ends, and the volume lines
	// fill in when macOS answers (or when its time is up, as unknown).
	// The question is the last command of the batch.
	asked := s.q.startPlace(s.deps.Env, place.Path)
	s.sync()

	return tea.Batch(ui.SpinnerTick(s.spin), s.tick(), func() tea.Msg {
		res, err := Scan(ctx, place.Path, progress, now)

		var (
			vol   Volume
			known bool
		)

		if err == nil {
			var verr error

			vol, verr = VolumeOf(place.Path)
			known = verr == nil
		}

		return scanDoneMsg{run: run, res: res, vol: vol, known: known, err: err}
	}, asked)
}

// answered takes an answer of macOS to the question it belongs to.
func (s *Screen) answered(msg volumeMsg) {
	if s.q.answer(msg) {
		s.sync()
	}
}

// measureAgain measures the folder on screen again, and asks macOS
// again about its volume if that question was given up for another
// place.
func (s *Screen) measureAgain() tea.Cmd {
	cmd := s.measure()

	if asked := s.q.again(s.deps.Env); asked != nil {
		s.sync()

		cmd = tea.Batch(cmd, asked)
	}

	return cmd
}

// sync shows what is known of the volume of the result on screen. A
// snapshot no longer listed is no longer selected, and the cursor
// stays on the list.
func (s *Screen) sync() {
	s.space = s.q.space()

	if s.snapChecked == nil {
		s.snapChecked = make(map[string]bool)
	}

	offered := s.removable()
	listed := make(map[string]bool, len(offered))

	for _, snap := range offered {
		listed[snapKey(snap)] = true
	}

	for k := range s.snapChecked {
		if !listed[k] {
			delete(s.snapChecked, k)
		}
	}

	s.snapCursor = min(max(s.snapCursor, 0), max(len(offered)-1, 0))
}

// leave closes the view: what is still asked of macOS is given up.
func (s *Screen) leave() tea.Cmd {
	if s.cancel != nil {
		s.cancel()
	}

	s.q.close()
	s.sync()

	return ui.Back
}

// measure measures the current folder again.
func (s *Screen) measure() tea.Cmd {
	ctx := s.begin()
	s.again = s.dir

	run, progress, now, res, dir := s.run, s.progress, s.deps.Env.Now, s.res, s.dir

	return tea.Batch(ui.SpinnerTick(s.spin), s.tick(), func() tea.Msg {
		fresh, err := res.Measure(ctx, dir, progress, now)

		return measureDoneMsg{run: run, old: dir, fresh: fresh, err: err}
	})
}

func (s *Screen) begin() context.Context {
	if s.cancel != nil {
		s.cancel()
	}

	ctx, cancel := context.WithCancel(context.Background())

	s.cancel = cancel
	s.run = number()
	s.state = stateScanning
	s.progress = &Progress{}
	s.started = s.deps.Env.Now()
	s.message = ""

	return ctx
}

func (s *Screen) scanDone(msg scanDoneMsg) (ui.Screen, tea.Cmd) {
	if msg.run != s.run || s.state != stateScanning {
		return s, nil
	}

	if msg.err != nil {
		s.scanErr = msg.err
		s.state = statePick
		s.q.placeDropped()
		s.sync()

		return s, nil
	}

	s.res, s.vol, s.volKnown = msg.res, msg.vol, msg.known
	s.q.placeMeasured()
	s.sync()

	s.order = bySize
	s.enter(s.res.Root, 0)

	return s, nil
}

func (s *Screen) measureDone(msg measureDoneMsg) (ui.Screen, tea.Cmd) {
	if msg.run != s.run || s.state != stateScanning {
		return s, nil
	}

	s.state = stateBrowse

	// Measured again from the page of the volume: back on that page.
	if s.fromPage {
		s.state, s.fromPage = stateVolume, false
	}

	if msg.err != nil {
		s.say(toneBad, i18n.T("diskusage.remeasure_failed", "error", i18n.Text(msg.err.Error())))

		return s, nil
	}

	s.res.Replace(msg.old, msg.fresh)

	if s.dir == msg.old {
		s.dir = msg.fresh
	}

	s.refresh(s.cursor)
	s.say(toneMuted, i18n.T("diskusage.measured_again", "time", seconds(took(msg.fresh))))

	return s, nil
}

func (s *Screen) key(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch s.state {
	case statePick:
		return s.pickKey(msg)
	case stateScanning:
		if key.Matches(msg, s.keys.Stop) {
			s.cancel()
			s.run = number()

			switch {
			case s.again != nil:
				s.state = stateBrowse
				s.say(toneMuted, i18n.T("diskusage.stopped"))
			case s.res != nil:
				s.state = stateBrowse
				s.q.placeDropped()
				s.sync()
			default:
				return s, s.leave()
			}
		}

		return s, nil
	case stateBrowse:
		return s.browseKey(msg)
	case stateVolume:
		return s.volumeKey(msg)
	}

	return s, nil
}

// volumeKey scrolls the volume page, and leaves it. Where the page
// lists Time Machine snapshots, the arrows move the cursor over them
// (and scroll on past the first and the last), space selects the one
// under the cursor, and x removes those selected, after a look and a
// confirmation.
func (s *Screen) volumeKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	offered := s.removable()
	s.message = ""

	switch {
	case key.Matches(msg, s.keys.Up) && len(offered) > 0 && s.snapCursor > 0:
		s.snapCursor--
		s.snapFollow = true
	case key.Matches(msg, s.keys.Down) && len(offered) > 0 && s.snapCursor < len(offered)-1:
		s.snapCursor++
		s.snapFollow = true
	case key.Matches(msg, s.keys.Up):
		s.pageTop = max(s.pageTop-1, 0)
		s.snapFollow = false
	case key.Matches(msg, s.keys.Down):
		s.pageTop++
		s.snapFollow = false
	case key.Matches(msg, s.keys.Select) && len(offered) > 0:
		k := snapKey(offered[min(s.snapCursor, len(offered)-1)])
		s.snapChecked[k] = !s.snapChecked[k]
		s.snapFollow = true
	case key.Matches(msg, s.keys.Discard) && len(offered) > 0:
		return s, s.removeSnapshots()
	case key.Matches(msg, s.keys.Back, s.keys.Volume):
		s.state = stateBrowse
	case key.Matches(msg, s.keys.Rescan):
		return s, s.measurePage()
	}

	return s, nil
}

// measurePage measures the folder again from the page of the volume,
// and asks macOS again about the volume, its snapshots included: the
// page never shows a list read earlier.
func (s *Screen) measurePage() tea.Cmd {
	cmd := s.measure()
	s.fromPage = true

	if asked := s.q.renew(s.deps.Env); asked != nil {
		s.sync()

		cmd = tea.Batch(cmd, asked)
	}

	return cmd
}

// removable are the snapshots the page offers for removal: Time
// Machine's, named exactly as Time Machine names them, of the volume on
// screen, on no volume the configuration excludes, and of no moment
// another mounted volume has a snapshot of. The sealed system, updates
// and other applications' are listed and never offered.
func (s *Screen) removable() []Snapshot {
	if !s.volKnown || !s.vol.APFS() || s.space.Asking || !s.space.SnapshotsKnown {
		return nil
	}

	var out []Snapshot

	for _, snap := range s.space.Snapshots {
		if ok, _ := s.offer(snap); ok {
			out = append(out, snap)
		}
	}

	return out
}

// offer says whether the page offers a snapshot, and why not for a
// Time Machine snapshot it keeps: the volume is excluded, or tmutil
// would take a snapshot of another volume with it. The second look
// before the command asks all of it again.
func (s *Screen) offer(snap Snapshot) (bool, string) {
	if !Removable(snap) {
		return false, ""
	}

	if volumeExcluded(s.deps.Config, snap.Volume) {
		return false, i18n.T("diskusage.snap_not_offered_excluded", "volume", core.Visible(snap.Volume))
	}

	// The other volumes could not be listed: whether tmutil would take
	// a snapshot of theirs too is not known, and the plan would refuse.
	if !s.space.OthersKnown {
		return false, i18n.T("diskusage.snap_not_offered_unknown")
	}

	all := slices.Concat(s.space.Snapshots, s.space.Others)
	if other, ok := collision(snap.Volume, TimeMachineDate(snap), all); ok {
		return false, i18n.T("diskusage.snap_not_offered_same", "volume", core.Visible(other.Volume))
	}

	return true, ""
}

// snapKey tells a snapshot apart from every other: its volume and its
// name.
func snapKey(snap Snapshot) string { return snap.Volume + "\x00" + snap.Name }

// selectedSnapshots are the snapshots selected that the page still
// offers, in the order of the page. Nothing is ever selected for the
// user.
func (s *Screen) selectedSnapshots() []Snapshot {
	var out []Snapshot

	for _, snap := range s.removable() {
		if s.snapChecked[snapKey(snap)] {
			out = append(out, snap)
		}
	}

	return out
}

// removeSnapshots opens the removal of the snapshots selected: they are
// looked at again, and the confirmation names each with its command.
func (s *Screen) removeSnapshots() tea.Cmd {
	chosen := s.selectedSnapshots()
	if len(chosen) == 0 {
		s.say(toneMuted, i18n.T("diskusage.snap_select_first"))

		return nil
	}

	var cmd tea.Cmd

	s.snaps, cmd = newSnapFlow(s.deps, s.theme, chosen)

	return cmd
}

// closeSnaps goes back to the page of the volume. When a command ran,
// the volume has changed: its totals are read again, macOS is asked
// again, and what was selected is forgotten.
func (s *Screen) closeSnaps(ran bool) tea.Cmd {
	s.snaps = nil

	if !ran {
		return nil
	}

	clear(s.snapChecked)

	if vol, err := VolumeOf(s.res.Path); err == nil {
		s.vol, s.volKnown = vol, true
	}

	cmd := s.q.renew(s.deps.Env)
	s.sync()

	return cmd
}

func (s *Screen) pickKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch {
	case key.Matches(msg, s.keys.Up):
		s.pick = max(s.pick-1, 0)
		s.pickBand.To(s.pick)
	case key.Matches(msg, s.keys.Down):
		s.pick = min(s.pick+1, len(s.places)-1)
		s.pickBand.To(s.pick)
	case key.Matches(msg, s.keys.Scan):
		return s, s.start(s.places[s.pick])
	case key.Matches(msg, s.keys.Back):
		if s.res == nil {
			return s, s.leave()
		}

		s.state = stateBrowse
	}

	return s, nil
}

func (s *Screen) browseKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	k := s.keys
	page := max(s.rows-1, 1)

	switch {
	case key.Matches(msg, k.Up):
		s.move(-1)
	case key.Matches(msg, k.Down):
		s.move(1)
	case key.Matches(msg, k.PageUp):
		s.move(-page)
	case key.Matches(msg, k.PageDown):
		s.move(page)
	case key.Matches(msg, k.Top):
		s.move(-len(s.list))
	case key.Matches(msg, k.Bottom):
		s.move(len(s.list))
	case key.Matches(msg, k.Open):
		s.open()
	case key.Matches(msg, k.Parent):
		s.up()
	case key.Matches(msg, k.Sort):
		s.order = (s.order + 1) % orders
		s.refresh(0)
		s.say(toneMuted, i18n.T("diskusage.sorted", "order", s.order.String()))
	case key.Matches(msg, k.Rescan):
		return s, s.measureAgain()
	case key.Matches(msg, k.Volume):
		s.state, s.pageTop, s.snapFollow = stateVolume, 0, false
	case key.Matches(msg, k.Trash):
		return s, s.trash()
	case key.Matches(msg, k.Other):
		s.places = locations(s.deps.Env)
		s.pick = 0
		s.scanErr = nil
		s.state = statePick
	case key.Matches(msg, k.Back):
		return s, s.leave()
	}

	return s, nil
}

// tone is how a remark on the message line reads.
type tone int

const (
	toneMuted tone = iota
	toneGood
	toneWarn
	toneBad
)

// say puts a remark on the message line until the next action.
func (s *Screen) say(t tone, text string) {
	s.tone, s.message = t, text
}

func (s *Screen) move(delta int) {
	s.cursor = min(max(s.cursor+delta, 0), max(len(s.list)-1, 0))
	s.message = ""
	s.scroll()
	s.band.To(s.cursor - s.top)
}

// scroll keeps the cursor on screen, in the rows the list had when it
// was last drawn.
func (s *Screen) scroll() {
	if s.cursor < s.top {
		s.top = s.cursor
	}

	if s.cursor >= s.top+s.rows {
		s.top = s.cursor - s.rows + 1
	}

	s.top = min(max(s.top, 0), max(len(s.list)-s.rows, 0))
}

// enter shows the folder d with the cursor on row at.
func (s *Screen) enter(d *Dir, at int) {
	s.dir = d
	s.state = stateBrowse
	s.top = 0
	s.refresh(at)
}

// refresh lists the current folder again and puts the cursor on row at.
func (s *Screen) refresh(at int) {
	s.list = rows(s.dir, s.order)
	s.cursor = min(max(at, 0), max(len(s.list)-1, 0))
}

func (s *Screen) current() (Row, bool) {
	if s.cursor < 0 || s.cursor >= len(s.list) {
		return Row{}, false
	}

	return s.list[s.cursor], true
}

func (s *Screen) open() {
	row, ok := s.current()

	switch {
	case !ok:
		return
	case row.Dir == nil:
		s.say(toneMuted, i18n.T("diskusage.a_file"))
	case row.Dir.Flags&flagMount != 0:
		s.say(toneWarn, i18n.T("diskusage.mounted_here"))
	case row.Dir.Flags&flagAlias != 0:
		s.say(toneMuted, i18n.T("diskusage.same_folder", "path", row.Dir.Note()))
	case row.Dir.Flags&flagDenied != 0 && len(row.Dir.Dirs)+len(row.Dir.Files) == 0:
		s.say(toneBad, i18n.T("diskusage.unreadable_folder", "hint", i18n.Text(core.FullDiskAccessHint)))
	default:
		s.message = ""
		s.enter(row.Dir, 0)
	}
}

// up goes to the parent folder, with the cursor on the folder it left.
func (s *Screen) up() {
	if s.dir.Parent == nil {
		s.say(toneMuted, i18n.T("diskusage.top"))

		return
	}

	left := s.dir
	s.message = ""
	s.enter(left.Parent, 0)

	for i, r := range s.list {
		if r.Dir == left {
			s.cursor = i
		}
	}
}

// trash checks the entry under the cursor and, when the engine would
// take it, opens the confirmation. A refusal is shown with its reason
// right here.
func (s *Screen) trash() tea.Cmd {
	row, ok := s.current()
	if !ok {
		return nil
	}

	rule := trashRule(s.deps.Env)

	f, err := finding(s.deps.Env, s.deps.Config, rule, s.res, s.dir, row)
	if err != nil {
		s.say(toneWarn, i18n.T("diskusage.not_moved", "reason", i18n.Text(err.Error())))

		return nil
	}

	// The engine's check (it looks through a folder, which takes a
	// while on a large one) runs in the flow, off the interface, with
	// progress; a refusal comes back here, see closeChild.
	s.pending, s.parent = row, s.dir
	s.child = ui.NewConfirmFlow(ui.FlowConfig{Title: s.Title(), Rules: []core.Rule{rule}}, s.deps,
		[]core.Finding{f}, s.res.MeasuredAt(s.dir))

	return relay(s.child.Init())
}

// closeChild takes what the confirmation flow did into the tree.
func (s *Screen) closeChild() {
	results, refused := s.child.Results(), s.child.Refused()
	s.child = nil

	switch {
	case len(results) == 0 && len(refused) > 0:
		s.say(toneWarn, i18n.T("diskusage.not_moved", "reason", ui.Explain(refused[0].Err)))

		return
	case len(results) == 0:
		s.say(toneMuted, i18n.T("diskusage.nothing_moved"))

		return
	}

	r := results[0]
	name := filepath.Base(r.Item.Finding.Path)

	switch r.Outcome {
	case safedelete.OutcomeTrashed:
		s.res.Moved(s.parent, s.pending, r.TrashPath)
		s.say(toneGood, i18n.T("diskusage.moved", "name", name, "size", i18n.Bytes(r.Freed)))
	case safedelete.OutcomeSkipped:
		s.res.Forget(s.parent, s.pending)
		s.say(toneMuted, i18n.T("diskusage.already_gone", "name", name))
	case safedelete.OutcomeRemoved, safedelete.OutcomeRefused, safedelete.OutcomeFailed, safedelete.OutcomeCanceled:
		s.say(toneBad, i18n.T("diskusage.not_moved", "reason", ui.Explain(r.Err)))
	default:
		s.say(toneBad, i18n.T("diskusage.not_moved", "reason", ui.Explain(r.Err)))
	}

	if s.dir == s.parent {
		s.refresh(s.cursor)
	}
}

func seconds(d time.Duration) string {
	return i18n.T("diskusage.seconds", "seconds", i18n.Decimal(d.Seconds(), 1))
}

// took is how long measuring the folder again took.
func took(d *Dir) time.Duration {
	_, t := d.measuredAgain()

	return t
}
