package large

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
)

// Names of the settings, as flags of scan and clean.
const (
	settingMinSize    = "min-size"
	settingOlderThan  = "older-than"
	settingOldMinSize = "old-min-size"
)

// Settings decide what the scan reports.
type Settings struct {
	// MinSize makes a file large: at least this many bytes on disk.
	MinSize int64
	// OlderThan makes a file old: not used for at least this long.
	OlderThan time.Duration
	// OldMinSize leaves out old files smaller than this: a small file
	// frees nothing worth a look.
	OldMinSize int64
}

const (
	megabyte = 1000 * 1000
	day      = 24 * time.Hour
	week     = 7 * day
	// year and month are calendar averages, for ages shown and typed.
	year  = 365 * day
	month = 30 * day
)

// Defaults are the settings without any flag.
func Defaults() Settings {
	const largeMB, oldMB = 100, 10

	return Settings{MinSize: largeMB * megabyte, OlderThan: year, OldMinSize: oldMB * megabyte}
}

// Labels of the settings, as the settings screen names them.
const (
	labelMinSize    = "Large files: at least"
	labelOlderThan  = "Old files: not opened or changed for"
	labelOldMinSize = "Old files: at least"
)

// FromConfig are the defaults with the values the configuration saves
// in their place. A saved value that cannot be used was reported when
// the configuration was read; the default stands for it.
func FromConfig(cfg config.Config) Settings {
	s := Defaults()

	for name, value := range cfg.Module(ModuleID) {
		if next, err := s.Apply(map[string]string{name: value}); err == nil {
			s = next
		}
	}

	return s
}

func checkSize(value string) error {
	_, err := ParseSize(value)

	return err
}

func checkAge(value string) error {
	_, err := ParseAge(value)

	return err
}

// ErrBadSetting is returned for a setting that cannot be understood.
var ErrBadSetting = errors.New("bad setting")

// Apply returns the settings with the given values in place of the
// defaults.
func (s Settings) Apply(values map[string]string) (Settings, error) {
	var err error

	for name, value := range values {
		switch name {
		case settingMinSize:
			s.MinSize, err = ParseSize(value)
		case settingOldMinSize:
			s.OldMinSize, err = ParseSize(value)
		case settingOlderThan:
			s.OlderThan, err = ParseAge(value)
		default:
			err = fmt.Errorf("%w: unknown setting %q", ErrBadSetting, name)
		}

		if err != nil {
			return s, fmt.Errorf("--%s: %w", name, err)
		}
	}

	return s, nil
}

// Describe says what the settings select, in a few words.
func (s Settings) Describe() string {
	return i18n.T("large.describe", "size", i18n.Bytes(s.MinSize), "age", FormatAge(s.OlderThan),
		"old_size", i18n.Bytes(s.OldMinSize))
}

// ParseSize reads a size such as "100MB", "1.5 GB", "500m" or "2000000".
// Units are decimal.
func ParseSize(text string) (int64, error) {
	n, err := core.ParseSize(text)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrBadSetting, err)
	}

	return n, nil
}

// ageUnits are the units an age is typed in; m is months, as nobody
// asks for files unused for minutes.
var ageUnits = []struct {
	suffix string
	unit   time.Duration
}{
	{"years", year}, {"year", year}, {"y", year},
	{"months", month}, {"month", month}, {"mo", month}, {"m", month},
	{"weeks", week}, {"week", week}, {"w", week},
	{"days", day}, {"day", day}, {"d", day},
}

// ParseAge reads an age such as "1y", "18m" (months), "6w" or "90d".
func ParseAge(text string) (time.Duration, error) {
	t := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(text), " ", ""))

	for _, u := range ageUnits {
		if !strings.HasSuffix(t, u.suffix) {
			continue
		}

		n, err := strconv.ParseFloat(strings.TrimSuffix(t, u.suffix), 64)
		if err != nil || n <= 0 || n > 1000 {
			break
		}

		return time.Duration(n * float64(u.unit)), nil
	}

	return 0, fmt.Errorf("%w: %q is not an age like 1y, 18m (months), 6w or 90d", ErrBadSetting, text)
}

// FormatAge renders an age in the largest unit that fits: "2.5 years",
// "8 months", "3 weeks", "5 days".
func FormatAge(d time.Duration) string {
	switch {
	case d >= year:
		y := years(d)
		if y == math.Trunc(y) {
			return i18n.N("large.years", int(y))
		}

		return i18n.T("large.years_fraction", "years", i18n.Decimal(y, 1))
	case d >= month:
		return i18n.N("large.months", int(d/month))
	case d >= week:
		return i18n.N("large.weeks", int(d/week))
	default:
		return i18n.N("large.days", int(d/day))
	}
}

// ShortAge renders an age for a column: "2.5y", "8mo", "3w", "5d".
func ShortAge(d time.Duration) string {
	switch {
	case d >= year:
		y := years(d)
		if y == math.Trunc(y) {
			return i18n.T("large.short_years", "n", int(y))
		}

		return i18n.T("large.short_years", "n", i18n.Decimal(y, 1))
	case d >= month:
		return i18n.T("large.short_months", "n", int(d/month))
	case d >= week:
		return i18n.T("large.short_weeks", "n", int(d/week))
	case d >= day:
		return i18n.T("large.short_days", "n", int(d/day))
	default:
		return i18n.T("large.short_today")
	}
}

// tenYears is the age from which years are counted whole.
const tenYears = 10

// years is an age in years: rounded to one decimal place below ten
// years, whole above.
func years(d time.Duration) float64 {
	y := float64(d) / float64(year)
	if y >= tenYears {
		return math.Floor(y)
	}

	return math.Round(y*tenYears) / tenYears
}
