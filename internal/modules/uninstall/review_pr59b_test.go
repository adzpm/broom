package uninstall

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adzpm/broom/internal/env/envtest"
)

// From the second review of #59: Homebrew's API writes the directives of
// an uninstall stanza as one object ({"launchctl":…,"quit":…,
// "pkgutil":…}), and directives reads its keys in map order, so the
// list of what --force also does changes from one scan to the next.
// It should come in one order (Homebrew's ORDERED_DIRECTIVES, say).
func TestWhatForceAlsoDoesComesInOneOrder(t *testing.T) {
	e := envtest.New(t)
	writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(
		`[{"uninstall":[{"launchctl":"com.example.viewer.helper","quit":"com.example.viewer",` +
			`"pkgutil":"com.example.viewer.pkg","login_item":"Viewer","delete":"/Library/Viewer"}]},` +
			`{"app":["Viewer.app"]}]`)})

	first, _ := orphanNote(t, scan(t, e, &fake{}))

	for range 20 {
		note, _ := orphanNote(t, scan(t, e, &fake{}))
		assert.Equal(t, first, note)
	}
}
