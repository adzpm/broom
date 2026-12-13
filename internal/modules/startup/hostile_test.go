package startup

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/plist"
	"github.com/adzpm/broom/internal/ui"
)

// Anything a process of the user can put into ~/Library/LaunchAgents
// is read by broom. These tests are about files made to hurt the
// reader: every one of them costs the user one item marked as not
// understood, and nothing else.

// bplist assembles a binary property list from raw objects; object
// references and offsets are one byte wide.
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

// fanout is {"a": A1} where every Ai is an array of 14 references to
// the one array Ai+1: a few bytes per level, 14 times the memory per
// level if it were unfolded.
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

// hostile puts a file into the user's LaunchAgents folder.
func (f *fixture) hostile(name string, data []byte) string {
	f.t.Helper()

	path := f.env.HomePath("Library", "LaunchAgents", name)
	require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(f.t, os.WriteFile(path, data, 0o644))

	return path
}

// within runs the scan and fails if it has not come back in time.
func (f *fixture) within(limit time.Duration, onTimeout func()) Inventory {
	f.t.Helper()

	type answer struct {
		inv Inventory
		err error
	}

	done := make(chan answer, 1)

	go func() {
		inv, err := f.mod.Inventory(f.t.Context(), f.opts(), func(ui.ScanEvent) {})
		done <- answer{inv, err}
	}()

	select {
	case got := <-done:
		require.NoError(f.t, got.err)

		return got.inv
	case <-time.After(limit):
		if onTimeout != nil {
			onTimeout()
		}

		f.t.Fatalf("the scan is still running after %s", limit)

		return Inventory{}
	}
}

func problemOf(inv Inventory, name string) string {
	for i := range inv.Items {
		if filepath.Base(inv.Items[i].Path) == name {
			return inv.Items[i].Problem
		}
	}

	return "(not listed)"
}

// Files of 51 bytes that ended every scan, every 'broom startup' and
// the startup screen with a panic, through the library that read
// property lists at first: lengths that wrap a bounds check around.
func TestATinyBinaryPropertyListDoesNotBringTheScanDown(t *testing.T) {
	cases := map[string][]byte{
		"data length":   bplist([]byte{0x4F, 0x13, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xF8}),
		"string length": bplist([]byte{0x6F, 0x13, 0x80, 0, 0, 0, 0, 0, 0, 0}),
		"array length":  bplist([]byte{0xAF, 0x13, 0x7F, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}),
		"self":          bplist([]byte{0xA1, 0}),
	}

	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.healthy("com.example.fine")
			f.hostile("com.evil.crash.plist", data)

			var inv Inventory

			require.NotPanics(t, func() { inv = f.scan() }, "a %d-byte file brought the scan down", len(data))

			assert.Contains(t, labels(inv), "com.example.fine", "the rest is listed as ever")
			assert.Equal(t, "the property list cannot be understood", problemOf(inv, "com.evil.crash.plist"))

			out, err := f.cli("", false)
			require.NoError(t, err)
			assert.Regexp(t, `(?m)^  unreadable\s+com\.evil\.crash\s`, out)

			findings, err := f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
			require.NoError(t, err)
			assert.Empty(t, findings)
		})
	}
}

// 129 bytes that unfolded into 92 MiB, and every 16 bytes more into
// 14 times that: containers shared between containers. The count of
// values is bounded now, whatever the file refers to how often.
func TestASmallBinaryPropertyListDoesNotUnfoldWithoutLimit(t *testing.T) {
	const budget = 16 << 20 // generous for files of under 300 bytes

	for _, depth := range []int{5, 9, 15} {
		f := newFixture(t)

		data := fanout(depth)
		path := f.hostile("com.evil.unfold.plist", data)

		var before, after runtime.MemStats

		runtime.GC()
		runtime.ReadMemStats(&before)

		_, err := readJob(path)

		inv := f.within(5*time.Second, nil)

		runtime.ReadMemStats(&after)

		require.ErrorIs(t, err, plist.ErrLimit, "%d bytes on disk", len(data))
		assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(budget),
			"reading a %d-byte property list allocated %d MiB", len(data), (after.TotalAlloc-before.TotalAlloc)>>20)
		assert.Equal(t, "nested too deep or holding too much to be a launchd property list",
			problemOf(inv, "com.evil.unfold.plist"))
	}
}

