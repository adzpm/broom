package startup

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/plist"
)

// maxPlist is the largest property list read. A launchd job is a few
// hundred bytes; anything far bigger is not one.
const maxPlist = 1 << 20

// What reading one property list may cost, whatever the file says: a
// launchd job is small and flat; the background items store of macOS
// is larger, and only the system writes it.
var (
	jobLimits   = plist.Limits{Size: maxPlist, Depth: maxDepth, Nodes: maxJobValues}
	storeLimits = plist.Limits{Size: maxStore, Depth: maxDepth, Nodes: maxStoreValues}
)

// What broom keeps of one property list, and shows of it, is bounded
// as a whole, apart from what reading it may cost. A file within
// every limit of the reader can still say one thing ten thousand
// times: in the binary form a megabyte of text is stored once and
// referred to as often as the file likes. Nothing below is ever kept
// or drawn once per reference.
const (
	// maxPath is the longest path macOS has (PATH_MAX). A program
	// named by more is not a path: it is neither looked for nor
	// handed to codesign.
	maxPath = 1024
	// maxLabelKept bounds a label that is too long to be one anyway.
	maxLabelKept = 1024
	// maxArguments and maxArgument bound what is kept of
	// ProgramArguments: more than any real job has, of either.
	maxArguments = 64
	maxArgument  = 2048
	// maxCommandLine bounds the one line the program and its
	// arguments are shown as.
	maxCommandLine = 4096
	// maxNames and maxName bound the short lists of identifiers a job
	// may give (applications it belongs to, session types).
	maxNames = 16
	maxName  = 256
	// maxRawLines, maxRawKey and maxRawValue bound the text of the
	// whole property list in the details view.
	maxRawLines = 400
	maxRawKey   = 100
	maxRawValue = 200
	// rawRepeat is the length from which a text that stands a second
	// time is shown as a reference to the first.
	rawRepeat = 40
)

const (
	// maxDepth is far deeper than a launchd job or the store nests.
	maxDepth = 32
	// maxJobValues is some fifty times what the largest real job holds.
	maxJobValues = 10_000
	// maxStore and maxStoreValues leave the store of a Mac with
	// hundreds of applications room to grow tenfold.
	maxStore       = 16 << 20
	maxStoreValues = 1_000_000
)

// Job is what a launchd property list says, as far as broom shows it.
type Job struct {
	Label     string
	Program   string
	Arguments []string // ProgramArguments, the program first
	// RunAtLoad starts the job when it is loaded: at login for an
	// agent, at startup for a daemon.
	RunAtLoad bool
	// KeepAlive restarts the job: "always", or "on conditions" when
	// the property list names conditions; empty when it does not.
	KeepAlive string
	// StartInterval runs the job every so many seconds.
	StartInterval int
	// Scheduled tells that the job has a calendar schedule.
	Scheduled bool
	// Watching tells that the job starts when a path changes.
	Watching bool
	// OnDemand tells that the job starts when something asks for one
	// of its services or sockets.
	OnDemand bool
	// Disabled is the legacy key of the same name. launchctl disable
	// does not write it; it is shown as the property list has it.
	Disabled bool
	// Associated are the applications the job says it belongs to.
	Associated []string
	// Sessions are the kinds of session the job limits itself to
	// (LimitLoadToSessionType); none means the graphical one.
	Sessions []string

	// Raw is the whole property list as text, for the details view.
	Raw []string

	// Empty tells that the file defines nothing: no bytes, or a
	// dictionary without a key.
	Empty bool
	// Digest is the SHA-256 of the file as it was read. A plan is only
	// carried out on the bytes it was made for.
	Digest [sha256.Size]byte
}

// Executable is the program the job runs: Program, or the first of
// ProgramArguments.
func (j Job) Executable() string {
	if j.Program != "" {
		return j.Program
	}

	if len(j.Arguments) > 0 {
		return j.Arguments[0]
	}

	return ""
}

// CommandLine is the program with its arguments, as one line.
func (j Job) CommandLine() string {
	exe := j.Executable()
	if exe == "" {
		return ""
	}

	args := j.Arguments
	if len(args) > 0 {
		args = args[1:] // the first argument is the program's own name
	}

	return clip(strings.Join(append([]string{exe}, args...), " "), maxCommandLine)
}

