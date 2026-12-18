package junk

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// A cache that holds a file locked in Finder cannot go whole: nothing
// unlinks a locked file, and broom does not unlock what the user
// locked. An entry of ~/.cache, which goes to the Trash, moves with a
// locked file inside, and does not move when it is locked itself.
func TestLockedEntriesInTheScan(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Caches/com.example.locked/blob": 4096,
		"Library/Caches/com.example.locked/keep": 4096,
		".cache/inside/blob":                     4096,
		".cache/inside/keep":                     4096,
		".cache/itself/blob":                     4096,
	})

	for _, rel := range []string{"Library/Caches/com.example.locked/keep", ".cache/inside/keep", ".cache/itself"} {
		path := e.HomePath(rel)
		require.NoError(t, unix.Chflags(path, unix.UF_IMMUTABLE))
		t.Cleanup(func() { _ = unix.Chflags(path, 0) })
	}

	findings := run(t, e, config.Config{})

	cache := find(t, findings, "user-caches", "com.example.locked")
	assert.Equal(t, core.AccessLocked, cache.Access)
	assert.Equal(t, noteLocked, cache.Note)
	assert.False(t, cache.Preselected())
	assert.True(t, cache.Selectable())

	access := map[string]core.Access{}
	for _, f := range ofRule(findings, "dot-cache") {
		access[f.Label()] = f.Access
	}

	require.Contains(t, access, "inside")
	require.Contains(t, access, "itself")
	assert.Equal(t, core.AccessFull, access["inside"], "a locked file inside goes along to the Trash")
	assert.Equal(t, core.AccessLocked, access["itself"])
}
