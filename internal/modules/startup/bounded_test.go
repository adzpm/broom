package startup

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/ui"
)

// The second round of the independent review: what a file within
// every limit of the reader can still make broom do.

// allocated runs fn and returns the bytes it allocated.
func allocated(fn func()) uint64 {
	var before, after runtime.MemStats

	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)

	return after.TotalAlloc - before.TotalAlloc
}

// wideBinary assembles a binary property list with four-byte offsets
// and one-byte references.
func wideBinary(objects ...[]byte) []byte {
	var b bytes.Buffer

	b.WriteString("bplist00")

	offsets := make([]uint32, 0, len(objects))

	for _, o := range objects {
		offsets = append(offsets, uint32(b.Len()))
		b.Write(o)
	}

	table := uint64(b.Len())

	for _, off := range offsets {
		var o [4]byte

		binary.BigEndian.PutUint32(o[:], off)
		b.Write(o[:])
	}

	trailer := make([]byte, 32)
	trailer[6], trailer[7] = 4, 1
	binary.BigEndian.PutUint64(trailer[8:], uint64(len(objects)))
	binary.BigEndian.PutUint64(trailer[24:], table)
	b.Write(trailer)

	return b.Bytes()
}

// counted is the marker of an object with a four-byte count.
func counted(kind byte, n int) []byte {
	obj := []byte{kind<<4 | 0xF, 0x12, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(obj[2:], uint32(n))

	return obj
}

// echo is {"Label": "com.evil.echo", "ProgramArguments": [the one
// string of length bytes, refs times], and the same string under two
// more keys}: the binary form stores a text once and refers to it as
// often as it likes.
func echo(length, refs int) []byte {
	args := counted(0xA, refs)
	args = append(args, bytes.Repeat([]byte{5}, refs)...)

	return wideBinary(
		[]byte{0xD4, 1, 3, 6, 7, 2, 4, 5, 5},
		append([]byte{0x55}, "Label"...),
		append([]byte{0x5D}, "com.evil.echo"...),
		append(counted(0x5, len("ProgramArguments")), "ProgramArguments"...),
		args,
		append(counted(0x5, length), bytes.Repeat([]byte("A"), length)...),
		append([]byte{0x57}, "Program"...),
		append(counted(0x5, len("WorkingDirectory")), "WorkingDirectory"...),
	)
}

// One string of a megabyte and ten thousand references to it are a
// file within every limit of the reader. Written out once per
// reference it was about 10 GiB of details text that the inventory
// kept. Now what is kept and shown of a property list is bounded as a
// whole, and a text that stands again is a reference to the first.
func TestASharedStringIsNotWrittenOutPerReference(t *testing.T) {
	for name, size := range map[string][2]int{
		"32 KiB, 2000 references":               {32 << 10, 2000},
		"at the limits: 1 MiB, 9900 references": {1<<20 - 12000, 9900},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)

			data := echo(size[0], size[1])
			require.LessOrEqual(t, len(data), maxPlist)

			path := f.hostile("com.evil.echo.plist", data)

			var (
				job Job
				err error
			)

			began := time.Now()
			cost := allocated(func() { job, err = readJob(path) })

			require.NoError(t, err, "the file is within every limit of the reader")
			require.Equal(t, "com.evil.echo", job.Label)

			text := 0
			for _, line := range job.Raw {
				text += len(line)
			}

			const bound = maxRawLines * (maxRawKey + maxRawValue + 64)

			assert.LessOrEqual(t, len(job.Raw), maxRawLines+1)
			assert.Less(t, text, bound, "the details text of a %d KiB file is %d KiB", len(data)>>10, text>>10)
			assert.Less(t, cost, uint64(8*len(data)+(4<<20)), "reading it allocated %d MiB", cost>>20)
			assert.Less(t, time.Since(began), 5*time.Second)

			// The long text stands once, cut, and then as a reference.
			raw := strings.Join(job.Raw, "\n")
			assert.Equal(t, 1, strings.Count(raw, strings.Repeat("A", maxRawValue)))
			assert.Contains(t, raw, "bytes in all)")
			assert.Contains(t, raw, "(the same ")
			assert.Contains(t, raw, "more lines, not shown")

			// What is kept of the job is bounded too.
			assert.LessOrEqual(t, len(job.Arguments), maxArguments)
			assert.LessOrEqual(t, len(job.CommandLine()), maxCommandLine+64)

			for _, arg := range job.Arguments {
				assert.LessOrEqual(t, len(arg), maxArgument+64)
			}

			// And so is everything made of it: the scan, both outputs
			// of the command line, the screen.
			var out string

			cost = allocated(func() {
				out, err = f.cli("", false, "--json")
				require.NoError(t, err)

				_, err = f.cli("", false)
				require.NoError(t, err)

				x := (&screenFixture{fixture: f}).reopen().scanned()
				x.seek("com.evil.echo")
				x.keys("enter")
				assert.Contains(t, x.view(), "com.evil.echo")
			})

			assert.Less(t, len(out), 1<<20, "the JSON output is %d KiB", len(out)>>10)
			// Three scans, each reading the file for the list and for the
			// census of labels: a small multiple of the file, not of the
			// references in it (about 10 GiB of text at first).
			assert.Less(t, cost, uint64(32*len(data)+(16<<20)), "listing it three ways allocated %d MiB", cost>>20)

			var parsed listJSON

			require.NoError(t, json.Unmarshal([]byte(out), &parsed))
			require.Len(t, parsed.Items, 1)

			// A program named by a megabyte is not a path: it is neither
			// looked for nor handed to codesign.
			for _, call := range f.sim.Calls() {
				assert.NotEqual(t, "codesign", call[0])
			}

			assert.False(t, f.item("com.evil.echo").Broken())
		})
	}
}

