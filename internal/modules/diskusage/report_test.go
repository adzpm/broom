package diskusage

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
)

func report(t *testing.T, e env.Env, path string, depth int, asJSON bool) string {
	t.Helper()

	var out bytes.Buffer

	err := Module{}.Report(context.Background(), module.ReportOptions{
		ScanOptions: moduleOptions(e), Path: path, Depth: depth, JSON: asJSON,
	}, &out)
	require.NoError(t, err)

	return out.String()
}

func decode(t *testing.T, text string) reportJSON {
	t.Helper()

	var r reportJSON
	require.NoError(t, json.Unmarshal([]byte(text), &r))

	return r
}

func TestReportJSONGoesToTheDepthAsked(t *testing.T) {
	e := homeFixture(t)

	shallow := decode(t, report(t, e, "", 0, true))
	assert.Equal(t, e.Home, shallow.Root, "the home folder by default")
	assert.Empty(t, shallow.Tree.Children)
	assert.Positive(t, shallow.Tree.Size)
	assert.Equal(t, "full", shallow.Tree.Access)
	assert.NotEmpty(t, shallow.SizeNote)
	require.NotNil(t, shallow.Volume)
	assert.Positive(t, shallow.Volume.Capacity)

	one := decode(t, report(t, e, "", 1, true))
	require.NotEmpty(t, one.Tree.Children)
	assert.Equal(t, "Movies", one.Tree.Children[0].Name, "largest first")
	assert.Equal(t, e.HomePath("Movies"), one.Tree.Children[0].Path)
	assert.Equal(t, "dir", one.Tree.Children[0].Type)

	for _, c := range one.Tree.Children {
		assert.Empty(t, c.Children, "one level only")
	}

	two := decode(t, report(t, e, "~/Library", 2, true))
	assert.Equal(t, e.HomePath("Library"), two.Root, "~ is the home folder")
	require.Equal(t, "Caches", two.Tree.Children[0].Name)
	require.Equal(t, "com.example", two.Tree.Children[0].Children[0].Name)
	assert.Empty(t, two.Tree.Children[0].Children[0].Children)
}

func TestReportMarksWhatItCouldNotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not stop root")
	}

	e := homeFixture(t)
	locked := e.HomePath("Locked")
	tree(t, locked, map[string]int{"x": 10})
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	r := decode(t, report(t, e, "", 1, true))
	assert.Equal(t, "partial", r.Tree.Access)

	var found bool

	for _, c := range r.Tree.Children {
		if c.Name == "Locked" {
			found = true

			assert.Equal(t, "none", c.Access, "unknown, not zero")
			assert.Contains(t, c.Note, "Full Disk Access")
		}
	}

	assert.True(t, found)

	text := report(t, e, "", 1, false)
	assert.Contains(t, text, "unknown  ")
	assert.Contains(t, text, "Locked/  [no access]")
	assert.Contains(t, text, "1 location could not be read")
}

func TestReportText(t *testing.T) {
	e := homeFixture(t)

	text := report(t, e, "", 2, false)
	lines := strings.Split(text, "\n")

	assert.True(t, strings.HasPrefix(lines[0], "~  ·  "), lines[0])
	assert.Contains(t, lines[0], "items  ·  measured in")
	assert.Contains(t, text, "Volume: ")
	assert.Contains(t, text, "Movies/\n")
	assert.Contains(t, text, "\n        "+strings.TrimSpace(""), "the second level is indented")
	assert.Regexp(t, `\n\s+\S+ \S+\s+\d+\.\d%\s{2}Library/\n\s{4}`, text)
}

func TestReportRefusesALink(t *testing.T) {
	e := homeFixture(t)
	require.NoError(t, os.Symlink(e.HomePath("Movies"), e.HomePath("movies-link")))

	err := Module{}.Report(context.Background(), module.ReportOptions{
		ScanOptions: moduleOptions(e), Path: e.HomePath("movies-link"),
	}, &bytes.Buffer{})
	require.ErrorIs(t, err, ErrNotAFolder)
}

// A report whose measure fails calls off its question about the volume
// and waits for it: no program of it outlives the report.
func TestAReportThatFailsWaitsForItsQuestionAboutTheVolume(t *testing.T) {
	e := homeFixture(t)
	require.NoError(t, os.Symlink(e.HomePath("Movies"), e.HomePath("movies-link")))

	var calledOff, returned atomic.Bool

	before := Inspect
	Inspect = func(ctx context.Context, _ env.Env, _ Volume) Space {
		select {
		case <-ctx.Done():
			calledOff.Store(true)
		case <-time.After(5 * time.Second):
		}

		returned.Store(true)

		return Space{}
	}

	t.Cleanup(func() { Inspect = before })

	err := Module{}.Report(t.Context(), module.ReportOptions{
		ScanOptions: moduleOptions(e), Path: e.HomePath("movies-link"),
	}, &bytes.Buffer{})
	require.ErrorIs(t, err, ErrNotAFolder)
	require.True(t, calledOff.Load(), "the question was called off")
	require.True(t, returned.Load(), "and waited for")
}
