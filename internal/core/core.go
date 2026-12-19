// Package core holds the domain types shared by every module, the
// safe-delete engine and the user interfaces: rules, findings, risk
// levels and disposal modes.
package core

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// Risk tells how careful the user has to be with a rule.
type Risk string

const (
	// RiskSafe marks data that regenerates on its own; it is preselected.
	RiskSafe Risk = "safe"
	// RiskCaution marks data the user may miss; it is shown but never
	// preselected, and the rule says what is lost.
	RiskCaution Risk = "caution"
)

// Disposal is the way a finding leaves the disk.
type Disposal string

const (
	// DisposalPermanent removes the data for good. It is meant for data
	// that regenerates: caches, logs, temporary files.
	DisposalPermanent Disposal = "permanent"
	// DisposalTrash moves the data to the user's Trash. It is meant for
	// anything a user made.
	DisposalTrash Disposal = "trash"
	// DisposalNone is the disposal of a rule that only lists what it
	// finds: nothing of it goes anywhere, and the engine refuses it
	// (ErrBadDisposal), whatever else the rule declares.
	DisposalNone Disposal = "none"
	// DisposalCommand leaves the removal to the program that keeps the
	// entry, through the command its rule gives (Rule.Command): Docker
	// removes an image, simctl a simulator runtime. Nothing goes to the
	// Trash, and broom undo cannot bring it back. It is meant only for
	// what a build, a pull or a download makes again.
	DisposalCommand Disposal = "command"
)

// Access describes how much of a finding the scan could read.
type Access string

const (
	// AccessFull means the scan read everything.
	AccessFull Access = ""
	// AccessPartial means some directories inside were unreadable, so the
	// size is a lower bound. Such a finding cannot go whole: what could
	// not be read stays, and a move to the Trash is refused. It may be
	// selected, and is never selected for the user.
	AccessPartial Access = "partial"
	// AccessNone means the path could not be read at all (file permissions
	// or macOS privacy protection). Such a finding cannot be selected.
	AccessNone Access = "none"
	// AccessHeld means the scan read everything, and a folder in it (or
	// the entry itself) belongs to another user who alone may remove
	// what it holds: removed for good, the entry cannot go whole. Like
	// a partly readable finding, it may be selected, and is never
	// selected for the user.
	AccessHeld Access = "held"
	// AccessLocked means the scan read everything, and something in it
	// (or the entry itself) is locked: Finder's Get Info, Locked, or a
	// flag of the system that keeps it in place. Nothing removes or
	// moves it until it is unlocked, and broom does not unlock what the
	// user locked. Like a partly readable finding, it may be selected,
	// and is never selected for the user.
	AccessLocked Access = "locked"
)

// FullDiskAccessHint is shown next to a finding that macOS privacy
// protection kept the scan from reading (EPERM).
const FullDiskAccessHint = "No access. Grant Full Disk Access to your terminal in " +
	"System Settings > Privacy & Security, then scan again."

// PermissionsHint is shown next to a finding that file permissions kept
// the scan from reading (EACCES): Full Disk Access does not open it.
const PermissionsHint = "Closed by file permissions, not by macOS privacy protection: " +
	"Full Disk Access would not open it."

// BothHints are both hints, for an entry that refusals of both kinds
// kept from being read in full: Full Disk Access, and that it would
// not open the part file permissions closed.
const BothHints = FullDiskAccessHint + " " +
	"Part of it is closed by file permissions, which Full Disk Access would not open."

// AccessHint is the hint for a refusal: Full Disk Access lifts what
// macOS privacy protection refused (EPERM), and not what file
// permissions refused (EACCES).
func AccessHint(err error) string {
	return RefusalOf(err).Hint()
}

// Along is what goes with an entry besides what its line names.
type Along string

const (
	// AlongPair is a simulator device paired with another (a watch with
	// a phone). simctl drops the pair when it forgets the device, and
	// broom undo brings the device back without it.
	AlongPair Along = "pair"
	// AlongMaybePair is a simulator device of a device set whose pairs
	// could not be read: it may be paired.
	AlongMaybePair Along = "maybe-pair"
)

// Refusals are the kinds of refusal the scan met in an entry.
type Refusals uint8

