package config

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSwitchesForRulesThatComeAndGoAreNotMistakes(t *testing.T) {
	cfg := Config{Rules: map[string]bool{
		"trash":                    false,
		"uninstall-com-gone-app":   false,
		"uninstall-com-here-app":   false,
		"uninstall-another-gone":   true,
		"user-cachez":              false,
		"uninstallation-typo-rule": false,
	}}

	known := []string{"trash", "user-caches", "uninstall-com-here-app", "uninstall-orphans"}

	absent := cfg.AbsentRules(known, []string{"uninstall-", ""})
	assert.Equal(t, []string{"uninstall-another-gone", "uninstall-com-gone-app"}, absent,
		"sorted; a known rule is not absent, and an empty prefix excuses nothing")

	// Together with the known rules they pass; what is left is a mistake.
	err := cfg.Validate(slices.Concat(known, absent))
	require.ErrorIs(t, err, ErrUnknownRule)
	assert.Contains(t, err.Error(), "uninstallation-typo-rule, user-cachez")
	assert.NotContains(t, err.Error(), "uninstall-com-gone-app")

	assert.Empty(t, cfg.AbsentRules(known, nil), "without a module that writes rules nothing is excused")
	assert.Empty(t, Config{}.AbsentRules(known, []string{"uninstall-"}))
}