// When says in a few words what makes the job run. boot names the
// moment a job is loaded: "at login" or "at startup".
func (j Job) When(boot string) string {
	var parts []string

	if j.RunAtLoad {
		parts = append(parts, boot)
	}

	if j.KeepAlive != "" {
		parts = append(parts, "kept alive ("+j.KeepAlive+")")
	}

	if j.StartInterval > 0 {
		parts = append(parts, "every "+every(j.StartInterval))
	}

	if j.Scheduled {
		parts = append(parts, "on a schedule")
	}

	if j.Watching {
		parts = append(parts, "when a watched path changes")
	}

	if j.OnDemand {
		parts = append(parts, "on demand")
	}

	if len(parts) == 0 {
		return "only when something starts it"
	}

	return strings.Join(parts, ", ")
}

// every turns a number of seconds into "90s", "5m", "2h", "1d".
func every(seconds int) string {
	d := time.Duration(seconds) * time.Second

	const day = 24 * time.Hour

	switch {
	case d%day == 0:
		return fmt.Sprintf("%dd", d/day)
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}

// decisive are the keys that say which service a property list
// defines and what it runs: what broom shows, and acts on.
var decisive = []string{"Label", "Program", "ProgramArguments", "BundleProgram"}

// errTwice refuses a job that gives a decisive key more than once.
// Apple's readers disagree about which value counts (the first in the
// binary form, the last in XML), and what launchd makes of it is not
// known: broom could show one label or program while another runs.
var errTwice = errors.New("gives its label or its program twice")

// readJob reads a launchd property list, XML or binary. Only a
// regular file is ever opened: a named pipe or a device is refused,
// and so is a link to one. A link to a regular file is read, because
// installers do put links into the LaunchAgents and LaunchDaemons
// folders; what is read that way is shown, and never acted on (see
// worker.mine). A file of no bytes is an empty job.
func readJob(path string) (Job, error) {
	data, err := plist.ReadFollowing(path, jobLimits.Size)
	if err != nil {
		return Job{}, err
	}

	digest := sha256.Sum256(data)

	if len(data) == 0 {
		return Job{Empty: true, Digest: digest}, nil
	}

	doc, err := jobDict(data)
	if err != nil {
		return Job{}, err
	}

	// A program named by more than a path can hold is not a path. It
	// is kept cut, which also keeps it too long to be taken for one.
	program := str(doc["Program"])
	if len(program) > maxPath {
		program = clip(program, maxPath)
	}

	job := Job{
		Label:         clip(str(doc["Label"]), maxLabelKept),
		Program:       program,
		Arguments:     strs(doc["ProgramArguments"], maxArguments, maxArgument),
		RunAtLoad:     truth(doc["RunAtLoad"]),
		StartInterval: int(num(doc["StartInterval"])),
		Scheduled:     doc["StartCalendarInterval"] != nil,
		Watching:      doc["WatchPaths"] != nil || doc["QueueDirectories"] != nil,
		OnDemand:      doc["MachServices"] != nil || doc["Sockets"] != nil,
		Disabled:      truth(doc["Disabled"]),
		Associated:    strs(doc["AssociatedBundleIdentifiers"], maxNames, maxName),
		Sessions:      strs(doc["LimitLoadToSessionType"], maxNames, maxName),
		Raw:           render(doc),
		Empty:         len(doc) == 0,
		Digest:        digest,
	}

	// Both keys take one value as well as a list of them.
	if one := str(doc["AssociatedBundleIdentifiers"]); one != "" {
		job.Associated = []string{clip(one, maxName)}
	}

	if one := str(doc["LimitLoadToSessionType"]); one != "" {
		job.Sessions = []string{clip(one, maxName)}
	}

	switch keep := doc["KeepAlive"].(type) {
	case bool:
		if keep {
			job.KeepAlive = "always"
		}
	case map[string]any:
		job.KeepAlive = "on conditions"
	}

	return job, nil
}

// jobDict decodes the dictionary of a launchd job, and refuses one
// that gives a decisive key more than once.
func jobDict(data []byte) (map[string]any, error) {
	parsed, err := plist.Parse(data, jobLimits)
	if err != nil {
		return nil, err
	}

	for _, key := range decisive {
		if len(parsed.Repeated[key]) > 0 {
			return nil, fmt.Errorf("%w: %s", errTwice, key)
		}
	}

	return parsed.Dict()
}

// clip cuts a text to at most limit bytes, at a character, and says
// how long it was.
func clip(s string, limit int) string {
	if len(s) <= limit {
		return s
	}

	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return i18n.N("startup.raw_cut", len(s), "text", s[:cut])
}

func str(v any) string {
	s, _ := v.(string)

	return s
}

// strs reads a list of strings: at most count of them, each cut to
// at most length bytes.
func strs(v any, count, length int) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}

	out := make([]string, 0, min(len(list), count))

	for _, item := range list {
		if len(out) == count {
			break
		}

		if s, ok := item.(string); ok {
			out = append(out, clip(s, length))
		}
	}

	return out
}