// Everything else a file says is cut the same way before it is kept.
func TestWhatAFileSaysIsCutBeforeItIsKept(t *testing.T) {
	f := newFixture(t)

	long := strings.Repeat("x", 5000)

	f.job(f.env.HomePath("Library", "LaunchAgents", "long.plist"), "com.example.long",
		programKey("/bin/"+long)+
			"<key>AssociatedBundleIdentifiers</key><array>"+strings.Repeat("<string>"+long+"</string>", 40)+"</array>"+
			"<key>LimitLoadToSessionType</key><string>"+long+"</string>"+
			"<key>"+long+"</key><string>"+long+"</string>")

	// A label longer than any label: not one that is put into a command.
	f.job(f.env.HomePath("Library", "LaunchAgents", "label.plist"), "com.example."+long, programKey("/bin/sh"))

	item := f.item("com.example.long")
	assert.LessOrEqual(t, len(item.Job.Associated), maxNames)
	assert.Less(t, len(item.Job.Associated[0]), maxName+64)
	assert.Less(t, len(item.Job.Sessions[0]), maxName+64)
	assert.False(t, item.Broken(), "a name too long for a path is not looked for")

	for _, line := range item.Job.Raw {
		assert.Less(t, len(line), maxRawKey+maxRawValue+64)
	}

	inv := f.scan()

	for i := range inv.Items {
		if filepath.Base(inv.Items[i].Path) == "label.plist" {
			assert.Equal(t, "its label cannot be used in a launchctl command", inv.Items[i].Problem)
			assert.Less(t, len(inv.Items[i].Label), maxName+64)
		}
	}

	// The store of background items is cut the same way.
	f.writeStore(18, userUUID, storeRecord{
		Type: typeApp, Disposition: on, Identifier: "2." + long, Name: long, Developer: long,
		URL: "file:///Applications/" + long + ".app/",
	})

	for _, got := range f.scan().Items {
		assert.Less(t, len(got.Label), maxStoreText+64)
		assert.Less(t, len(got.Developer), maxStoreText+64)
	}
}

// "The same file" is not "the same inode". A hard link in the user's
// folder to the property list of another service is another name of
// that file: by the inode alone the label would have no rival and the
// loaded service would "come from this file", and disable and bootout
// would reach the agent of all users through the user's entry.
func TestAHardLinkIsNotTheUsersOwnFile(t *testing.T) {
	f := newFixture(t)

	const label = "com.vendor.helper"

	f.program("/Library/Vendor/helper")
	global := f.job(f.env.SysPath("Library", "LaunchAgents", label+".plist"), label, programKey("/Library/Vendor/helper"))
	f.sim.Load(f.gui, label, launchd.SimService{PID: 77, Path: global})

	mine := f.env.HomePath("Library", "LaunchAgents", "mine.plist")
	envtest.Mkdir(t, filepath.Dir(mine))
	require.NoError(t, os.Link(global, mine))

	item := f.userItem(label)
	assert.Equal(t, uint64(2), item.Names)
	assert.True(t, item.HardLinked())
	assert.True(t, item.Clash(), "the label belongs to the other name of the file")
	assert.Equal(t, []string{global}, item.Rivals)
	assert.Equal(t, global, item.Foreign)
	assert.False(t, item.State.Loaded)

	// Refused twice over: a file with another name is not the user's
	// own, and the label has a rival. The first reason is the one said.
	f.leftAlone(item, errHardLinked)

	assert.True(t, f.sim.IsLoaded(f.target(label)), "the agent of all users keeps running")
	assert.False(t, f.sim.IsDisabled(f.target(label)))

	// The agent of all users is shown as what it is.
	for _, other := range f.scan().Items {
		if other.Kind == KindGlobalAgent {
			assert.Equal(t, wordRunning, other.Standing().Word)
		}
	}
}