const (
	// RefusedByPrivacy is macOS privacy protection (EPERM), which Full
	// Disk Access lifts.
	RefusedByPrivacy Refusals = 1 << iota
	// RefusedByPermissions is file permissions (EACCES), which it does
	// not lift.
	RefusedByPermissions
)

// RefusalOf is the kind of a refusal: anything but EACCES is taken
// for privacy protection, as before the two were told apart.
func RefusalOf(err error) Refusals {
	if errors.Is(err, syscall.EACCES) {
		return RefusedByPermissions
	}

	return RefusedByPrivacy
}

// Hint is what to say of the refusals: one hint, both, or the Full
// Disk Access hint when none is known.
func (r Refusals) Hint() string {
	switch {
	case r&RefusedByPrivacy != 0 && r&RefusedByPermissions != 0:
		return BothHints
	case r == RefusedByPermissions:
		return PermissionsHint
	default:
		return FullDiskAccessHint
	}
}

// Hints are the hints of the refusals, one a line, Full Disk Access
// first.
func (r Refusals) Hints() []string {
	var out []string

	if r&RefusedByPrivacy != 0 {
		out = append(out, FullDiskAccessHint)
	}

	if r&RefusedByPermissions != 0 {
		out = append(out, PermissionsHint)
	}

	return out
}

// Root is a directory a rule is allowed to touch.
type Root struct {
	// Path is absolute and clean.
	Path string
	// AllowSelf lets the rule remove the root directory itself. Without it
	// only entries below the root may go.
	AllowSelf bool
	// Entries narrows what may go below the root to the paths that
	// match one of these patterns. A pattern is relative to the root
	// and matched one path segment at a time with path.Match: "*" is
	// any direct child, "*/History" a file of that name one level down.
	// Empty means anything below the root. Declare patterns whenever
	// the root holds more than the rule is about: the engine then
	// refuses everything else, whatever a scan reports.
	Entries []string
	// Scattered says that the rule takes only the entries it declares,
	// which lie scattered below the root, and that the root is not a
	// folder that gets emptied: ~/Library/Application Support, where
	// Electron applications keep their caches next to what they cannot
	// rebuild. The folders the rule empties are the entries (Emptied).
	Scattered bool
}

// Emptied lists the folders the rule empties at the root, for what
// needs to know where things go and come back (the duplicate finder
// never keeps a copy there): the root, or the folders on disk now that
// match the entries of a scattered root. Those are found by their
// names alone, read from the folders' listings; a symbolic link is
// not followed.
func (r Root) Emptied() []string {
	if !r.Scattered {
		return []string{r.Path}
	}

	patterns := make([][]string, 0, len(r.Entries))
	for _, pattern := range r.Entries {
		patterns = append(patterns, strings.Split(pattern, "/"))
	}

	return matchDirs(r.Path, patterns)
}

// matchDirs lists the folders below dir that match one of the
// patterns, each a list of segments, reading every folder once.
func matchDirs(dir string, patterns [][]string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var out []string

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		var (
			matched bool
			deeper  [][]string
		)

		for _, segments := range patterns {
			if ok, err := path.Match(segments[0], entry.Name()); err != nil || !ok {
				continue
			}

			if len(segments) == 1 {
				matched = true
			} else {
				deeper = append(deeper, segments[1:])
			}
		}

		p := filepath.Join(dir, entry.Name())
		if matched {
			out = append(out, p)
		}

		if len(deeper) > 0 {
			out = append(out, matchDirs(p, deeper)...)
		}
	}

	return out
}

// Declares reports whether the rule covers the path rel, given
// relative to the root.
func (r Root) Declares(rel string) bool {
	if len(r.Entries) == 0 {
		return true
	}

	segments := strings.Split(rel, "/")

	for _, pattern := range r.Entries {
		if matchSegments(strings.Split(pattern, "/"), segments) {
			return true
		}
	}

	return false
}

func matchSegments(pattern, segments []string) bool {
	if len(pattern) != len(segments) {
		return false
	}

	for i, p := range pattern {
		ok, err := path.Match(p, segments[i])
		if err != nil || !ok {
			return false
		}
	}

	return true
}