func truth(v any) bool {
	b, _ := v.(bool)

	return b
}

// num reads an integer of a property list, whatever width it was
// stored in.
func num(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case uint64:
		return int64(n) //nolint:gosec // flags and small counts; a huge value is not one
	case float64:
		return int64(n)
	case float32:
		return int64(n)
	default:
		return 0
	}
}

// render writes a property list as indented text, keys in order,
// for the details view. The text is bounded as a whole: so many
// lines, each key and each value cut to a length, and a text that
// stands a second time shown as a reference to the first. The binary
// form stores a value once and refers to it as often as it likes;
// writing it out per reference is how 26 KiB became 156 MiB.
func render(doc map[string]any) []string {
	r := &renderer{seen: make(map[string]int)}
	r.dict(doc, "")

	if r.more > 0 {
		r.lines = append(r.lines, i18n.N("startup.raw_more", r.more))
	}

	return r.lines
}

// renderer collects the lines of a rendered property list.
type renderer struct {
	lines []string
	// more counts the lines that did not fit.
	more int
	// seen maps a longer text to the line it first stands on.
	seen map[string]int
}

const renderIndent = "  "

// line adds one line, or counts it once the text is full.
func (r *renderer) line(text string) {
	if len(r.lines) >= maxRawLines {
		r.more++

		return
	}

	r.lines = append(r.lines, text)
}

func (r *renderer) dict(dict map[string]any, indent string) {
	keys := slices.Collect(func(yield func(string) bool) {
		for k := range dict {
			if !yield(k) {
				return
			}
		}
	})
	sort.Strings(keys)

	for i, k := range keys {
		if r.full() {
			r.more += len(keys) - i

			return
		}

		r.value(indent+printable(clip(k, maxRawKey))+":", dict[k], indent)
	}
}

// full reports whether the text has all the lines it may have. What
// is left of a list or a dictionary is then counted, not walked: the
// work is bounded like the text.
func (r *renderer) full() bool { return len(r.lines) >= maxRawLines }

// value writes one value after its prefix: on the same line when it
// is simple, on the lines below when it holds more.
func (r *renderer) value(prefix string, v any, indent string) {
	switch value := v.(type) {
	case map[string]any:
		r.line(prefix)
		r.dict(value, indent+renderIndent)
	case []any:
		r.line(prefix)

		for i, item := range value {
			if r.full() {
				r.more += len(value) - i

				break
			}

			r.value(indent+renderIndent+"-", item, indent+renderIndent)
		}
	case []byte:
		r.line(prefix + " " + i18n.N("startup.raw_data", len(value)))
	case time.Time:
		r.line(prefix + " " + value.UTC().Format(time.RFC3339))
	case string:
		r.line(prefix + " " + r.text(value))
	default:
		r.line(fmt.Sprintf("%s %v", prefix, value))
	}
}

// text is a string as it is shown: cut to a length, and, when the
// same longer text stood on an earlier line, a reference to it.
func (r *renderer) text(s string) string {
	if len(s) < rawRepeat {
		return printable(s)
	}

	if first, ok := r.seen[s]; ok {
		return i18n.N("startup.raw_same", len(s), "line", first)
	}

	r.seen[s] = len(r.lines) + 1

	return printable(clip(s, maxRawValue))
}

// printable keeps a string of a property list on one line and free of
// anything that does not draw: control characters of ASCII and of the
// C1 range, characters that only format (turn the writing direction,
// join, have no width) and every kind of space but the plain one
// become a plain space. What a file says must not move the cursor,
// and must not look like something it is not.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}

		return r
	}, strings.ToValidUTF8(s, " "))
}