// A file with a second name somewhere broom does not look: nothing
// names a rival, and still it is not treated as the user's own.
func TestAFileWithASecondNameIsLeftAlone(t *testing.T) {
	f := newFixture(t)

	f.program(exampleApp + "agent")
	path := f.agent("com.example.agent", exampleApp+"agent")
	f.load("com.example.agent", launchd.SimService{PID: 5})

	other := filepath.Join(f.env.Root, "opt", "elsewhere", "agent.plist")
	envtest.Mkdir(t, filepath.Dir(other))
	require.NoError(t, os.Link(path, other))

	item := f.userItem("com.example.agent")
	assert.True(t, item.HardLinked())
	assert.False(t, item.Clash())
	assert.Equal(t, wordHardLink, item.Standing().Word)
	assert.False(t, changeable(item))
	assert.True(t, item.State.Loaded, "what launchd loaded under this name is shown")

	for _, action := range []Action{ActDisable, ActEnable, ActRemove} {
		p := f.worker().planAll(t.Context(), action, []Item{item})[0]
		require.ErrorIs(t, p.Refused, errHardLinked, action.Verb())
		assert.Empty(t, p.Steps)
	}

	// A broken one is not offered to the generic clean either.
	broken := f.agent("org.gone.linked", "/Applications/Gone.app/Contents/MacOS/x")
	require.NoError(t, os.Link(broken, filepath.Join(filepath.Dir(other), "gone.plist")))

	findings, err := f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)

	// The second name appears after the scan: the plan sees it.
	solo := f.healthy("com.example.solo")
	scanned := f.userItem("com.example.solo")
	require.False(t, scanned.HardLinked())

	p := f.worker().planAll(t.Context(), ActDisable, []Item{scanned})[0]
	require.NoError(t, p.Refused)

	require.NoError(t, os.Link(solo, filepath.Join(filepath.Dir(other), "solo.plist")))

	require.ErrorIs(t, f.worker().planAll(t.Context(), ActDisable, []Item{scanned})[0].Refused, errHardLinked)

	results, err := f.worker().execute(t.Context(), []Plan{p}, nil)
	require.NoError(t, err)
	require.ErrorIs(t, results[0].Err, errNotAsConfirmed)
	require.ErrorIs(t, results[0].Err, errHardLinked)

	assert.Empty(t, changes(f.sim))

	// On screen and on the command line the reason is said.
	x := (&screenFixture{fixture: f}).reopen().scanned()
	x.seek("com.example.agent")
	assert.Contains(t, flat(x.view()), "! The file has 2 names (hard links): it may be another service's property list")

	out, err := f.cli("", false)
	require.NoError(t, err)
	assert.Regexp(t, `(?m)^  hard link\s+com\.example\.agent\s`, out)
	assert.Contains(t, out, "the file has 2 names (hard links): it may be another service's; left alone")
}

// The same file reached by another spelling is still the same file:
// through a link on the way, and by its one name.
func TestOneNameOfOneFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "real", "agent.plist")

	envtest.Mkdir(t, filepath.Dir(file))
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(dir, "real"), filepath.Join(dir, "alias")))

	assert.True(t, sameFile(file, file))
	assert.True(t, sameFile(file, filepath.Join(dir, "real", ".", "agent.plist")))
	assert.True(t, sameFile(file, filepath.Join(dir, "alias", "agent.plist")), "a link on the way")

	link := filepath.Join(dir, "link.plist")
	require.NoError(t, os.Symlink(file, link))
	assert.True(t, sameFile(file, link), "a link to it leads to it")

	hard := filepath.Join(dir, "hard.plist")
	require.NoError(t, os.Link(file, hard))
	assert.False(t, sameFile(file, hard), "another name of the same inode is another name")

	assert.False(t, sameFile(file, filepath.Join(dir, "absent.plist")))
	assert.False(t, sameFile(filepath.Join(dir, "a"), filepath.Join(dir, "b")))
}

