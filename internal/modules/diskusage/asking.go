package diskusage

import (
	"context"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/env"
)

// The view asks macOS about the volume of a place (purgeable space,
// snapshots: Inspect) on its own, beside the measure, so that a finished
// measure is never held back by a tool that is slow to answer. What it
// asked, and for which result, is kept here.
//
// A question belongs to one place, the one a measure was started for,
// and has a number no other question has. It runs under a context of
// its own: only what ends the question cancels it, never measuring a
// folder again (r) or stopping that. The screen holds at most two:
//
//   - shown: the question about the place of the result on screen;
//   - next: the question about a new place being measured (after o and
//     enter), until that measure ends.
//
// A question is in one of four states:
//
//	asking   ──answer──▶ answered   (the tool's own limit of ten
//	                                  seconds makes an answer come:
//	                                  unknown, when it is up)
//	asking   ──stop────▶ stopped    (another place is being measured;
//	                                  its space says so, and r asks again)
//	any      ──retire──▶ retired    (dropped: its answer is never shown)
//
// and moves between the two places so:
//
//	start a new place (enter)   next is retired; a new next is asked;
//	                            shown, if still asking, is stopped
//	the new place is measured   shown is retired; next becomes shown
//	                            (with its answer, if it came first)
//	the measure fails or is     next is retired; shown stays as it is
//	stopped (esc)
//	measure again (r), or stop  nothing changes; a stopped shown is
//	that (esc)                  asked again by r
//	leave the view              both are retired
//	an answer comes             it goes to the question with its number,
//	                            if that question is asking; otherwise
//	                            it is dropped
//
// So the screen says "asking macOS…" only while the question about the
// result on screen is asking, and an answer is only ever shown for the
// place it was asked about.
type questions struct {
	shown, next *question
	// ask starts a question: a variable for the tests.
	ask func(ctx context.Context, e env.Env, path string) Space
}

// question is one question to macOS about the volume of a place.
type question struct {
	id     int
	path   string
	cancel context.CancelFunc
	state  questionState
	space  Space
}

type questionState int

const (
	asking questionState = iota
	answered
	stopped
	retired
)

// volumeMsg is what macOS said about the volume of a place, for the
// question with its number.
type volumeMsg struct {
	id    int
	space Space
}

// numbers counts the measures and the questions of every disk usage
// view the program opens. The shell hands a message to whatever screen
// is open when it comes, so the answer to a question, or the end of a
// measure, of a view that was closed can reach the next one: a number
// is never used twice, so it is never taken for that view's own.
var numbers atomic.Int64

// number is a number no measure or question has had.
func number() int { return int(numbers.Add(1)) }

// whyStopped says why a place has no answer: the question was given up
// for another place, and can be asked again.
const whyStopped = "not asked to the end: another place was measured meanwhile; r asks again"

// askVolume is what a question does: find the volume of the place, and
// ask macOS about it. A place on no volume that can be read has nothing
// to say.
func askVolume(ctx context.Context, e env.Env, path string) Space {
	vol, err := VolumeOf(path)
	if err != nil {
		return Space{}
	}

	return Inspect(ctx, e, vol)
}

// newQuestion asks about path, and returns the command that brings the
// answer.
func (q *questions) newQuestion(e env.Env, path string) (*question, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())

	one := &question{id: number(), path: path, cancel: cancel, state: asking, space: Space{Asking: true}}

	ask := q.ask
	if ask == nil {
		ask = askVolume
	}

	id := one.id

	return one, func() tea.Msg { return volumeMsg{id: id, space: ask(ctx, e, path)} }
}

// startPlace: a new place is being measured.
func (q *questions) startPlace(e env.Env, path string) tea.Cmd {
	q.next.retire()

	if q.shown != nil && q.shown.state == asking {
		q.shown.cancel()
		q.shown.state = stopped
		q.shown.space = Space{PurgeableWhy: whyStopped, SnapshotsWhy: whyStopped}
	}

	var cmd tea.Cmd

	q.next, cmd = q.newQuestion(e, path)

	return cmd
}

// placeMeasured: the new place is measured, and its result is shown.
func (q *questions) placeMeasured() {
	if q.next == nil {
		return
	}

	q.shown.retire()
	q.shown, q.next = q.next, nil
}

// placeDropped: the measure of the new place failed or was stopped;
// the result on screen, if any, stays with its own question.
func (q *questions) placeDropped() {
	q.next.retire()
	q.next = nil
}

// again: the folder on screen is measured again. A question that was
// given up for another place is asked again; any other is left alone.
func (q *questions) again(e env.Env) tea.Cmd {
	if q.shown == nil || q.shown.state != stopped {
		return nil
	}

	var cmd tea.Cmd

	q.shown, cmd = q.newQuestion(e, q.shown.path)

	return cmd
}

// renew: what the volume holds changed (snapshots were removed): the
// question about the place on screen is asked anew, whatever its
// state.
func (q *questions) renew(e env.Env) tea.Cmd {
	if q.shown == nil {
		return nil
	}

	q.shown.retire()

	var cmd tea.Cmd

	q.shown, cmd = q.newQuestion(e, q.shown.path)

	return cmd
}

// close: the view is left; nothing more is asked or shown.
func (q *questions) close() {
	q.shown.retire()
	q.next.retire()
	q.shown, q.next = nil, nil
}

// answer takes an answer to the question with its number, while that
// question is asking. It reports whether anything changed.
func (q *questions) answer(msg volumeMsg) bool {
	for _, one := range []*question{q.shown, q.next} {
		if one != nil && one.id == msg.id && one.state == asking {
			one.cancel()
			one.state = answered
			one.space = msg.space

			return true
		}
	}

	return false
}

// space is what is known of the volume of the result on screen.
func (q *questions) space() Space {
	if q.shown == nil {
		return Space{}
	}

	return q.shown.space
}

// retire drops a question: it is not asked any further, and its answer
// is never shown.
func (one *question) retire() {
	if one == nil {
		return
	}

	one.cancel()
	one.state = retired
}
