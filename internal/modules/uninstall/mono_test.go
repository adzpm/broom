package uninstall

import (
	"os"
	"testing"

	"github.com/adzpm/broom/internal/ui"
)

// The tests find the row of the cursor in text, where a band is not
// seen: they draw as for NO_COLOR, which puts a pointer on it.
func TestMain(m *testing.M) {
	ui.SetMonochrome(true)
	os.Exit(m.Run())
}