// A name in a signature is what the signature says. Three
// certificates anybody can make, named like Apple's, give the same
// output as a real chain: so wherever a name from a signature is
// shown, in the list, in the short details and in the JSON output,
// it is shown as not verified.
func TestANameFromASignatureIsShownAsNotVerifiedEverywhere(t *testing.T) {
	x := newScreenFixture(t)

	x.program("/Users/test/bin/helper")
	x.agent("net.lookalike.helper", "/Users/test/bin/helper")
	x.sim.Sign(x.real("/Users/test/bin/helper"), launchd.Signature{
		Identifier: "com.docker.helper", TeamID: "9BNSXJN65R",
		Authority: "Developer ID Application: Docker Inc (9BNSXJN65R)",
		Chain: []string{
			"Developer ID Application: Docker Inc (9BNSXJN65R)", "Developer ID Certification Authority", "Apple Root CA",
		},
	})

	item := x.userItem("net.lookalike.helper")
	assert.Equal(t, "Docker Inc (9BNSXJN65R), not verified", item.Maker())
	assert.True(t, item.Unverified)

	// The list of the command line: every row that names a developer
	// from a signature says so on the same row.
	out, err := x.cli("", false, "list")
	require.NoError(t, err)

	rows := 0

	for line := range strings.SplitSeq(out, "\n") {
		signed := strings.Contains(line, "Docker Inc") ||
			strings.Contains(line, "Example Inc (EXAMPLE123)") && !strings.Contains(line, " on ")
		if signed {
			rows++

			assert.Contains(t, line, "not verified", "%q", line)
		}
	}

	assert.GreaterOrEqual(t, rows, 2)

	// The JSON output.
	out, err = x.cli("", false, "--json")
	require.NoError(t, err)

	var parsed listJSON

	require.NoError(t, json.Unmarshal([]byte(out), &parsed))

	seen := 0

	for _, got := range parsed.Items {
		switch got.Label {
		case "net.lookalike.helper":
			seen++

			assert.Equal(t, "Docker Inc", got.Developer)
			assert.Equal(t, SourceSignature, got.DeveloperSource)
		case "Example":
			seen++

			assert.Equal(t, "Example Inc", got.Developer)
			assert.Equal(t, SourceStore, got.DeveloperSource, "what macOS recorded about a login item, not what broom verified")
		case "com.example.sync":
			seen++

			assert.Empty(t, got.DeveloperSource, "nobody is named")
			assert.Empty(t, got.Developer)
		}
	}

	assert.Equal(t, 3, seen, "all three kinds of item are in the list")

	// No field says a name was verified: broom verifies none.
	assert.NotContains(t, out, "verified")
	assert.Contains(t, out, `"developer_source": "macos_record"`)
	assert.Contains(t, out, `"developer_source": "code_signature"`)

	// The short details on screen, at the narrowest: the words are
	// never what a cut leaves out.
	x.scanned()
	x.seek("net.lookalike.helper")

	for _, width := range []int{50, 64, 80, 120, 200} {
		view := flat(ansi.Strip(x.scr.View(width, 30)))
		assert.Contains(t, view, "Docker Inc (9BNSXJN65R), not verified", "at %d columns", width)
	}
}

// A job that gives its label or its program twice is read by Apple's
// two readers in two ways. It is not shown as one of them: it is not
// understood, and both labels count when rivals are looked for.
func TestAJobThatGivesItsLabelTwiceIsNotGuessedAt(t *testing.T) {
	f := newFixture(t)
	f.program("/bin/sh")

	twice := f.job(f.env.HomePath("Library", "LaunchAgents", "twice.plist"), "com.example.first",
		programKey("/bin/sh")+"<key>Label</key><string>com.example.second</string>")

	f.job(f.env.HomePath("Library", "LaunchAgents", "program.plist"), "com.example.program",
		programKey("/bin/sh")+programKey("/bin/other"))

	// The same in the binary form, where the first value would count.
	f.hostile("binary.plist", bplist(
		[]byte{0xD2, 1, 1, 2, 3},
		[]byte{0x55, 'L', 'a', 'b', 'e', 'l'},
		[]byte{0x55, 'f', 'i', 'r', 's', 't'},
		[]byte{0x56, 's', 'e', 'c', 'o', 'n', 'd'},
	))

	// A key that decides nothing may stand twice, as in files Apple ships.
	f.job(f.env.HomePath("Library", "LaunchAgents", "com.example.fine.plist"), "com.example.fine",
		programKey("/bin/sh")+"<key>EnablePressuredExit</key><true/><key>EnablePressuredExit</key><true/>")

	inv := f.scan()

	for _, name := range []string{"twice.plist", "binary.plist"} {
		assert.Equal(t, "the property list gives its label or its program twice: Label, "+
			"and readers disagree about which one counts", problemOf(inv, name))
	}

	assert.Contains(t, problemOf(inv, "program.plist"), "twice: Program")
	assert.Empty(t, f.item("com.example.fine").Problem)

	for i := range inv.Items {
		if inv.Items[i].Problem != "" {
			assert.False(t, changeable(inv.Items[i]))
			require.ErrorIs(t, f.worker().planAll(t.Context(), ActDisable, inv.Items[i:i+1])[0].Refused, errUnreadable)
		}
	}

	// Whichever of the two launchd takes, an agent with that label has a rival.
	for _, label := range []string{"com.example.first", "com.example.second"} {
		f.healthy(label)

		item := f.userItem(label)
		assert.Equal(t, []string{twice}, item.Rivals, label)
		require.ErrorIs(t, f.plan(ActDisable, label).Refused, errLabelShared)
	}
}

