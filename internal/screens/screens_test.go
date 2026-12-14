package screens

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The captures of the screens (docs/screens): without -update the test
// compares what the interface draws now with what is committed, for
// every language that has captures, and fails on any difference; with
// -update it writes what is drawn.
//
//	go test ./internal/screens                          compare
//	go test ./internal/screens -update                  write all
//	go test ./internal/screens -update -lang de         one language (a new one too)
//	go test ./internal/screens -update -lang de -full   ... with every screen, not the layout ones
//	go test ./internal/screens -screen settings         only screens with this in the name
//	go test ./internal/screens -ansi /tmp/ans           also colored copies, for the designer
//
// Every flag has a variable: BROOM_SCREENS_UPDATE=1, BROOM_SCREENS_LANG,
// BROOM_SCREENS_SCREEN, BROOM_SCREENS_ANSI, BROOM_SCREENS_FULL, for a
// command that runs the tests of every package (flags would be an error
// in those that do not know them).
var (
	flagUpdate = flag.Bool("update", false, "write the captures instead of comparing them")
	flagLang   = flag.String("lang", "", "languages to capture, separated by commas (default: those that have captures)")
	flagScreen = flag.String("screen", "", "only the screens that have this in their name")
	flagANSI   = flag.String("ansi", "", "also write each screen with its colors to this folder (.ans)")
	flagFull   = flag.Bool("full", false, "with -update, a language that has no captures yet gets every screen")
)

// childVar marks a run that was started by another run of this test,
// to capture some of the languages.
const childVar = "BROOM_SCREENS_CHILD"

type settings struct {
	update, full bool
	langs        []string
	screen, ansi string
}

func options() settings {
	env := func(name string, flagValue string) string {
		if flagValue != "" {
			return flagValue
		}

		return os.Getenv("BROOM_SCREENS_" + name)
	}

	s := settings{
		update: *flagUpdate || os.Getenv("BROOM_SCREENS_UPDATE") != "",
		full:   *flagFull || os.Getenv("BROOM_SCREENS_FULL") != "",
		screen: env("SCREEN", *flagScreen),
		ansi:   env("ANSI", *flagANSI),
	}

	if langs := env("LANG", *flagLang); langs != "" {
		s.langs = strings.Split(langs, ",")
	}

	return s
}

func repository(t *testing.T) string {
	t.Helper()

	root, err := Root()
	require.NoError(t, err)

	return root
}

func catalog(t *testing.T) []Screen {
	t.Helper()

	list, err := Catalog(repository(t))
	require.NoError(t, err)

	return list
}

func TestCatalogIsOneListOfScreens(t *testing.T) {
	list := catalog(t)
	assert.Greater(t, len(list), 150, "scripts/sh --list names every screen")

	seen := map[string]bool{}

	for _, sc := range list {
		assert.False(t, seen[sc.Name], "a screen is named once: %s", sc.Name)
		seen[sc.Name] = true
		assert.Positive(t, sc.Cols, sc.Name)
		assert.Positive(t, sc.Rows, sc.Name)
	}

	for _, name := range []string{"01-home", "diskusage/00-main", "undo-19-summary-folder-first"} {
		assert.True(t, seen[name], name)
	}

	// What needs a terminal is a few screens, all of them named.
	var terminal []string

	for _, sc := range list {
		if sc.Terminal {
			terminal = append(terminal, sc.Name)
		}
	}

	assert.Len(t, terminal, 10, "the screens that only a terminal captures: %v", terminal)

	for _, name := range ByHand {
		assert.False(t, seen[name], "%s is made by hand, not by a script", name)
	}
}

func TestNoCaptureOfAScreenThatIsGone(t *testing.T) {
	root := repository(t)
	list := catalog(t)

	langs, err := Languages(root)
	require.NoError(t, err)

	for _, lang := range langs {
		stale, err := Stale(root, lang, list)
		require.NoError(t, err)
		assert.Empty(t, stale, "%s: captures that no screen makes any more: delete them", lang)
	}
}

func TestScreens(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the sandbox, and so the screens, are macOS")
	}

	root := repository(t)
	opts := options()

	langs := opts.langs
	if langs == nil {
		var err error

		langs, err = Languages(root)
		require.NoError(t, err)
	}

	if os.Getenv(childVar) == "" {
		if workers := workersFor(root, langs, opts.full); workers > 1 {
			runInChildren(t, root, langs, opts, workers)

			return
		}
	}

	capture(t, root, langs, opts)
}

// weight is how long a language takes, compared with the others.
func weight(root, lang string, full bool) int {
	const whole, part = 4, 1

	if KindOf(root, lang) == Full || full {
		return whole
	}

	return part
}

// workersFor is how many processes capture the languages: a capture is
// mostly waiting for the disk, so more than the processors are of no
// use, and a few languages are not worth another sandbox.
func workersFor(root string, langs []string, full bool) int {
	total := 0
	for _, l := range langs {
		total += weight(root, l, full)
	}

	const most, share = 6, 6

	return max(min(runtime.NumCPU(), most, total/share), 1)
}

