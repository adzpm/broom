package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/i18n"
)

// speakFor sets a language for one test, and puts English back.
func speakFor(t *testing.T, tag string) {
	t.Helper()

	require.NoError(t, i18n.Set(tag))
	SetLanguage(tag)
	t.Cleanup(func() {
		_ = i18n.Set(i18n.Source)
		SetLanguage(i18n.Source)
	})
}

// Every text of the flow in a language whose words are longer than
// English (the pseudo-language that lengthens them, and Russian) or
// wider (the pseudo-language that writes full-width letters, as wide as
// Chinese, Japanese and Korean): every line still fills the screen
// exactly, at every size.
func TestTheFlowKeepsItsShapeInEveryLanguage(t *testing.T) {
	sizes := []struct{ width, height int }{{80, 20}, {50, 8}, {120, 36}, {79, 19}}
	states := map[string]func(x *flowFixture){
		"review":  func(x *flowFixture) { x.scanned() },
		"filter":  func(x *flowFixture) { x.scanned().keys("/", "x") },
		"confirm": func(x *flowFixture) { x.scanned().keys("a", "c") },
		"summary": func(x *flowFixture) {
			x.scanned()
			x.flow.Update(cleanDoneMsg{})
		},
	}

	for _, tag := range []string{"ru", i18n.Pseudo, i18n.PseudoWide} {
		speakFor(t, tag)

		for state, prepare := range states {
			for _, size := range sizes {
				x := foreignFlow(t, "System junk", "Application caches", "com.example.app")
				prepare(x)

				lines := strings.Split(x.flow.View(size.width, size.height), "\n")
				require.Len(t, lines, size.height, "%s %s at %dx%d", tag, state, size.width, size.height)

				for _, line := range lines {
					require.Equal(t, size.width, lipgloss.Width(line),
						"%s %s at %dx%d: %q", tag, state, size.width, size.height, line)
				}
			}
		}
	}
}
