package safedelete

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReview47FenceHoles(t *testing.T) {
	const rel = "internal/modules/diskusage/tools.go"

	header := `package diskusage

import (
	"context"
	"os/exec"
)

const (
	diskutilPath   = "/usr/sbin/diskutil"
	osascriptPath  = "/usr/bin/osascript"
	capacityScript = "1"
)

`

	for name, body := range map[string]string{
		"the free argument is a second script (osascript takes -e<script> there)": `func bad(ctx context.Context) {
			_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript,
				"-eApplication('Finder').emptyTrash()")
		}`,
		"a local variable shadows capacityScript": `func bad(ctx context.Context, s, mount string) {
			capacityScript := s
			_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript, mount)
		}`,
		"a parameter named capacityScript": `func bad(ctx context.Context, capacityScript, mount string) {
			_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript, mount)
		}`,
	} {
		path := filepath.Join(t.TempDir(), "tools.go")
		require.NoError(t, os.WriteFile(path, []byte(header+body+"\n"), 0o600))
		assert.NotEmpty(t, violations(t, path, rel), "%s passes the check", name)
	}
}
