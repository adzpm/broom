package uninstall

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// What the folders of launch agents hold is whatever anything running
// as the user put there, and an application's Info.plist is whatever
// its author wrote. These tests leave there what a file nobody
// vouches for can be.

// bplist builds a binary property list from raw objects; the first is
// the root. Offsets and references are one byte wide.
func bplist(objects ...[]byte) []byte {
	var b bytes.Buffer

	b.WriteString("bplist00")

	offsets := make([]byte, 0, len(objects))

	for _, o := range objects {
		offsets = append(offsets, byte(b.Len()))
		b.Write(o)
	}

	table := uint64(b.Len())
	b.Write(offsets)

	const trailerSize = 32

	trailer := make([]byte, trailerSize)
	trailer[6], trailer[7] = 1, 1 // offset size, object reference size
	binary.BigEndian.PutUint64(trailer[8:], uint64(len(objects)))
	binary.BigEndian.PutUint64(trailer[24:], table)
	b.Write(trailer)

	return b.Bytes()
}

// fanout is a dictionary whose one value is an array of 14 references
// to an array of 14 references, and so on: a few hundred bytes that
// stand for 14 to the power of depth values.
func fanout(depth int) []byte {
	const width = 14

	objects := [][]byte{{0xD1, 1, 2}, {0x51, 'a'}}

	for i := range depth {
		arr := make([]byte, 0, 1+width)
		arr = append(arr, 0xA0|byte(width))

		for range width {
			arr = append(arr, byte(3+i))
		}

		objects = append(objects, arr)
	}

	return bplist(append(objects, []byte{0xA0})...)
}

// within runs the survey and the whole scan of a fixture and fails
// when they are still running after the limit; onTimeout lets what
// they wait on go, so that the test binary can end.
func within(t *testing.T, e env.Env, limit time.Duration, onTimeout func()) result {
	t.Helper()

	done := make(chan error, 1)

	go func() {
		m := &Module{facts: func(env.Env) facts { return &fake{} }}
		_ = m.Rules(e)

		_, _, err := m.ScanRules(context.Background(), module.ScanOptions{Env: e}, func(ui.ScanEvent) {})
		done <- err
	}()

	select {
	case err := <-done:
		require.NoError(t, err)

		// It ends: the same scan again, for what it found.
		return scan(t, e, &fake{})
	case <-time.After(limit):
		if onTimeout != nil {
			onTimeout()
		}

		t.Fatalf("the scan is still running after %s", limit)

		return result{}
	}
}

// A named pipe where a launch agent's property list should be.
// Opening it for reading waits for a writer for ever: every command
// of broom stood still on one, the uninstaller being asked for its
// rules whatever the command.
func TestANamedPipeAmongTheLaunchAgentsIsNeverOpened(t *testing.T) {
	e := envtest.New(t)
	editor(t, e)

	const idle = "LaunchAgents/com.example.editor.idle.plist"

	writeAgent(t, e.HomePath("Library", idle), "agent.idle", "/usr/local/bin/idle")

	pipe := e.HomePath("Library", "LaunchAgents", "com.example.editor.pipe.plist")
	require.NoError(t, syscall.Mkfifo(pipe, 0o644))

	// A second pipe with something to read: a property list that
	// would be understood.
	fed := e.HomePath("Library", "LaunchAgents", "com.example.editor.fed.plist")
	require.NoError(t, syscall.Mkfifo(fed, 0o644))

	writer, err := os.OpenFile(fed, os.O_RDWR, 0)
	require.NoError(t, err)

	defer func() { _ = writer.Close() }()

	_, err = writer.WriteString(`<plist version="1.0"><dict><key>Label</key><string>agent.offered</string></dict></plist>`)
	require.NoError(t, err)

	r := within(t, e, 3*time.Second, func() {
		w, openErr := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if openErr == nil {
			_ = w.Close()
		}
	})

	require.NoError(t, r.verdict(idle), "the agent next to the pipes is read as ever")

	_, ok := readAgent(pipe)
	assert.False(t, ok)

	_, ok = readAgent(fed)
	assert.False(t, ok, "what the pipe offered is not taken")
}

