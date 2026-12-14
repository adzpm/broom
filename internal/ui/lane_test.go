package ui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

func TestTheLaneFillsItsWidth(t *testing.T) {
	th := NewTheme(true)

	for _, width := range []int{0, 1, 2, 4, 10, 72} {
		for _, f := range []float64{-1, 0, 0.01, 0.33, 0.5, 0.999, 1, 2} {
			assert.Equal(t, width, StringWidth(ansi.Strip(th.Lane(width, f))), "%d %v", width, f)
		}
	}

	assert.Equal(t, "██████████", ansi.Strip(th.Lane(10, 0.5)), "a solid bar over a track of grey blocks")
	assert.Equal(t, "██▌███████", ansi.Strip(th.Lane(10, 0.25)), "it grows by eighths of a cell")
	assert.Equal(t, "██████████", ansi.Strip(th.Lane(10, 1)))

	SetMonochrome(true)
	t.Cleanup(func() { SetMonochrome(false) })

	assert.Equal(t, "█████░░░░░", ansi.Strip(NewTheme(true).Lane(10, 0.5)), "without colors the track is shaded")
}
