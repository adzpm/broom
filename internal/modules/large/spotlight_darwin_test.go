package large

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The real mdls answers for every file, also when one in the middle of
// a batch is gone (mdls stops there; each file is then asked about on
// its own). Files in a temporary directory have no record of opening.
func TestRealSpotlightAnswersForEveryFile(t *testing.T) {
	if _, err := os.Stat(mdlsPath); err != nil {
		t.Skip("no mdls here")
	}

	dir := t.TempDir()

	paths := make([]string, 0, 3)

	for _, name := range []string{"a.bin", "gone.bin", "b.bin"} {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, []byte("x"), 0o600))
		paths = append(paths, p)
	}

	require.NoError(t, os.Remove(paths[1]))

	records, ok := mdls(context.Background(), paths)
	assert.False(t, ok, "mdls does not answer past a missing file")
	assert.Nil(t, records)

	assert.Empty(t, spotlightRecords(context.Background(), paths))
}
