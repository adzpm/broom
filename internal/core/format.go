package core

import (
	"fmt"
	"strconv"
)

// FormatBytes renders a size the way Finder does: decimal units, one
// decimal place below ten, none above.
func FormatBytes(n int64) string {
	const unit = 1000

	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}

	value := float64(n)

	for _, suffix := range []string{"kB", "MB", "GB", "TB", "PB"} {
		value /= unit
		if value < unit {
			if value < 10 { //nolint:mnd // one decimal place for small numbers
				return fmt.Sprintf("%.1f %s", value, suffix)
			}

			return fmt.Sprintf("%.0f %s", value, suffix)
		}
	}

	return fmt.Sprintf("%.0f EB", value/unit)
}

// Plural returns "1 item" or "3 items".
func Plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}

	return strconv.Itoa(n) + " " + noun + "s"
}