// Files of 51 bytes that ended the scan, and with it every command of
// broom, with a panic inside the library that read property lists
// here at first: lengths that wrap a bounds check around.
func TestATinyBinaryPropertyListDoesNotBringTheScanDown(t *testing.T) {
	cases := map[string][]byte{
		"data length":   bplist([]byte{0x4F, 0x13, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xF8}),
		"string length": bplist([]byte{0x6F, 0x13, 0x80, 0, 0, 0, 0, 0, 0, 0}),
		"array length":  bplist([]byte{0xAF, 0x13, 0x7F, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}),
		"self":          bplist([]byte{0xA1, 0}),
	}

	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			editor(t, e)

			const (
				idle  = "LaunchAgents/com.example.editor.idle.plist"
				crash = "LaunchAgents/com.example.editor.crash.plist"
			)

			writeAgent(t, e.HomePath("Library", idle), "agent.idle", "/usr/local/bin/idle")
			require.NoError(t, os.WriteFile(e.HomePath("Library", crash), data, 0o644))

			// The same bytes as the Info.plist of an application.
			broken := e.SysPath("Applications", "Broken.app", "Contents", "Info.plist")
			envtest.Mkdir(t, filepath.Dir(broken))
			require.NoError(t, os.WriteFile(broken, data, 0o644))

			var r result

			require.NotPanics(t, func() { r = scan(t, e, &fake{}) }, "a %d-byte file brought the scan down", len(data))

			require.NoError(t, r.verdict(idle), "the agent next to it is read as ever")
			assert.True(t, r.has(crash), "the file is still a leftover of the application it is named after")
			assert.True(t, r.has("Broken.app"), "the application is listed, without what its Info.plist would say")
		})
	}
}

// Under 300 bytes that the library unfolded into gigabytes:
// containers shared between containers. The count of values read is
// bounded, whatever the file refers to how often.
func TestASmallBinaryPropertyListDoesNotUnfoldWithoutLimit(t *testing.T) {
	e := envtest.New(t)
	editor(t, e)

	const idle = "LaunchAgents/com.example.editor.idle.plist"

	writeAgent(t, e.HomePath("Library", idle), "agent.idle", "/usr/local/bin/idle")

	// 14 to the power of 3 is some thousands of values, to the power
	// of 5 half a million, of 15 more than there is memory for.
	const readable = 3

	for _, depth := range []int{readable, 5, 9, 15} {
		path := e.HomePath("Library", "LaunchAgents", "com.example.editor.unfold.plist")
		require.NoError(t, os.WriteFile(path, fanout(depth), 0o644))

		_, ok := readAgent(path)
		assert.Equal(t, depth == readable, ok, "depth %d: read within the limit, refused beyond it", depth)
	}

	r := within(t, e, 10*time.Second, nil)
	require.NoError(t, r.verdict(idle))
}

// An agent says what it starts in a list launchd reads text from.
// Anything else in the list ends it: the program is the first entry
// or nothing.
func TestAnAgentIsReadAsFarAsItIsText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.plist")

	write := func(body string) {
		require.NoError(t, os.WriteFile(path, []byte(`<plist version="1.0"><dict>`+body+`</dict></plist>`), 0o644))
	}

	write(`<key>Label</key><string>agent.one</string>` +
		`<key>ProgramArguments</key><array><string>/bin/one</string><integer>7</integer><string>x</string></array>`)

	a, ok := readAgent(path)
	require.True(t, ok)
	assert.Equal(t, agent{Label: "agent.one", Arguments: []string{"/bin/one"}}, a)
	assert.Equal(t, "/bin/one", a.program())

	write(`<key>Label</key><integer>7</integer><key>ProgramArguments</key><array><integer>7</integer></array>`)

	a, ok = readAgent(path)
	require.True(t, ok)
	assert.Equal(t, agent{}, a)
	assert.Empty(t, a.program())

	write(`<key>Program</key><string>/bin/two</string><key>ProgramArguments</key><string>/bin/three</string>`)

	a, ok = readAgent(path)
	require.True(t, ok)
	assert.Equal(t, "/bin/two", a.program())
}