// The form Apple ships a launch agent in on macOS 27: attributes
// without quotes. launchd loads it; its label belongs in the census.
func TestAPropertyListWithUnquotedAttributesIsRead(t *testing.T) {
	f := newFixture(t)

	apple := "<?xml version=1.0 encoding=UTF-8?>\n" +
		"<!DOCTYPE plist PUBLIC -//Apple//DTD PLIST 1.0//EN http://www.apple.com/DTDs/PropertyList-1.0.dtd>\n" +
		"<plist version=1.0>\n<dict>\n\t<key>Label</key>\n\t<string>com.apple.familycircled</string>\n" +
		"\t<key>StartInterval</key>\n\t<integer>010</integer>\n</dict>\n</plist>\n"

	path := f.env.SysPath("System", "Library", "LaunchAgents", "com.apple.familycircled.plist")
	envtest.Mkdir(t, filepath.Dir(path))
	require.NoError(t, os.WriteFile(path, []byte(apple), 0o644))

	job, err := readJob(path)
	require.NoError(t, err)
	assert.Equal(t, "com.apple.familycircled", job.Label)
	assert.Equal(t, 10, job.StartInterval, "010 is ten for Apple")

	// A file of the user with that label has Apple's as a rival.
	f.healthy("com.apple.familycircled")

	item := f.userItem("com.apple.familycircled")
	assert.Equal(t, []string{path}, item.Rivals)
}

// realVar turns on a check against the real Mac, read-only: every
// property list of the folders the census reads, decoded by broom and
// by plutil; the label must be the same.
//
//	BROOM_STARTUP_REAL=1 go test ./internal/modules/startup/ -run TestRealLabels -count=1 -v
const realVar = "BROOM_STARTUP_REAL"

func TestRealLabelsReadLikePlutil(t *testing.T) {
	if os.Getenv(realVar) == "" {
		t.Skipf("set %s=1 to read the property lists of this Mac (read-only)", realVar)
	}

	home, err := os.UserHomeDir()
	require.NoError(t, err)

	apps, _ := filepath.Glob("/Applications/*.app/Contents/Library/Launch*")

	folders := append([]string{
		filepath.Join(home, "Library", "LaunchAgents"), "/Library/LaunchAgents", "/Library/LaunchDaemons",
		"/System/Library/LaunchAgents", "/System/Library/LaunchDaemons",
	}, apps...)

	var files, unread, differ int

	for _, dir := range folders {
		paths, _ := propertyLists(dir)

		for _, path := range paths {
			files++

			want, plutilErr := exec.CommandContext(t.Context(),
				"/usr/bin/plutil", "-extract", "Label", "raw", "-o", "-", path).Output()

			got := ""
			if labels := readLabels(path); len(labels) > 0 {
				got = labels[0]
			}

			switch {
			case plutilErr != nil && got == "":
				// Neither reads a label: an empty or broken file.
			case got == "":
				unread++

				_, readErr := readJob(path)
				t.Errorf("not read by broom: %s (%v)", filepath.Base(path), readErr)
			case got != strings.TrimSuffix(string(want), "\n"):
				differ++

				t.Errorf("%s: broom %q, plutil %q", filepath.Base(path), got, want)
			}
		}
	}

	t.Logf("%d property lists, %d not read by broom, %d with another label", files, unread, differ)
}
