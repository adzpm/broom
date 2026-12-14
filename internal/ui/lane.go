package ui

import "strings"

// Lane draws the progress of a scan, a check or a clean: a solid bar in
// the brand gradient that grows by eighths of a cell over a track of
// grey blocks. Without colors
// the track is shaded, so the bar and the track are still two shapes.
func (t Theme) Lane(width int, fraction float64) string {
	if width <= 0 {
		return ""
	}

	fraction = min(max(fraction, 0), 1)
	cells := fraction * float64(width)
	whole := int(cells)
	part := int((cells - float64(whole)) * float64(len(blockEighths)))

	full := strings.Repeat("█", whole)
	used := whole

	if part > 0 && whole < width {
		full += blockEighths[part]
		used++
	}

	track := "█"
	if t.Mono {
		track = "░"
	}

	return t.Grad(full, 0) + t.Faint.Render(strings.Repeat(track, width-used))
}

// blockEighths are the heads of a lane between whole cells.
var blockEighths = []string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}
