package updates

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVersionsCompareLikeAnUpdaterDoes(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.0", "1.0", 0},
		{"1.10", "1.9", 1},
		{"1.2.3.4", "1.2.3.10", -1}, // four parts
		{"1.2.3.4", "1.2.3", 1},
		{"1.0", "1.0.0", 0}, // trailing zeros are the same version
		{"1.0.0.0", "1", 0},
		{"1.0.1", "1.0", 1},
		{"2.0-beta", "2.0", -1}, // a suffix before a release
		{"2.0-beta", "2.0-rc1", -1},
		{"2.0b2", "2.0b10", -1},
		{"1.0a1", "1.0b1", -1},
		{"1.0preview1", "1.0rc1", -1}, // the stages of a prerelease have an order
		{"1.0dev", "1.0alpha", -1},
		{"1.0beta", "1.0preview", -1},
		{"1.0rc2", "1.0", -1},
		{"1.0b1", "1.0.1", -1},
		{"3.1 RC1", "3.1", -1},
		{"3.1.0-rc.2", "3.1.0-RC.2", 0},
		{"20261209.153206", "20261210.1", -1}, // build numbers of a date
		{"4521", "4530", -1},                  // build numbers
		{"0010", "9", 1},                      // leading zeros do not count
		{"99999999999999999999999", "99999999999999999999998", 1},
		{"99999999999999999999999", "5", 1},
	} {
		assert.Equal(t, c.want, sign(compareVersions(c.a, c.b)), "%q against %q", c.a, c.b)
		assert.Equal(t, -c.want, sign(compareVersions(c.b, c.a)), "%q against %q", c.b, c.a)
	}
}

// A build number is never put against a marketing version: Sparkle's
// sparkle:version goes with CFBundleVersion, the short version with the
// short one. Mixing them would report an update from 2.3.1 to 4530.
func TestABuildNumberIsComparedWithABuildNumber(t *testing.T) {
	items := []appcastItem{{Version: "4530", Short: "2.3.2"}}

	v := judge(items, "4521", "2.3.1", machine{})
	assert.True(t, v.newer)
	assert.Equal(t, "2.3.2", v.best.shown())

	// The same feed against a copy that is the newest: no update, though
	// "4530" is larger than "2.3.2" as a version would be.
	v = judge(items, "4530", "2.3.2", machine{})
	assert.False(t, v.newer)

	// A feed that numbers by marketing version, against an application
	// whose CFBundleVersion is a build number: what Sparkle compares
	// (sparkle:version with CFBundleVersion) says no update, and so does
	// broom, rather than putting 2.3.2 against 2.3.1.
	v = judge([]appcastItem{{Version: "2.3.2"}}, "4521", "2.3.1", machine{})
	assert.False(t, v.newer)

	// Without sparkle:version, the short versions are compared.
	v = judge([]appcastItem{{Short: "2.3.2"}}, "4521", "2.3.1", machine{})
	assert.True(t, v.newer)
}

func TestWhatCannotBeComparedIsNotComparable(t *testing.T) {
	assert.False(t, numbered("latest"))
	assert.False(t, numbered(""))
	assert.False(t, numbered("beta"))
	assert.True(t, numbered("1"))
	assert.True(t, numbered("v2"))

	v := judge([]appcastItem{{Version: "latest"}}, "12", "1.2", machine{})
	assert.False(t, v.compared)
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	default:
		return 0
	}
}

// A feed in which some items lack sparkle:version is compared by it all
// the same: a build number such as 4210 never outranks a short version
// such as 4.3, nor the other way round.
func TestAMixedFeedIsComparedLikeWithLike(t *testing.T) {
	items := []appcastItem{{Short: "4.3"}, {Version: "4210", Short: "4.2.1"}}

	v := judge(items, "4200", "4.2", machine{})
	require.NotNil(t, v.best)
	assert.Equal(t, "4.2.1", v.best.shown())
	assert.True(t, v.newer)
}