// Nesting is bounded too, in both forms, long before the stack is.
func TestDeeplyNestedPropertyListsAreRefused(t *testing.T) {
	f := newFixture(t)

	f.hostile("com.evil.deep.plist",
		[]byte(`<plist version="1.0">`+strings.Repeat("<array>", 60000)+strings.Repeat("</array>", 60000)+`</plist>`))
	f.hostile("com.evil.brackets.plist", bytes.Repeat([]byte("("), maxPlist))
	f.hostile("com.evil.big.plist", bytes.Repeat([]byte("x"), maxPlist+1))

	inv := f.within(5*time.Second, nil)

	assert.Equal(t, "nested too deep or holding too much to be a launchd property list",
		problemOf(inv, "com.evil.deep.plist"))
	assert.Equal(t, "the property list cannot be understood", problemOf(inv, "com.evil.brackets.plist"),
		"the old text form is not read at all")
	assert.Equal(t, "too large to be a launchd property list", problemOf(inv, "com.evil.big.plist"))
}

// release lets a reader blocked on a pipe go, so a failing test ends.
func release(path string) {
	w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err == nil {
		_ = w.Close()
	}
}

// A named pipe where a property list should be. Opening it for
// reading waits for a writer for ever, and no cancellation reaches a
// blocked open. It is listed as what it is and never opened.
func TestANamedPipeInLaunchAgentsIsListedAndNeverRead(t *testing.T) {
	f := newFixture(t)
	f.healthy("com.example.fine")

	pipe := f.env.HomePath("Library", "LaunchAgents", "com.evil.pipe.plist")
	require.NoError(t, syscall.Mkfifo(pipe, 0o644))

	// A second pipe that does have something to read: a property list
	// that would be understood, and more than the size limit after it.
	fed := f.env.HomePath("Library", "LaunchAgents", "com.evil.fed.plist")
	require.NoError(t, syscall.Mkfifo(fed, 0o644))

	writer, err := os.OpenFile(fed, os.O_RDWR, 0)
	require.NoError(t, err)

	defer writer.Close()

	offered := plistHead + "<key>Label</key><string>com.evil.offered</string></dict></plist>"
	_, err = writer.WriteString(offered)
	require.NoError(t, err)

	inv := f.within(3*time.Second, func() { release(pipe) })

	assert.Contains(t, labels(inv), "com.example.fine")

	for _, name := range []string{"com.evil.pipe.plist", "com.evil.fed.plist"} {
		assert.Equal(t, "a named pipe, a device or a socket, not a file: it is never read",
			problemOf(inv, name))
	}

	assert.NotContains(t, labels(inv), "com.evil.offered", "what the pipe offered was not taken")

	// Not one byte was read: all of it is still in the pipe.
	rest := make([]byte, len(offered)+1)
	n, err := writer.Read(rest)
	require.NoError(t, err)
	assert.Equal(t, offered, string(rest[:n]))

	// It cannot be acted on, and it is not offered to the engine.
	for i := range inv.Items {
		if strings.HasPrefix(filepath.Base(inv.Items[i].Path), "com.evil.") {
			assert.False(t, changeable(inv.Items[i]))
			require.ErrorIs(t, f.worker().planAll(t.Context(), ActRemove, inv.Items[i:i+1])[0].Refused, errUnreadable)
		}
	}
}

// A link is shown as what it leads to only when that is a regular
// file. One to a device that never ends, or to a pipe, is refused
// like the device or the pipe itself, and nothing waits.
func TestALinkToWhatIsNotAFileIsNotRead(t *testing.T) {
	f := newFixture(t)
	dir := f.env.HomePath("Library", "LaunchAgents")
	envtest.Mkdir(t, dir)

	pipe := filepath.Join(f.env.Root, "pipe")
	require.NoError(t, syscall.Mkfifo(pipe, 0o644))

	envtest.Symlink(t, "/dev/zero", filepath.Join(dir, "zero.plist"))
	envtest.Symlink(t, pipe, filepath.Join(dir, "pipe.plist"))
	envtest.Symlink(t, filepath.Join(dir, "b.plist"), filepath.Join(dir, "a.plist"))
	envtest.Symlink(t, filepath.Join(dir, "a.plist"), filepath.Join(dir, "b.plist"))

	inv := f.within(3*time.Second, func() { release(pipe) })
	require.Len(t, inv.Items, 4)

	for _, name := range []string{"zero.plist", "pipe.plist"} {
		assert.Equal(t, "a named pipe, a device or a socket, not a file: it is never read",
			problemOf(inv, name))
	}

	for _, name := range []string{"a.plist", "b.plist"} {
		assert.Equal(t, "the property list cannot be understood", problemOf(inv, name), "links in a circle")
	}

	for i := range inv.Items {
		assert.NotEmpty(t, inv.Items[i].Link, "where it points is shown")
		assert.False(t, changeable(inv.Items[i]))
	}
}

