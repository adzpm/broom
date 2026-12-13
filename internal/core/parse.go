package core

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrNotASize is returned for a text that is not a size.
var ErrNotASize = errors.New("not a size like 100MB or 1.5GB")

// sizeUnits are decimal, as Finder and the rest of broom show sizes.
var sizeUnits = []struct {
	suffix string
	factor float64
}{
	{"tb", 1e12}, {"t", 1e12},
	{"gb", 1e9}, {"g", 1e9},
	{"mb", 1e6}, {"m", 1e6},
	{"kb", 1e3}, {"k", 1e3},
	{"b", 1},
}

// maxSize is the largest size read: an exabyte.
const maxSize = 1e18

// ParseSize reads a size such as "100MB", "1.5 GB", "1,5 GB", "500m"
// or "2000000". Units are decimal; a comma may stand for the decimal
// point, as many languages write it.
func ParseSize(text string) (int64, error) {
	t := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(text), " ", ""))
	t = strings.ReplaceAll(t, " ", "")
	t = strings.ReplaceAll(t, ",", ".")
	factor := 1.0

	for _, u := range sizeUnits {
		if rest, ok := strings.CutSuffix(t, u.suffix); ok {
			t, factor = rest, u.factor

			break
		}
	}

	n, err := strconv.ParseFloat(t, 64)
	if err != nil || n < 0 || n*factor > maxSize {
		return 0, fmt.Errorf("%q is %w", text, ErrNotASize)
	}

	return int64(n * factor), nil
}
