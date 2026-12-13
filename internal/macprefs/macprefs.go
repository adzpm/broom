// Package macprefs reads what the user chose in macOS that broom
// follows: the preferred languages, and whether motion is reduced. It
// only ever reads, through internal/plist, and a preference that
// cannot be read is simply not there.
package macprefs

import (
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
)

// limits bound reading a preferences file: they are small.
var limits = plist.Limits{Size: 1 << 20, Depth: 16, Nodes: 20_000} //nolint:mnd // a megabyte, shallow

// Languages are the languages of macOS, preferred first, as the
// AppleLanguages preference lists them: "ru-RU", "en-US".
func Languages(e env.Env) []string {
	dict, err := plist.ReadDict(e.HomePath("Library", "Preferences", ".GlobalPreferences.plist"), limits)
	if err != nil {
		return nil
	}

	list, _ := dict["AppleLanguages"].([]any)

	var out []string

	for _, v := range list {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}

	return out
}

// ReduceMotion reports whether "Reduce motion" is on in the
// accessibility settings of macOS.
func ReduceMotion(e env.Env) bool {
	dict, err := plist.ReadDict(e.HomePath("Library", "Preferences", "com.apple.universalaccess.plist"), limits)
	if err != nil {
		return false
	}

	on, _ := dict["reduceMotion"].(bool)

	return on
}