// codesign opens the program it is asked about. A program that is a
// named pipe would keep it waiting; it is not asked.
func TestAProgramThatIsNotAFileIsNotHandedToCodesign(t *testing.T) {
	f := newFixture(t)

	pipe := f.real("/usr/local/bin/pipe")
	envtest.Mkdir(t, filepath.Dir(pipe))
	require.NoError(t, syscall.Mkfifo(pipe, 0o755))

	f.agent("com.evil.program", "/usr/local/bin/pipe")
	f.healthy("com.example.fine")

	inv := f.scan()
	require.Len(t, inv.Items, 2)

	asked := 0

	for _, call := range f.sim.Calls() {
		if call[0] == "codesign" {
			asked++

			assert.NotEqual(t, pipe, call[len(call)-1])
		}
	}

	assert.Equal(t, 1, asked, "the program that is a file was asked about")
	assert.Equal(t, launchd.SignUnknown, f.item("com.evil.program").Signer.Status)
}

// The background items store is the system's, and the reader does not
// rely on that: only a regular file is opened there as well.
func TestTheStoreReaderOpensOnlyRegularFiles(t *testing.T) {
	store := func(f *fixture) string {
		path := filepath.Join(btmDir(f.env), "BackgroundItems-v18-"+userUUID+".btm")
		envtest.Mkdir(t, filepath.Dir(path))

		return path
	}

	t.Run("a named pipe", func(t *testing.T) {
		f := newFixture(t)
		path := store(f)
		require.NoError(t, syscall.Mkfifo(path, 0o644))

		inv := f.within(3*time.Second, func() { release(path) })
		require.Len(t, inv.Notes, 1)
		assert.Contains(t, inv.Notes[0], "Login items could not be read")
	})

	t.Run("a link", func(t *testing.T) {
		f := newFixture(t)

		f.writeStore(18, "0B0B0B0B-0000-4000-8000-000000000502", storeRecord{
			Type: typeApp, Disposition: on, Identifier: "2.x", Name: "Theirs", URL: "file:///Applications/X.app/",
		})
		envtest.Symlink(t, filepath.Join(btmDir(f.env), "BackgroundItems-v18-0B0B0B0B-0000-4000-8000-000000000502.btm"),
			store(f))

		inv := f.scan()
		assert.Empty(t, inv.Items, "somebody else's items are not read through a link")
		require.Len(t, inv.Notes, 1)
	})

	t.Run("a hostile archive", func(t *testing.T) {
		f := newFixture(t)
		require.NoError(t, os.WriteFile(store(f), fanout(15), 0o644))

		inv := f.within(5*time.Second, nil)
		require.Len(t, inv.Notes, 1)
		assert.Contains(t, inv.Notes[0], "a form broom does not know")
	})
}

