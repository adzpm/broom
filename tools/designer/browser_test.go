package designer

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// chrome finds Chrome as test/browser/cdp.js does: $CHROME, else where
// macOS and Linux install it.
func chrome() string {
	candidates := []string{os.Getenv("CHROME")}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
	}

	candidates = append(candidates,
		"/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser")

	for _, c := range candidates {
		if c == "" {
			continue
		}

		if _, err := os.Stat(c); err == nil {
			return c
		}
	}

	return ""
}

// TestThePageByHand opens the designer in a headless Chrome from file://
// and uses it with the mouse and the keys only (test/browser/use.test.js):
// adding a block to a component, copy and paste with ⌘ and with Ctrl,
// the menus, wrapping, the layers, a component of one's own. A test that
// calls the page's functions passed while the owner broke these in a
// minute; these go through the events a person makes. On CI, where node
// and Chrome are installed, they must run. test/browser/cdp.test.js runs
// first: the clean-up of Chrome after them, raced on purpose.
func TestThePageByHand(t *testing.T) {
	node, err := exec.LookPath("node")
	browser := chrome()

	if err != nil || browser == "" {
		if os.Getenv("CI") != "" {
			require.Fail(t, "node and Chrome are needed to use the designer by hand", "node: %v, Chrome: %q", err, browser)
		}

		t.Skip("node or Chrome is not installed: the designer is not used by hand")
	}

	// A test that hangs fails with what it printed, before the job's
	// own time runs out.
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, node, "--test", "--test-timeout=420000", "--test-concurrency=1",
		filepath.Join("test", "browser", "cdp.test.js"), filepath.Join("test", "browser", "use.test.js"))

	cmd.Env = append(os.Environ(), "CHROME="+browser)

	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
}
