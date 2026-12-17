package updates

import (
	"cmp"
	"strconv"
	"strings"
	"unicode"
)

// A version is compared the way Sparkle's standard comparator compares
// them, which is also how most of what an application calls a version
// reads: numbers by value, part by part ("1.10" is newer than "1.9"),
// and a word for what comes before a release ("1.0b2", "2.0-beta",
// "3.1 RC1") older than the release itself. Two things differ from
// Sparkle on purpose: trailing zeros are equal ("1.0" is "1.0.0"),
// because a report of an update from one to the other would be false;
// and the common words of a prerelease have an order (alpha before
// beta before rc), where Sparkle compares them as text.

// part is a piece of a version: a number, or a word.
type part struct {
	word string
	num  uint64
	// big is set for a number too long for num: it is then compared
	// as digits.
	big    string
	isWord bool
}

// maxParts bounds how much of a version is looked at.
const maxParts = 32

// parts splits a version into numbers and words. Everything else
// (points, dashes, spaces, plus signs, brackets) separates them.
func parts(v string) []part {
	var (
		out []part
		cur strings.Builder
		num bool
	)

	flush := func() {
		if cur.Len() == 0 {
			return
		}

		s := cur.String()
		cur.Reset()

		if !num {
			out = append(out, part{word: strings.ToLower(s), isWord: true})

			return
		}

		trimmed := strings.TrimLeft(s, "0")
		if n, err := strconv.ParseUint(cmp.Or(trimmed, "0"), 10, 64); err == nil {
			out = append(out, part{num: n})
		} else {
			out = append(out, part{big: trimmed})
		}
	}

	for _, r := range v {
		if len(out) >= maxParts {
			break
		}

		switch {
		case r >= '0' && r <= '9':
			if !num {
				flush()
			}

			num = true

			cur.WriteRune(r)
		case unicode.IsLetter(r):
			if num {
				flush()
			}

			num = false

			cur.WriteRune(r)
		default:
			flush()
		}
	}

	flush()

	return out
}

// numbered reports whether a version can be compared at all: it has
// a number in it. "latest" and an empty string cannot.
func numbered(v string) bool {
	for _, p := range parts(v) {
		if !p.isWord {
			return true
		}
	}

	return false
}

// prerelease ranks the words that mark a version before a release.
var prerelease = map[string]int{
	"dev": rankDev, "nightly": rankDev, "snapshot": rankDev, "canary": rankDev,
	"alpha": rankAlpha, "a": rankAlpha,
	"beta": rankBeta, "b": rankBeta,
	"pre": rankPreview, "preview": rankPreview,
	"rc": rankCandidate, "c": rankCandidate,
}

// The stages before a release, earliest first.
const (
	rankDev = iota + 1
	rankAlpha
	rankBeta
	rankPreview
	rankCandidate
)

// compareVersions orders two versions: negative when a is older than
// b, zero when they are the same version, positive when a is newer.
func compareVersions(a, b string) int {
	pa, pb := parts(a), parts(b)
	n := min(len(pa), len(pb))

	for i := range n {
		if c := compareParts(pa[i], pb[i]); c != 0 {
			return c
		}
	}

	switch {
	case len(pa) > n:
		return rest(pa[n:])
	case len(pb) > n:
		return -rest(pb[n:])
	default:
		return 0
	}
}

// rest is how a version that goes on compares with one that ended:
// a word there makes it a prerelease of the shorter one ("1.0b1" is
// older than "1.0"); a number other than zero makes it newer ("1.0.1"
// is newer than "1.0"); zeros change nothing.
func rest(more []part) int {
	for _, p := range more {
		if p.isWord {
			return -1
		}

		if p.num != 0 || p.big != "" {
			return 1
		}
	}

	return 0
}

func compareParts(a, b part) int {
	switch {
	case a.isWord && b.isWord:
		ra, rb := prerelease[a.word], prerelease[b.word]
		if ra != 0 && rb != 0 {
			return cmp.Compare(ra, rb)
		}

		return strings.Compare(a.word, b.word)
	case a.isWord:
		// A word where the other has a number: "1.0b1" against "1.0.1".
		return -1
	case b.isWord:
		return 1
	default:
		return compareNumbers(a, b)
	}
}

func compareNumbers(a, b part) int {
	switch {
	case a.big == "" && b.big == "":
		return cmp.Compare(a.num, b.num)
	case a.big == "":
		return -1
	case b.big == "":
		return 1
	default:
		return cmp.Or(cmp.Compare(len(a.big), len(b.big)), strings.Compare(a.big, b.big))
	}
}
