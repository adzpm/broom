// Package core holds the domain types shared by every module, the
// safe-delete engine and the user interfaces: rules, findings, risk
// levels and disposal modes.
package core

import (
	"context"
	"io/fs"
	"path"
	"strings"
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
)

// Access describes how much of a finding the scan could read.
type Access string

const (
	// AccessFull means the scan read everything.
	AccessFull Access = ""
	// AccessPartial means some directories inside were unreadable, so the
	// size is a lower bound.
	AccessPartial Access = "partial"
	// AccessNone means the path could not be read at all (file permissions
	// or macOS privacy protection). Such a finding cannot be selected.
	AccessNone Access = "none"
)

// FullDiskAccessHint is shown next to every finding the scan could not read.
const FullDiskAccessHint = "No access. Grant Full Disk Access to your terminal in " +
	"System Settings > Privacy & Security, then scan again."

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
	// Executables are names of programs that run outside an
	// application bundle, matched against the last element of the
	// executable path: "ollama", which Homebrew installs as a command.
	Executables []string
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
	// Stamp is the identity taken at scan time.
	Stamp Stamp
	// Parts are files that go together with the entry and are not rows
	// of their own: the layers of an Ollama model, which lie in a
	// folder shared by every model. Size and Files of the entry count
	// the parts that are its alone. Each part is an entry of its own to
	// the engine: safedelete.Expand puts them into a plan, before the
	// entry they belong to.
	Parts []Part
	// PartOf is set on a part once Expand made it an item: the paths of
	// the entries it belongs to, which must all go for it to go.
	PartOf []string
}

// Part is a file that goes along with an entry.
type Part struct {
	Finding

	// Shared lists the other entries, by path, that use the part too.
	// It goes only in a run that takes every one of them; otherwise it
	// stays for them, and the size of the entry does not count it.
	Shared []string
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

// Preselected reports whether the finding is selected without the user
// asking for it: safe, fully or partly readable, and not in use.
func (f Finding) Preselected() bool {
	return f.Risk == RiskSafe && f.Selectable() && f.RunningApp == ""
}

// Selectable reports whether the user may select the finding at all.
func (f Finding) Selectable() bool {
	return f.Access != AccessNone
}