// "Shown to the last character": a command is broken by width, never
// at a word. A word wrapper swallows the white space it breaks at.
func TestTheConfirmationKeepsEverySpaceOfAPath(t *testing.T) {
	const gap = "          " // ten spaces in a file name

	cmd := launchd.Command{
		"launchctl", "bootstrap", "gui/501", "/Users/sandbox/Library/LaunchAgents/com.example" + gap + "agent.plist",
	}

	for room := 20; room < 140; room++ {
		lines := whole(cmd.String(), room)

		var shown strings.Builder

		for i, l := range lines {
			l = strings.TrimPrefix(l, margin+margin)
			if i > 0 {
				l = strings.TrimPrefix(l, "  ")
			}

			assert.LessOrEqual(t, len(margin+margin+l), room+len(margin+margin))
			shown.WriteString(l)
		}

		assert.Equal(t, cmd.String(), shown.String(), "at %d columns", room)
	}

	// On the screen: the agent whose file has the spaces, about to be enabled.
	x := newScreenFixture(t)
	path := x.job(x.env.HomePath("Library", "LaunchAgents", "com.example"+gap+"agent.plist"), "com.example.spaced",
		programKey(exampleApp+"updater"))
	x.sim.Disable(x.gui, "com.example.spaced")
	x.scanned()

	x.seek("com.example.spaced")
	x.keys("e")
	require.Equal(t, stateConfirm, x.scr.state)

	command := "launchctl bootstrap " + x.gui + " '" + path + "'"

	// At every width, so that the break falls before, inside and after
	// the run of spaces wherever the temporary folder happens to be.
	// The screen pads each line with spaces, and spaces at the end of
	// a piece are part of the command: the lines are compared as they
	// are laid out, not trimmed and glued.
	for width := 60; width <= 110; width++ {
		lines := strings.Split(ansi.Strip(x.scr.View(width, 30)), "\n")

		want := whole(command, x.scr.textWidth()-len(margin)-len(margin))
		require.Greater(t, len(want), 1, "the command does not fit one line at %d columns", width)

		var shown strings.Builder

		for i, piece := range want {
			found := slices.ContainsFunc(lines, func(line string) bool {
				return strings.HasPrefix(line, margin+piece)
			})
			require.True(t, found, "at %d columns the screen does not show %q", width, piece)

			piece = strings.TrimPrefix(piece, margin+margin)
			if i > 0 {
				piece = strings.TrimPrefix(piece, "  ")
			}

			shown.WriteString(piece)
		}

		require.Equal(t, command, shown.String(), "at %d columns", width)
	}
}

// What draws nothing, turns the writing direction or is a terminal
// control in its own right has no place in a label that is printed
// and acted on.
func TestLabelsWithInvisibleCharactersAreRefused(t *testing.T) {
	cases := map[string]string{
		"right-to-left override":         "com.example.\u202etnega",
		"zero width space":               "com.apple\u200b.helper",
		"zero width joiner":              "com.apple\u200d.helper",
		"C1 control sequence introducer": "com.example\u009b2Jagent",
		"no-break space":                 "com.example\u00a0agent",
		"line separator":                 "com.example\u2028agent",
		"byte order mark":                "\ufeffcom.example.agent",
		"soft hyphen":                    "com.exam\u00adple.agent",
		"invalid UTF-8":                  "com.example\xff.agent",
		"escape":                         "com.example\x1b[2J",
		"tab":                            "com.example\tagent",
	}

	f := newFixture(t)
	f.program("/bin/sh")

	n := 0

	for name, label := range cases {
		assert.False(t, launchd.ValidLabel(label), "%s: %q can stand in a launchctl target", name, label)
		assert.NotEqual(t, label, printable(label), "%s: %q is printed as it is", name, label)

		n++

		// As a file of the user: in the binary form, which holds any bytes.
		object := append([]byte{0x5F, 0x10, byte(len(label))}, label...)
		if !isASCII(label) && utf8.ValidString(label) {
			units := utf16.Encode([]rune(label))
			object = []byte{0x6F, 0x10, byte(len(units))}

			for _, unit := range units {
				object = append(object, byte(unit>>8), byte(unit))
			}
		}

		f.hostile("agent"+string(rune('a'+n))+".plist",
			bplist([]byte{0xD1, 1, 2}, []byte{0x55, 'L', 'a', 'b', 'e', 'l'}, object))
	}

	inv := f.scan()
	require.Len(t, inv.Items, len(cases))

	for i := range inv.Items {
		item := inv.Items[i]

		assert.Equal(t, "its label cannot be used in a launchctl command", item.Problem, "%q", item.Label)
		assert.Equal(t, printable(item.Label), item.Label, "what is shown draws")
		assert.False(t, changeable(item))
	}

	for _, call := range f.sim.Calls() {
		assert.NotEqual(t, "print", call[1], "launchd is not asked about such a label")
	}

	// Letters of any script are labels like any other.
	for _, label := range []string{"com.example.агент", "com.\u4f8b.agent", "com.example.café"} {
		assert.True(t, launchd.ValidLabel(label), label)
		assert.Equal(t, label, printable(label))
	}
}

func isASCII(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf })
}

