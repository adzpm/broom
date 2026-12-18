package designer

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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

// browserTests are the files of test/browser that go test runs: the
// clean-up of Chrome (cdp.test.js, raced on purpose) and the designer
// used by hand (use-*.test.js). Each file starts a Chrome of its own and
// runs in a node process of its own, all at the same time: they share
// nothing (use.js says why).
var browserTests = []string{
	"cdp.test.js", "use-add.test.js", "use-paste.test.js", "use-edit.test.js", "use-move.test.js",
}

// TestThePageByHand opens the designer in a headless Chrome from file://
// and uses it with the mouse and the keys only (test/browser/use-*.test.js):
// adding a block to a component, copy and paste with ⌘ and with Ctrl,
// the menus, wrapping, the layers, a component of one's own. A test that
// calls the page's functions passed while the owner broke these in a
// minute; these go through the events a person makes. On CI, where node
// and Chrome are installed, they must run. test/browser/cdp.test.js runs
// with them: the clean-up of Chrome after them, raced on purpose.
func TestThePageByHand(t *testing.T) {
	node, err := exec.LookPath("node")
	browser := chrome()

	if err != nil || browser == "" {
		if os.Getenv("CI") != "" {
			require.Fail(t, "node and Chrome are needed to use the designer by hand", "node: %v, Chrome: %q", err, browser)
		}

		t.Skip("node or Chrome is not installed: the designer is not used by hand")
	}

	parallel(t)

	// A test that hangs fails with what it printed, before the job's
	// own time runs out.
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()

	args := make([]string, 0, 3+len(browserTests))
	args = append(args, "--test", "--test-timeout=420000", "--test-concurrency="+strconv.Itoa(len(browserTests)))

	for _, f := range browserTests {
		args = append(args, filepath.Join("test", "browser", f))
	}

	cmd := exec.CommandContext(ctx, node, args...)

	cmd.Env = append(os.Environ(), "CHROME="+browser)

	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
}

// TestTheBrowserTestsAreAllRun fails when a file of tests in test/browser
// is not one go test runs.
func TestTheBrowserTestsAreAllRun(t *testing.T) {
	found, err := filepath.Glob(filepath.Join("test", "browser", "*.test.js"))
	require.NoError(t, err)

	names := make([]string, 0, len(found))
	for _, f := range found {
		names = append(names, filepath.Base(f))
	}

	assert.ElementsMatch(t, browserTests, names)
}