// App identifies an application that owns the data of a rule, so the
// scan can tell when that application is running.
type App struct {
	// Name is what the user sees: "Google Chrome".
	Name string
	// BundleIDs are matched exactly, ignoring case: "com.google.Chrome".
	BundleIDs []string
	// BundlePrefix matches every bundle identifier that starts with it:
	// "com.jetbrains." covers a vendor's whole family.
	BundlePrefix string
	// Except lists bundle identifiers the prefix must not match, such
	// as a vendor's launcher that runs all the time.
	Except []string
	// Bundles are application bundle names found in the executable path:
	// "Google Chrome.app".
	Bundles []string
}

// Rule describes one kind of removable data.
type Rule struct {
	// ID is stable and unique across all modules: "chrome-cache".
	ID string
	// Title is a short name: "Chrome cache".
	Title string
	// Description is one line telling what the data is.
	Description string
	// Category groups rules on screen: "Browsers".
	Category string
	// Risk decides preselection.
	Risk Risk
	// Caution is a sentence on what the user loses. Required when Risk
	// is RiskCaution.
	Caution string
	// Disposal is how findings of this rule leave the disk.
	Disposal Disposal
	// RequiresAdmin marks a rule that needs administrator rights. Such
	// rules are not executed yet; the field exists so they can come later.
	RequiresAdmin bool
	// Roots are the only directories this rule may touch.
	Roots []Root
	// Apps own the data. A finding of a rule whose app is running is
	// marked and never selected silently.
	Apps []App
	// OwnerByName says that the entries of the rule are named after the
	// application that owns them, by bundle identifier or by name: the
	// folders in ~/Library/Caches and ~/Library/Logs are, and so are the
	// leftovers of removed applications. Only then does
	// an entry whose name is that of a running application count as in
	// use. For every other rule a name says nothing about who owns the
	// entry: ~/orca is not Orca's because Orca runs.
	OwnerByName bool
	// OwnerFolder, for a rule whose entries are named after their owner,
	// says which folder on the way to an entry carries the owner's
	// name; nil means the entry's own. The caches Chromium keeps for an
	// Electron application lie in the application's data folder
	// (~/Library/Application Support/Slack/Cache/Cache_Data), which is
	// named after the application.
	OwnerFolder func(path string) string
	// HeldBy, when set, names a running process that holds the entry by
	// what is on disk, whatever the names: Chromium's lock in the data
	// folder of an Electron application that runs names its process.
	// process says whether a process of that id runs, and its name.
	// The scan asks it, and so does the flow right before its
	// confirmation, besides Apps and OwnerByName.
	HeldBy func(path string, process func(pid int) (string, bool)) string
	// Guard, when set, is asked by the engine right before it acts on
	// a finding of the rule, after every check of its own has passed.
	// An error leaves the entry alone and is the reason reported. It
	// is for what only the module knows about the moment of removal:
	// the duplicate finder checks that the copy it keeps is still
	// there and still identical. A guard reads; it never changes the
	// disk. It may take its time: once it has agreed, the engine makes
	// sure the entry is still the one it validated. A dry run does not
	// ask it.
	Guard func(ctx context.Context, f Finding) error
	// Command removes a finding of a rule whose disposal is
	// DisposalCommand: the entry is not a file broom may move, and the
	// program that keeps it removes it. The engine runs it only
	// through the removal log, a line before and a line after, and the
	// confirmation shows the command it runs. A rule of that disposal
	// without a command only lists its entries: the engine refuses
	// every one of them.
	Command *Command
	// SimulatorDevices says that each entry of the rule is a whole
	// simulator device: a folder of CoreSimulator's device set, which is
	// the file system of a simulated iPhone. Only for such an entry, and
	// only where safedelete says, does the engine let a name it protects
	// everywhere else go with the device: the simulated system's own
	// stores (see safedelete.DeviceStores).
	SimulatorDevices bool
	// Separately says that each entry of the rule is a judgment of its
	// own: never preselected, never taken by naming the rule (only by
	// --path), and in the interface checked only on its own row, never
	// together with the rest of the rule.
	Separately bool
	// Then is a command that follows a move to the Trash, once the
	// move is done and logged: simctl forgets a simulator device whose
	// folder went to the Trash. It never runs when the move did not
	// happen, and its failure does not undo the move.
	Then *Command
}