// runInChildren shares the languages among processes: each builds a
// sandbox of its own, in a place of its own, and captures its languages.
// The captures do not depend on which process made them.
func runInChildren(t *testing.T, root string, langs []string, opts settings, workers int) {
	t.Helper()

	// The longest first, each to the one that has the least.
	order := slices.Clone(langs)
	slices.SortStableFunc(order, func(a, b string) int {
		return weight(root, b, opts.full) - weight(root, a, opts.full)
	})

	groups := make([][]string, workers)
	load := make([]int, workers)

	for _, l := range order {
		i := slices.Index(load, slices.Min(load))
		groups[i] = append(groups[i], l)
		load[i] += weight(root, l, opts.full)
	}

	type result struct {
		langs []string
		out   []byte
		err   error
	}

	results := make(chan result, workers)

	for _, group := range groups {
		go func() {
			args := []string{"-test.run=^TestScreens$", "-test.count=1", "-test.v"}
			if deadline, ok := t.Deadline(); ok {
				args = append(args, fmt.Sprintf("-test.timeout=%s", time.Until(deadline).Round(time.Second)))
			}

			cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
			cmd.Dir, _ = os.Getwd()

			cmd.Env = append(os.Environ(), childVar+"=1", "BROOM_SCREENS_LANG="+strings.Join(group, ","),
				"BROOM_SCREENS_SCREEN="+opts.screen, "BROOM_SCREENS_ANSI="+opts.ansi)

			if opts.update {
				cmd.Env = append(cmd.Env, "BROOM_SCREENS_UPDATE=1")
			}

			if opts.full {
				cmd.Env = append(cmd.Env, "BROOM_SCREENS_FULL=1")
			}

			var out bytes.Buffer

			cmd.Stdout, cmd.Stderr = &out, &out

			err := cmd.Run()

			results <- result{group, out.Bytes(), err}
		}()
	}

	for range workers {
		r := <-results
		if r.err != nil {
			t.Errorf("%s: %v\n%s", strings.Join(r.langs, ", "), r.err, summary(r.out))
		} else if testing.Verbose() {
			t.Logf("%s", r.out)
		}
	}
}

// summary is what a child said, less the lines of a test that passed.
func summary(out []byte) string {
	var keep []string

	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.HasPrefix(line, "=== ") || strings.HasPrefix(line, "--- PASS") || strings.HasPrefix(line, "    --- PASS") {
			continue
		}

		keep = append(keep, line)
	}

	return strings.Join(keep, "\n")
}

// capture draws the screens of each language and compares them with the
// files, or writes them.
func capture(t *testing.T, root string, langs []string, opts settings) {
	t.Helper()

	started := time.Now()

	fx, err := NewFixture(root)
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, fx.close()) })

	t.Logf("the sandbox was built in %s", time.Since(started).Round(time.Millisecond))

	list := catalog(t)

	for _, lang := range langs {
		t.Run(lang, func(t *testing.T) {
			runner := &Runner{
				Fixture: fx,
				Grace:   10 * time.Millisecond, // nothing: the clock stands still (synctest)
				Isolate: func(f func()) { synctest.Test(t, func(*testing.T) { f() }) },
			}

			kind := KindOf(root, lang)
			if opts.update && opts.full {
				kind = Full
			}

			began := time.Now()
			n := 0

			var problems []string

			for _, sc := range Set(list, kind) {
				if opts.screen != "" && !strings.Contains(sc.Name, opts.screen) {
					continue
				}

				drawn, err := runner.Capture(sc, lang)
				require.NoError(t, err, "%s/%s", lang, sc.Name)

				n++

				file := filepath.Join(Dir(root, lang), filepath.FromSlash(sc.Name)+".txt")

				if opts.ansi != "" {
					write(t, ansiFile(opts.ansi, lang, langs, sc.Name), drawn.ANSI)
				}

				if opts.update {
					write(t, file, drawn.Text)

					continue
				}

				if problem := compare(file, drawn.Text); problem != "" {
					problems = append(problems, sc.Name+": "+problem)
				}
			}

			t.Logf("%d screens in %s", n, time.Since(began).Round(time.Millisecond))

			if len(problems) > 0 {
				t.Errorf("%s: %d of %d screens differ from docs/screens (run go test ./internal/screens -update -lang %s "+
					"and look at the difference):\n%s", lang, len(problems), n, lang, strings.Join(problems, "\n"))
			}
		})
	}
}

func ansiFile(dir, lang string, langs []string, name string) string {
	if len(langs) > 1 {
		dir = filepath.Join(dir, lang)
	}

	return filepath.Join(dir, filepath.FromSlash(name)+".ans")
}

func write(t *testing.T, path, content string) {
	t.Helper()

	if old, err := os.ReadFile(path); err == nil && string(old) == content {
		return
	}

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// compare says what differs between a file and what is drawn now, in a
// line, or nothing.
func compare(path, drawn string) string {
	committed, err := os.ReadFile(path)
	if err != nil {
		return "no capture is committed"
	}

	want := strings.Split(string(committed), "\n")
	got := strings.Split(drawn, "\n")

	for i := range max(len(want), len(got)) {
		var w, g string

		if i < len(want) {
			w = want[i]
		}

		if i < len(got) {
			g = got[i]
		}

		if w != g {
			return fmt.Sprintf("line %d\n    committed: %s\n    drawn now: %s", i+1, w, g)
		}
	}

	return ""
}
