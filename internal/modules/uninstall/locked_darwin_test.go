package uninstall

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// An application that is locked in Finder (Get Info, Locked) does not
// move, and no administrator is needed to change that: the list and
// the screen of the application say what it is, and nothing of it is
// offered until the box is unticked.
func TestAnApplicationLockedInFinderSaysSo(t *testing.T) {
	e := envtest.New(t)

	path := editor(t, e)
	leave(t, e, "Caches/com.example.editor")

	require.NoError(t, unix.Chflags(path, unix.UF_IMMUTABLE))
	t.Cleanup(func() { _ = unix.Chflags(path, 0) })

	r := scan(t, e, &fake{})

	bundle := r.find("Editor.app")
	assert.Equal(t, editorID, bundle.RuleID, "it does not need administrator rights")
	assert.Equal(t, "locked in Finder", bundle.Stays)
	assert.Contains(t, bundle.Note, "It is locked in Finder (Get Info, Locked). Untick that first, then scan again.")
	require.Error(t, r.verdict("Editor.app"))

	cache := r.find("Caches/com.example.editor")
	assert.Equal(t, "the application stays", cache.Stays)
	require.Error(t, r.verdict("Caches/com.example.editor"))

	assert.Empty(t, r.labels(adminID))
	assert.Empty(t, r.covers(editorID))

	// The engine agrees on its own, with the same reason.
	forced := safedelete.Item{Rule: r.rules[editorID], Finding: bundle}
	forced.Rule.Roots = append(forced.Rule.Roots,
		core.Root{Path: e.SysPath("Applications"), Entries: []string{"Editor.app"}})
	require.ErrorIs(t, r.engine.Plan([]safedelete.Item{forced})[0].Err, safedelete.ErrNotMovable)

	d := drive(t, e, &fake{})
	d.goTo("Editor")
	assert.Regexp(t, `Editor +4\.2 .* LOCKED IN FINDER`, d.view())

	d.keys("enter")
	view := d.view()
	assert.Regexp(t, `Editor\s+LOCKED IN FINDER`, view)
	assert.Regexp(t, ` · +Editor\.app +STAYS`, view)
	assert.Contains(t, view, "SELECTED 0 OF 2")

	// Unlocked, it is an application like any other.
	require.NoError(t, unix.Chflags(path, 0))
	assert.ElementsMatch(t, []string{"Editor.app", "Caches/com.example.editor"}, scan(t, e, &fake{}).covers(editorID))
}

// A leftover locked in Finder, a file by itself, does not move to the
// Trash: its row says so and cannot be ticked, instead of being ticked
// and refused at the confirmation.
func TestALockedLeftoverFile(t *testing.T) {
	e := envtest.New(t)

	editor(t, e)
	leave(t, e, "Preferences/com.example.editor.plist")

	plist := e.HomePath("Library", "Preferences", "com.example.editor.plist")
	require.NoError(t, unix.Chflags(plist, unix.UF_IMMUTABLE))
	t.Cleanup(func() { _ = unix.Chflags(plist, 0) })

	r := scan(t, e, &fake{})

	leftover := r.find("Preferences/com.example.editor.plist")
	assert.Equal(t, core.AccessLocked, leftover.Access)

	n := leaf(&leftover, item{path: leftover.Path, state: stateGoes, ruleID: leftover.RuleID})
	assert.True(t, n.Disabled)
	assert.Equal(t, "locked", n.Badge)
}