// OwnerName is the name an entry of the rule is owned by, for a rule
// whose entries are named after their owner (OwnerByName): the name of
// the folder OwnerFolder says, or the entry's own.
func (r Rule) OwnerName(path string) string {
	if r.OwnerFolder != nil {
		return r.OwnerFolder(path)
	}

	return filepath.Base(path)
}

// Command is a command of another program that a rule runs on a
// finding. What Argv returns is what the confirmation shows, what the
// removal log records and what Run is given: the same words.
type Command struct {
	// Action names what the command does, for the removal log:
	// "image rm", "build prune".
	Action string
	// Argv gives the exact commands for a finding, in the order they
	// run, each program first, as a person would type it. Most findings
	// take one; an image of several tags takes one a tag.
	Argv func(f Finding) [][]string
	// Check looks once more, right before the commands run, whether the
	// entry may still go: an image a container started using since the
	// scan stays. An error leaves the entry alone and is the reason
	// given. It reads and changes nothing. Nil checks nothing.
	Check func(ctx context.Context, f Finding) error
	// Run runs one of the commands Argv gave. It returns an error when
	// the command could not run or reported failure, and what it freed
	// when the program says.
	Run func(ctx context.Context, argv []string) (Ran, error)
	// Repeat says that a command may take more when it is sent again
	// after others took something: the Docker daemon keeps a record of
	// its build cache while a record built on it is there. The engine
	// then sends again, in order, each command that left something it
	// named (Ran.Kept), until a pass takes nothing.
	Repeat bool
	// Verify looks, once the commands ran, at what is still there of
	// the entry, and says why each part stayed: what the run reports is
	// what is true, not what the commands answered. Nil looks at
	// nothing, and the commands' answers stand.
	Verify func(ctx context.Context, f Finding) ([]Stayed, error)
	// Shown gives, for an entry of many parts, the form of its
	// commands to show where the space is short: the first of them with
	// its long list cut, never run. The full commands are in the dry
	// run, on the page of the full list and in the removal log. Nil
	// shows the commands themselves.
	Shown func(f Finding) []string
}

// Ran is what a command reported when it ran.
type Ran struct {
	// Freed is the space the program says it freed, in bytes, when
	// Reported is set; otherwise the finding's size stands for it.
	Freed    int64
	Reported bool
	// Went is how many things the command removed, as the program
	// says: the records of the build cache a prune took.
	Went int
	// Kept is how many of the things the command named it did not
	// remove: the records a prune left, or that were gone already.
	Kept int
}

// ErrStopRun says, wrapped by the error of a command, that what the
// program answered is not to be trusted with another command: the run
// stops after the entry, and nothing more is sent. A Docker daemon that
// removed records the request did not name answers so.
var ErrStopRun = errors.New("the run stops here")

// Stayed is a part of an entry that is still there after its commands
// ran, and why.
type Stayed struct {
	// Name says which part: an ID and what it is.
	Name string
	// Reason says why it stayed, in English; the interface words it.
	Reason string
}

// Part is one of the things an entry another program keeps is made
// of, each named in its commands: a record of the build cache, a
// reference of an image.
type Part struct {
	// ID is how the commands name it.
	ID string
	// Name is what it is, for a person; empty when the ID says it.
	Name string
	// Size is what it takes, when the program says; zero otherwise.
	Size int64
}

// CommandLine writes a command as a shell takes it: each word as it
// is when a shell would read it so, and in single quotes otherwise.
// It is how a command is shown; the command runs as its words.
func CommandLine(argv []string) string {
	words := make([]string, 0, len(argv))

	for _, word := range argv {
		words = append(words, ShellWord(word))
	}

	return OneLine(strings.Join(words, " "))
}

