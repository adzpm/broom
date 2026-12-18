package envtest

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// protectedRoot carries the root of the environment from a test to
// the child process Protected starts.
const protectedRoot = "BROOM_TEST_PROTECTED_ROOT"

// ProtectedRoot reports whether this is the child process Protected
// started, and the root of the environment the test built before.
func ProtectedRoot() (string, bool) {
	root := os.Getenv(protectedRoot)

	return root, root != ""
}

// Protected runs the calling test again, in a child process in which
// macOS refuses to read the folders given, and everything in them,
// with EPERM ("Operation not permitted"): what its privacy protection
// answers a terminal without Full Disk Access. The child finds root,
// the directory the test built, through ProtectedRoot, and does the
// part of the test that runs under the protection; the folders stay
// readable to the test itself, which removes them afterwards. The
// test fails with what the child printed when the child fails.
func Protected(t *testing.T, root string, folders ...string) {
	t.Helper()

	// Every macOS has it: a run that cannot refuse is a failure, not a
	// skip nobody sees.
	sandbox, err := exec.LookPath("sandbox-exec")
	if err != nil {
		t.Fatalf("sandbox-exec, which refuses a folder as macOS privacy protection does: %v", err)
	}

	var profile strings.Builder

	profile.WriteString("(version 1)(allow default)")

	for _, dir := range folders {
		profile.WriteString("(deny file-read-data (subpath " + strconv.Quote(dir) + "))")
	}

	cmd := exec.CommandContext(t.Context(), sandbox, "-p", profile.String(), os.Args[0],
		"-test.run=^"+t.Name()+"$", "-test.v", "-test.count=1")

	cmd.Env = append(os.Environ(), protectedRoot+"="+root)

	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()) {
		t.Fatalf("under privacy protection: %v\n%s", err, out)
	}
}
