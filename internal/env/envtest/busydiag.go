package envtest

// TEMPORARY: what holds a disk image that hdiutil cannot detach, for the
// measuring job of the pull request. Removed before it merges.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

var busyDisk = regexp.MustCompile(`disk\d+`)

// BusyDiag records a failed hdiutil detach: who holds the disk, what
// Disk Arbitration said, and, when settle is set, how long the disk
// stays busy (detaching it by force until it goes).
func BusyDiag(t testing.TB, what string, out []byte, err error, settle bool) {
	t.Helper()

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 16 {
		return
	}

	var b strings.Builder

	sh := func(title, cmd string) {
		o, _ := exec.Command("/bin/sh", "-c", cmd).CombinedOutput()
		fmt.Fprintf(&b, "--- %s\n%s\n", title, o)
	}

	fmt.Fprintf(&b, "BUSYDIAG %s %s: %s: %v: %s\n", time.Now().Format(time.RFC3339Nano), t.Name(), what, err,
		strings.TrimSpace(string(out)))

	disk := busyDisk.FindString(string(out))
	if disk != "" {
		sh("mounts of "+disk, "/sbin/mount | grep -E '/dev/"+disk+"(s[0-9]+)? '")
		sh("lsof of "+disk, "sudo -n /usr/sbin/lsof -n -P +c 0 2>/dev/null | grep -E '/dev/r?"+disk+"(s[0-9]+)?$'")
		sh("hdiutil info", "/usr/bin/hdiutil info | grep -B2 -A6 '/dev/"+disk+"' | head -40")

		// Who holds the volume, when it is still mounted: every file open
		// on that filesystem, of any process, and those of this one.
		out, _ := exec.Command("/bin/sh", "-c", "/sbin/mount | grep -E '^/dev/"+disk+"(s[0-9]+)? on ' | sed -E 's/^[^ ]+ on (.*) \\([^)]*\\)$/\\1/'").Output()
		for _, at := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if at == "" {
				continue
			}

			sh("lsof of the volume at "+at, "sudo -n /usr/sbin/lsof -n -P +c 0 +f -- '"+at+"' 2>&1 | head -40")
			fmt.Fprintf(&b, "--- descriptors of this test process on it: %v\n", heldOn(at))
		}
	}

	sh("processes", "ps -axo pid,ppid,etime,%cpu,command | grep -Ei 'fsck|mdworker|mds|fseventsd|diskimages|apfs|hdiutil|diskarb|DiskImages' | grep -v grep")
	sh("log", `/usr/bin/log show --last 20s --style compact --predicate 'process == "diskarbitrationd" OR process == "diskimagesiod" OR process == "hdiutil" OR process == "diskimagescontroller" OR eventMessage CONTAINS[c] "dissent"' 2>&1 | grep -iE 'dissent|unmount|eject|claim|busy' | tail -60`)

	if settle && disk != "" {
		start := time.Now()

		for {
			o, e := exec.Command("/usr/bin/hdiutil", "detach", "-force", "/dev/"+disk).CombinedOutput()
			if e == nil {
				fmt.Fprintf(&b, "--- detached by force after %v\n", time.Since(start))

				break
			}

			if time.Since(start) > 60*time.Second {
				fmt.Fprintf(&b, "--- still not detached after %v: %v: %s\n", time.Since(start), e, o)

				break
			}

			time.Sleep(100 * time.Millisecond)
		}
	}

	t.Log(b.String())

	if path := os.Getenv("BUSYDIAG_FILE"); path != "" {
		f, ferr := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if ferr == nil {
			_, _ = f.WriteString(b.String() + "\n")
			_ = f.Close()
		}
	}
}

// noteWait records how long a detach waited for the disk (TEMPORARY).
func noteWait(t testing.TB, start time.Time, first, last error) {
	line := fmt.Sprintf("WAITDIAG %s: first detach failed (%v); %v later, last error: %v\n", t.Name(), first,
		time.Since(start), last)
	t.Log(line)

	if path := os.Getenv("BUSYDIAG_FILE"); path != "" {
		f, ferr := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if ferr == nil {
			_, _ = f.WriteString(line)
			_ = f.Close()
		}
	}
}
