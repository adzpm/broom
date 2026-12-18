package core

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFormatBytes(t *testing.T) {
	tests := map[int64]string{
		0:                         "0 B",
		999:                       "999 B",
		1000:                      "1.0 kB",
		1500:                      "1.5 kB",
		9_949:                     "9.9 kB",
		10_000:                    "10 kB",
		999_499:                   "999 kB",
		1_000_000:                 "1.0 MB",
		82_000_000:                "82 MB",
		1_250_000_000:             "1.2 GB",
		40_000_000_000:            "40 GB",
		2_000_000_000_000:         "2.0 TB",
		3_000_000_000_000_000:     "3.0 PB",
		4_000_000_000_000_000_000: "4 EB",
	}

	for n, want := range tests {
		assert.Equal(t, want, FormatBytes(n), "%d", n)
	}
}

func TestPlural(t *testing.T) {
	assert.Equal(t, "0 items", Plural(0, "item"))
	assert.Equal(t, "1 item", Plural(1, "item"))
	assert.Equal(t, "2 rules", Plural(2, "rule"))
}

func TestFindingLabel(t *testing.T) {
	assert.Equal(t, "com.example", Finding{Path: "/Users/x/Library/Caches/com.example"}.Label())
	assert.Equal(t, "Default/History", Finding{Path: "/a/b", Name: "Default/History"}.Label())
	assert.Equal(t, "plain", Finding{Path: "plain"}.Label())
}

func TestPreselection(t *testing.T) {
	safe := Finding{Risk: RiskSafe}

	assert.True(t, safe.Preselected())
	assert.True(t, safe.Selectable())

	caution := Finding{Risk: RiskCaution}
	assert.False(t, caution.Preselected())
	assert.True(t, caution.Selectable(), "the user may still choose it")

	running := Finding{Risk: RiskSafe, RunningApp: "Safari"}
	assert.False(t, running.Preselected())
	assert.True(t, running.Selectable())

	// What could not be read stays, so it cannot go whole: the user
	// may choose it, and broom does not choose it for them.
	partial := Finding{Risk: RiskSafe, Access: AccessPartial}
	assert.False(t, partial.Preselected())
	assert.True(t, partial.Selectable())

	blocked := Finding{Risk: RiskSafe, Access: AccessNone}
	assert.False(t, blocked.Preselected())
	assert.False(t, blocked.Selectable())
}

func TestStamp(t *testing.T) {
	assert.True(t, Stamp{}.IsZero())
	assert.False(t, Stamp{Ino: 1}.IsZero())
	assert.False(t, Stamp{Type: fs.ModeDir}.IsZero())
}

func TestRootDeclares(t *testing.T) {
	anything := Root{Path: "/r"}
	assert.True(t, anything.Declares("a"))
	assert.True(t, anything.Declares("a/b/c"))

	narrow := Root{Path: "/r", Entries: []string{"*", "*/History", "AndroidStudio*/caches", "* DeviceSupport/*"}}

	for rel, want := range map[string]bool{
		"anything":                     true,
		"Default/History":              true,
		"Default/Login Data":           false,
		"Default/History/deeper":       false,
		"AndroidStudio2026.2/caches":   true,
		"AndroidStudio2026.2/caches/x": false,
		"Chrome/caches":                false,
		"iOS DeviceSupport/17.0":       true,
		"UserData/keep":                false,
	} {
		assert.Equal(t, want, narrow.Declares(rel), rel)
	}

	exact := Root{Path: "/r", Entries: []string{"_cacache"}}
	assert.True(t, exact.Declares("_cacache"))
	assert.False(t, exact.Declares("anything-else"))
	assert.False(t, exact.Declares("_cacache/content"))

	broken := Root{Path: "/r", Entries: []string{"[unclosed"}}
	assert.False(t, broken.Declares("[unclosed"), "a pattern that cannot be parsed matches nothing")
}