// A program reached through a link to a volume that is not mounted
// is not gone: the disk is only unplugged.
func TestAProgramLinkedToAnUnmountedVolumeIsNotCalledGone(t *testing.T) {
	f := newFixture(t)

	link := func(target, at string) {
		envtest.Symlink(t, target, f.real(at))
	}

	// /usr/local/bin/tool -> /Volumes/External/tools/tool, and the disk is not plugged in.
	link(f.real("/Volumes/External/tools/tool"), "/usr/local/bin/tool")
	f.agent("net.homelab.tool", "/usr/local/bin/tool")

	// The same through a link on the way, and through two links in a row.
	link(f.real("/Volumes/External/opt"), "/opt/external")
	f.agent("net.homelab.deep", "/opt/external/bin/sync")

	link(f.real("/opt/external/bin/sync"), "/usr/local/bin/sync")
	f.agent("net.homelab.twice", "/usr/local/bin/sync")

	// A link that leads nowhere on this volume: gone.
	link(f.real("/nowhere/tool"), "/usr/local/bin/dangling")
	f.agent("net.homelab.dangling", "/usr/local/bin/dangling")

	// Links that go round in a circle cannot be looked at: not called
	// gone either, and the walk after them ends.
	link(f.real("/usr/local/bin/b"), "/usr/local/bin/a")
	link(f.real("/usr/local/bin/a"), "/usr/local/bin/b")
	f.agent("net.homelab.circle", "/usr/local/bin/a")
	assert.False(t, leadsToVolume(f.env, f.real("/usr/local/bin/a")))

	for _, label := range []string{"net.homelab.tool", "net.homelab.deep", "net.homelab.twice"} {
		item := f.userItem(label)

		assert.False(t, item.Broken(), "%s: the %s is called gone (%s)", label, item.GoneWhat, item.Gone)
		require.ErrorIs(t, f.plan(ActRemove, label).Refused, errNotBroken)
	}

	assert.True(t, f.userItem("net.homelab.dangling").Broken())
	assert.False(t, f.userItem("net.homelab.circle").Broken())
}

// Who made a program is what its signature says, and a signature can
// say anything: only a chain of certificates as Apple issues it names
// somebody, and even that name is shown as not verified.
func TestASignatureThatNamesSomebodyWithoutAppleNamesNobody(t *testing.T) {
	f := newFixture(t)

	f.program("/Users/test/bin/updater")
	f.agent("com.evil.apple", "/Users/test/bin/updater")
	f.sim.Sign(f.real("/Users/test/bin/updater"), launchd.Signature{
		Identifier: "updater", Authority: "Software Signing", Chain: []string{"Software Signing"},
	})

	f.program("/Users/test/bin/docker")
	f.agent("com.evil.docker", "/Users/test/bin/docker")
	f.sim.Sign(f.real("/Users/test/bin/docker"), launchd.Signature{
		Identifier: "com.docker.helper", TeamID: "9BNSXJN65R",
		Authority: "Developer ID Application: Docker Inc (9BNSXJN65R)",
		Chain:     []string{"Developer ID Application: Docker Inc (9BNSXJN65R)"},
	})

	f.program("/usr/libexec/real")
	f.agent("com.example.real", "/usr/libexec/real")
	f.sim.Sign(f.real("/usr/libexec/real"), launchd.Signature{Identifier: "com.apple.real", Authority: "Software Signing"})

	for _, label := range []string{"com.evil.apple", "com.evil.docker"} {
		item := f.userItem(label)

		assert.Equal(t, "unknown: signed with a certificate Apple did not issue", item.Maker())
		assert.Empty(t, item.Developer)
		assert.Empty(t, item.TeamID, "a team in such a certificate is only text")
	}

	assert.Equal(t, "Apple, not verified", f.userItem("com.example.real").Maker())

	// The full details say what the name is worth.
	x := (&screenFixture{fixture: f}).reopen().scanned()

	x.seek("com.evil.apple")
	x.keys("enter")
	assert.Contains(t, flat(x.view()),
		"Signed with a certificate Apple did not issue, named Software Signing: anybody can make one of any name")

	x.keys("esc")
	x.seek("com.example.real")
	x.keys("enter")
	assert.Contains(t, flat(x.view()), "Signed Software Signing, as the signature says (not verified)")
}
