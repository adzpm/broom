package safedelete

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// mountPoints lists where filesystems are mounted now, from
// /proc/self/mountinfo. An error yields what could be read: the walk
// of checkInside still notices a mount point by its device.
func mountPoints() []string {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}

	defer func() { _ = f.Close() }()

	var out []string

	lines := bufio.NewScanner(f)
	for lines.Scan() {
		const mountField = 4

		fields := strings.Fields(lines.Text())
		if len(fields) > mountField {
			out = append(out, unescape(fields[mountField]))
		}
	}

	return out
}

// unescape decodes the octal escapes of mountinfo (\040 for a space).
func unescape(s string) string {
	var b strings.Builder

	for i := 0; i < len(s); i++ {
		const escape = 4

		if s[i] == '\\' && i+escape <= len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+escape], 8, 8); err == nil {
				b.WriteByte(byte(v))

				i += escape - 1

				continue
			}
		}

		b.WriteByte(s[i])
	}

	return b.String()
}
