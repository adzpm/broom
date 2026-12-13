package ui

import "math"

// Glide is the cursor's band of a list a screen draws itself: it
// glides from row to row on a spring, as the band of a Tree does.
//
// Give it the cursor's row on screen with To when a key moves the
// cursor, frames with Frame, and ask Row where to draw the band. A
// list that is never given frames, or a row that changed without a key
// (a resize), gets the band on the cursor at once.
type Glide struct {
	s      Spring
	driven bool
}

// NewGlide makes a band at rest on the first row.
func NewGlide() Glide { return Glide{s: NewSpring(glideFreq, glideDamp, 0)} }

// To sends the band to a row.
func (g *Glide) To(row int) { g.s.Set(float64(row)) }

// Frame advances the band.
func (g *Glide) Frame(msg FrameMsg) {
	g.driven = true
	g.s.Step(msg.Steps)
}

// Activity tells how often the band needs frames.
func (g *Glide) Activity() Activity {
	if g.s.Moving() {
		return Active
	}

	return Still
}

// Row is the row to draw the band on, for a cursor on row cursor.
func (g *Glide) Row(cursor int) int {
	if g.s.Tgt != float64(cursor) {
		g.s.Jump(float64(cursor)) // moved without a key: no frame is coming
	}

	if !g.driven || !Motion() {
		return cursor
	}

	return int(math.Round(g.s.Pos))
}