// ShellWord writes a word so that a shell takes it as one word, as it
// is: in single quotes when it has anything a shell would read.
func ShellWord(word string) string {
	plain := word != ""

	for _, r := range word {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') &&
			!strings.ContainsRune("_./:@%+=,-", r) {
			plain = false

			break
		}
	}

	if plain {
		return word
	}

	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// Stamp is the identity of a filesystem entry at scan time. The engine
// compares it right before acting, so that what is removed is what the
// user saw.
type Stamp struct {
	Dev  uint64
	Ino  uint64
	Type fs.FileMode // type bits only: fs.ModeDir, fs.ModeSymlink, 0 for regular
	// Born is the creation time in nanoseconds where the filesystem
	// records one (macOS does), and zero elsewhere. It tells an entry
	// from a new one that was given the same inode number.
	Born int64
	// Modified is the modification time in nanoseconds of a directory
	// or a regular file, and zero for anything else. A directory's
	// changes when an entry directly inside it is added, removed or
	// renamed; a file's when it is written to. Either way an entry that
	// changed since the scan is recognized.
	Modified int64
	// Size is the length of a regular file in bytes, and zero for
	// anything else: a file written to in place since the scan, with
	// its modification time put back, is recognized too.
	Size int64
}

// IsZero reports whether the stamp was never taken.
func (s Stamp) IsZero() bool { return s == Stamp{} }

// Finding is one removable entry discovered by a scan.
type Finding struct {
	// Module is the ID of the module that produced the finding.
	Module string
	// RuleID is the ID of the rule the finding belongs to.
	RuleID string
	// Path is absolute and clean.
	Path string
	// Name is the label shown in lists; the base name when empty.
	Name string
	// Size is the allocated size on disk in bytes, hard links counted
	// once. Freed space is an estimate: APFS clones share blocks.
	Size int64
	// Files is the number of filesystem entries inside, the entry itself
	// included.
	Files int64
	// Risk and Disposal are inherited from the rule unless the scan had a
	// reason to change them for this entry.
	Risk     Risk
	Disposal Disposal
	// Access tells how much of the entry was readable.
	Access Access
	// Refused are the kinds of refusal the scan met in the entry, when
	// it could not read all of it.
	Refused Refusals
	// Along says what goes with the entry that its line does not name,
	// for the confirmation to say: "" for nothing.
	Along Along
	// RunningApp is the name of a running application that owns the data,
	// or empty.
	RunningApp string
	// Note is an optional remark shown in the details pane.
	Note string
	// Stays, when set, says in a word or two why the entry is listed
	// and will not go ("shared"): something that stays uses it too. A
	// scan reports such an entry for the user to see, and no rule
	// declares it.
	Stays string
	// Place, for an entry another program keeps, is where broom found
	// it and where its commands go: the socket of the Docker daemon
	// that was asked ("unix:///Users/me/.docker/run/docker.sock").
	Place string
	// Parts, for an entry another program keeps, are what it is made
	// of, each named in its commands: the records of the build cache,
	// the references of an image. The commands are made from them.
	Parts []Part
	// Stamp is the identity taken at scan time.
	Stamp Stamp
}

// OnDisk reports whether the finding is an entry on disk, which the
// engine moves or removes itself, rather than something another
// program keeps: one its own command removes (DisposalCommand), or one
// only listed under a name broom gives it. The Path of such a finding
// names it for broom alone: "docker:image/sha256:...", not a path.
func (f Finding) OnDisk() bool {
	return f.Disposal != DisposalCommand && strings.HasPrefix(f.Path, "/")
}

// Label returns the name to show for the finding.
func (f Finding) Label() string {
	if f.Name != "" {
		return f.Name
	}

	for i := len(f.Path) - 1; i >= 0; i-- {
		if f.Path[i] == '/' {
			return f.Path[i+1:]
		}
	}

	return f.Path
}

// OpenFilesUnknown stands, in Finding.RunningApp, for whoever may hold
// an entry open when broom could not read which files are open: not an
// application, but the reason the entry is held back.
const OpenFilesUnknown = "open files unknown"

// WarnOpenFilesUnknown is the warning of a scan that could not read
// which files are open: everything that goes for good may be open, and
// nothing of it was selected. Without a final period: it is printed as
// a warning, which adds one.
const WarnOpenFilesUnknown = "broom could not read which files are open, so nothing that goes for good was selected"

// Preselected reports whether the finding is selected without the user
// asking for it: safe, read in full, and not in use.
func (f Finding) Preselected() bool {
	return f.Risk == RiskSafe && f.Access == AccessFull && f.RunningApp == ""
}

// Selectable reports whether the user may select the finding at all.
func (f Finding) Selectable() bool {
	return f.Access != AccessNone
}
