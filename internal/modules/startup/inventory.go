package startup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/plist"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// Kind is where a startup item comes from. It decides the group the
// item is listed in and whether broom may act on it.
type Kind int

// The kinds, in the order they are listed.
const (
	// KindUserAgent is a launch agent in ~/Library/LaunchAgents: the
	// user's own, and the only kind broom changes.
	KindUserAgent Kind = iota
	// KindLoginItem is an application or a helper that opens at login.
	KindLoginItem
	// KindBackground is an agent or a daemon an application keeps
	// inside its own bundle and registered with the system.
	KindBackground
	// KindGlobalAgent is a launch agent in /Library/LaunchAgents.
	KindGlobalAgent
	// KindGlobalDaemon is a launch daemon in /Library/LaunchDaemons.
	KindGlobalDaemon
)

// kinds lists every kind in display order.
var kinds = []Kind{KindUserAgent, KindLoginItem, KindBackground, KindGlobalAgent, KindGlobalDaemon}

// Title is the heading of the kind's group.
func (k Kind) Title() string {
	switch k {
	case KindUserAgent:
		return "Your launch agents"
	case KindLoginItem:
		return "Login items"
	case KindBackground:
		return "Background items of applications"
	case KindGlobalAgent:
		return "Launch agents for all users"
	case KindGlobalDaemon:
		return "Launch daemons"
	default:
		return "Other"
	}
}

// Slug names the kind in JSON output.
func (k Kind) Slug() string {
	switch k {
	case KindUserAgent:
		return "user-agent"
	case KindLoginItem:
		return "login-item"
	case KindBackground:
		return "background-item"
	case KindGlobalAgent:
		return "global-agent"
	case KindGlobalDaemon:
		return "global-daemon"
	default:
		return "other"
	}
}

// Where says where items of the kind are defined.
func (k Kind) Where() string {
	switch k {
	case KindUserAgent:
		return "~/Library/LaunchAgents"
	case KindGlobalAgent:
		return "/Library/LaunchAgents"
	case KindGlobalDaemon:
		return "/Library/LaunchDaemons"
	case KindLoginItem, KindBackground:
		return "System Settings > General > Login Items & Extensions"
	default:
		return ""
	}
}

// launchdJob reports whether items of the kind are defined by a
// property list in a LaunchAgents or LaunchDaemons folder.
func (k Kind) launchdJob() bool {
	return k == KindUserAgent || k == KindGlobalAgent || k == KindGlobalDaemon
}

// Item is one thing that starts by itself.
type Item struct {
	Kind Kind
	// Label is the launchd label of a job, and the name of a login
	// item. It is safe to print.
	Label string
	// Path is the property list of a job, and the application or
	// helper of a login item.
	Path string
	// Job is what the property list says. Zero for login items.
	Job Job
	// Program is the executable, as the item names it.
	Program string
	// Gone is the path of the program or script the item would run
	// and that no longer exists; GoneWhat says which of the two.
	Gone     string
	GoneWhat string
	// Signer is the code signature of the program.
	Signer launchd.Signature
	// Developer and TeamID say who made it: from the signature, or
	// from what macOS recorded about the item.
	Developer string
	TeamID    string
	// Unverified tells that the name and the team are what the code
	// signature says and nothing more: codesign displays them, and
	// nobody checked them. It is said wherever the name is shown.
	Unverified bool
	// Recorded tells that the name and the team are what macOS wrote
	// into its store of background items. broom read them there and
	// checked nothing either: that, too, is said wherever the name is
	// shown, so that no name passes for one broom vouches for.
	Recorded bool
	// Owner is the application the item belongs to: "Docker".
	Owner string
	// Script is the script a job hands to an interpreter. Its
	// signature says who made the interpreter, not who wrote the
	// script.
	Script string
	// State is what launchd says about the job right now.
	State launchd.State
	// Disabled tells that launchd is told not to load the job
	// (launchctl disable). This is what broom switches.
	Disabled bool
	// InSettings tells that the item is listed in System Settings,
	// and SettingsOff that its switch there is off.
	InSettings  bool
	SettingsOff bool
	// Excluded tells that the user's configuration excludes the
	// property list: broom leaves it alone.
	Excluded bool
	// Problem says why the property list could not be understood.
	Problem string
	// Empty tells that the property list is a file that defines
	// nothing: no bytes, or a dictionary without a key. launchd
	// ignores such a file. State is then what launchd says about a
	// job named like the file, the only name there is to ask by.
	Empty bool
	// Link is where the property list points when it is a symbolic
	// link. What a link leads to is read to be shown, when it is a
	// regular file, and never acted on.
	Link string
	// Names is the number of names the property list has in the
	// filesystem: more than one means hard links. A file of the user
	// that is also somewhere else under another name is not treated
	// as the user's own: it may be the property list of another
	// service, and what is done to it here is done to that one.
	Names uint64
	// Rivals are the other files that define the same label. launchd
	// keeps one service per label, and a launchctl command names a
	// label, not a file: with a rival, a command meant for this file
	// could act on the other one.
	Rivals []string
	// Foreign is the file the service loaded under this label really
	// comes from, when that is not this file; Unsourced tells that a
	// service is loaded under the label and launchd does not say from
	// which file. Either way State describes this file: not loaded.
	Foreign   string
	Unsourced bool
	// Session is the launchd domain the agent is loaded in when that
	// is not the graphical session: "user/501", the background
	// session, which broom reads and does not change.
	Session string
	// Stamp and Size identify the property list of a user agent for
	// the engine.
	Stamp core.Stamp
	Size  int64
	// actionable is the raw label, set only when it can stand in a
	// launchctl target.
	actionable string
	// named is the file name of an empty property list without its
	// extension, set only when it can stand in a launchctl target.
	named string
}

// Broken reports whether the item would run something that is gone.
func (it Item) Broken() bool { return it.Gone != "" }

// HardLinked reports whether the property list of a user's agent has
// another name somewhere.
func (it Item) HardLinked() bool { return it.Kind == KindUserAgent && it.Names > 1 }

// Clash reports whether the label of the item belongs, or may belong,
// to a service this file does not define.
func (it Item) Clash() bool { return len(it.Rivals) > 0 || it.Foreign != "" || it.Unsourced }

// Standing is the one word that says how an item stands, and how
// loudly to say it.
type Standing struct {
	Word string
	Tone ui.Tone
}

// Standings an item can have.
const (
	wordUnreadable  = "unreadable"
	wordEmpty       = "empty"
	wordClash       = "label clash"
	wordHardLink    = "hard link"
	wordBroken      = "broken"
	wordDisabled    = "disabled"
	wordSettingsOff = "off in Settings"
	wordRunning     = "running"
	wordLoaded      = "loaded"
	wordNotLoaded   = "not loaded"
	wordUnknown     = "state unknown"
	wordOn          = "on"
)

// Standing sums the item up. What stops it from running comes first.
func (it Item) Standing() Standing {
	switch {
	case it.Problem != "":
		return Standing{wordUnreadable, ui.ToneBad}
	case it.Empty:
		return Standing{wordEmpty, ui.ToneWarn}
	case it.Clash():
		return Standing{wordClash, ui.ToneBad}
	case it.HardLinked():
		return Standing{wordHardLink, ui.ToneWarn}
	case it.Broken():
		return Standing{wordBroken, ui.ToneBad}
	case it.Disabled:
		return Standing{wordDisabled, ui.ToneWarn}
	case it.SettingsOff:
		return Standing{wordSettingsOff, ui.ToneWarn}
	case it.State.Running:
		return Standing{wordRunning, ui.ToneMuted}
	case it.State.Loaded:
		return Standing{wordLoaded, ui.ToneMuted}
	case it.State.Known:
		return Standing{wordNotLoaded, ui.ToneMuted}
	case it.Kind == KindLoginItem:
		return Standing{wordOn, ui.ToneMuted}
	default:
		return Standing{wordUnknown, ui.ToneMuted}
	}
}

// Where a name comes from, said after it. broom verifies no name
// itself, so every name carries one of the two.
const (
	// notVerified marks a name taken from a code signature.
	notVerified = "not verified"
	// recordedByMacOS marks a name taken from the background items
	// store of macOS.
	recordedByMacOS = "recorded by macOS"
)

// Where the developer and the team of an item come from, as the JSON
// output names it.
const (
	// SourceSignature: the code signature of the program says so.
	SourceSignature = "code_signature"
	// SourceStore: macOS recorded it in its background items store.
	SourceStore = "macos_record"
)

// MakerSource says where Developer and TeamID come from, or "" when
// nobody is named. Whatever it says, broom did not verify the name. A
// name the signature gave counts as the signature's even when the
// store has one too: of the two it is the one anybody can forge.
func (it Item) MakerSource() string {
	switch {
	case it.Developer == "" && it.TeamID == "":
		return ""
	case it.Unverified:
		return SourceSignature
	case it.Recorded:
		return SourceStore
	default:
		return ""
	}
}

// Maker says who made the item, as far as it is known.
func (it Item) Maker() string {
	// Where a name comes from is said wherever it is shown.
	unverified := ""

	switch it.MakerSource() {
	case SourceSignature:
		unverified = ", " + notVerified
	case SourceStore:
		unverified = ", " + recordedByMacOS
	}

	switch {
	case it.Script != "":
		return "a script, run by " + printable(clip(filepath.Base(it.Program), maxName))
	case it.Developer != "" && it.TeamID != "":
		return it.Developer + " (" + it.TeamID + ")" + unverified
	case it.Developer != "":
		return it.Developer + unverified
	case it.TeamID != "":
		return "team " + it.TeamID + unverified
	case it.Signer.Status == launchd.SignUnsigned:
		return "unsigned"
	case it.Signer.Status == launchd.SignSigned && !it.Signer.Adhoc && !it.Signer.Issued():
		return "unknown: signed with a certificate Apple did not issue"
	case it.Signer.Adhoc:
		return "signed ad hoc, by nobody in particular"
	default:
		return "unknown"
	}
}

// Inventory is everything a scan found.
type Inventory struct {
	Items []Item
	// SystemAgents and SystemDaemons count Apple's own jobs under
	// /System. They are part of macOS and are not listed.
	SystemAgents, SystemDaemons int
	// Notes say what could not be read.
	Notes []string
}

// Count returns the number of items of a kind.
func (inv Inventory) Count(kind Kind) int {
	n := 0

	for i := range inv.Items {
		if inv.Items[i].Kind == kind {
			n++
		}
	}

	return n
}

// scanner holds what one scan works with.
type scanner struct {
	e      env.Env
	cfg    config.Config
	client *launchd.Client
	emit   func(ui.ScanEvent)

	guiOff, systemOff map[string]bool
	settings          map[string]btmRecord // legacy records by property list path
	census            census
	signatures        map[string]launchd.Signature
	links             *fsscan.Links

	done, total int
}

// folder is one place property lists are read from.
type folder struct {
	kind Kind
	path string
	// domain is where launchd loads the jobs of the folder.
	domain string
	// lists are the property lists found in it.
	lists []string
}

// scan takes the inventory. It changes nothing: it reads property
// lists, the background items store, and asks launchd and codesign.
func scan(
	ctx context.Context, e env.Env, cfg config.Config, client *launchd.Client, emit func(ui.ScanEvent),
) (Inventory, error) {
	s := &scanner{
		e: e, cfg: cfg, client: client, emit: emit,
		settings:   make(map[string]btmRecord),
		signatures: make(map[string]launchd.Signature),
		links:      fsscan.NewLinks(),
	}

	var inv Inventory

	folders := []folder{
		{kind: KindUserAgent, path: e.HomePath("Library", "LaunchAgents"), domain: client.GUIDomain()},
		{kind: KindGlobalAgent, path: e.SysPath("Library", "LaunchAgents"), domain: client.GUIDomain()},
		{kind: KindGlobalDaemon, path: e.SysPath("Library", "LaunchDaemons"), domain: launchd.SystemDomain},
	}

	for i := range folders {
		var note string

		folders[i].lists, note = propertyLists(folders[i].path)
		if note != "" {
			inv.Notes = append(inv.Notes, e.Tilde(folders[i].path)+": "+note)
		}

		s.total += len(folders[i].lists)
	}

	extra := s.prepare(ctx, &inv)

	for _, f := range folders {
		for _, path := range f.lists {
			if err := ctx.Err(); err != nil {
				return Inventory{}, err
			}

			inv.Items = append(inv.Items, s.job(ctx, f, path))
		}
	}

	for _, item := range extra {
		if err := ctx.Err(); err != nil {
			return Inventory{}, err
		}

		inv.Items = append(inv.Items, s.finish(ctx, item))
	}

	slices.SortStableFunc(inv.Items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)))
	})

	s.rivals(inv.Items)

	inv.SystemAgents = len(first(propertyLists(e.SysPath("System", "Library", "LaunchAgents"))))
	inv.SystemDaemons = len(first(propertyLists(e.SysPath("System", "Library", "LaunchDaemons"))))

	return inv, ctx.Err()
}

// rivals notes, for each of the user's agents, who else defines its
// label.
func (s *scanner) rivals(items []Item) {
	for i := range items {
		if item := &items[i]; item.Kind == KindUserAgent && item.actionable != "" {
			item.Rivals = s.census.rivals(item.actionable, item.Path)
		}
	}
}

// prepare reads what the jobs are compared with: the background
// items store and the lists of disabled jobs. What cannot be read
// becomes a note, and the scan goes on without it. It returns the
// items only the store knows.
func (s *scanner) prepare(ctx context.Context, inv *Inventory) []Item {
	store, err := s.readStore(ctx)
	if err != nil {
		inv.Notes = append(inv.Notes, "Login items could not be read ("+err.Error()+
			"). See them in System Settings > General > Login Items & Extensions.")
	}

	extra := s.storeItems(store)
	s.total += len(extra)

	s.census = takeCensus(s.e, store)

	// Without this list a disabled job only looks not loaded.
	s.guiOff, err = s.client.Disabled(ctx, s.client.GUIDomain())
	if err != nil && ctx.Err() == nil {
		inv.Notes = append(inv.Notes, "launchd could not be asked which jobs are disabled ("+err.Error()+").")
	}

	s.systemOff, _ = s.client.Disabled(ctx, launchd.SystemDomain)

	return extra
}

func first[T, U any](v T, _ U) T { return v }

// step reports one unit of progress.
func (s *scanner) step(current string) {
	s.done++
	s.emit(ui.ScanEvent{Done: s.done, Total: s.total, Current: current})
}

// propertyLists returns the property lists directly inside a folder,
// in name order, and a note when the folder could not be read. A
// folder that is not there has none; one that is a symbolic link is
// not entered.
func propertyLists(dir string) ([]string, string) {
	info, err := os.Lstat(dir)

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, ""
	case err != nil:
		return nil, unreadable(err)
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, "is a symbolic link and was not entered"
	case !info.IsDir():
		return nil, ""
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, unreadable(err)
	}

	var paths []string

	for _, entry := range entries {
		// launchd loads *.plist files and nothing else.
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".plist") || strings.HasPrefix(entry.Name(), ".") {
			continue
		}

		paths = append(paths, filepath.Join(dir, entry.Name()))
	}

	return paths, ""
}

func unreadable(err error) string {
	if fsscan.Denied(err) {
		return "could not be read. " + core.FullDiskAccessHint
	}

	return "could not be read (" + err.Error() + ")"
}

// realPath maps a path named by a property list or by the store onto
// the filesystem of the environment: itself on the real machine,
// below the root in a sandbox.
func realPath(e env.Env, path string) string {
	if e.Root == "/" || path == "" {
		return path
	}

	return filepath.Join(e.Root, path)
}

func (s *scanner) real(path string) string { return realPath(s.e, path) }

// gone reports whether nothing is at the path. A path on another
// volume is never called gone, and neither is one that leads there
// through a link: the volume may just not be mounted. Nor is one
// that cannot be looked at.
func gone(e env.Env, path string) bool {
	if !filepath.IsAbs(path) || len(path) > maxPath || strings.HasPrefix(path, volumesPrefix) {
		return false
	}

	location := realPath(e, path)

	_, err := os.Stat(location)

	return errors.Is(err, fs.ErrNotExist) && !leadsToVolume(e, location)
}

// volumesPrefix is where other volumes are mounted.
const volumesPrefix = "/Volumes/"

// leadsToVolume reports whether a path that does not exist passes
// through a symbolic link whose target lies on another volume: what
// is missing then is the volume, not necessarily the program.
func leadsToVolume(e env.Env, location string) bool {
	const hops = 40 // more links than any real path has

	volumes := e.SysPath("Volumes") + string(filepath.Separator)

	for range hops {
		next, linked := followFirstLink(location)
		if !linked {
			return false
		}

		if strings.HasPrefix(next, volumes) || strings.HasPrefix(next, volumesPrefix) {
			return true
		}

		location = next
	}

	return false
}

// followFirstLink walks a path from the root and, at the first
// component that is a symbolic link, returns the path with the link
// replaced by its target. It reports false when the walk meets no
// link before it ends or meets something that is not there.
func followFirstLink(location string) (string, bool) {
	walked := string(filepath.Separator)
	parts := strings.Split(strings.Trim(filepath.Clean(location), "/"), "/")

	for i, part := range parts {
		next := filepath.Join(walked, part)

		info, err := os.Lstat(next)
		if err != nil {
			return "", false
		}

		if info.Mode()&fs.ModeSymlink == 0 {
			walked = next

			continue
		}

		target, err := os.Readlink(next)
		if err != nil {
			return "", false
		}

		if !filepath.IsAbs(target) {
			target = filepath.Join(walked, target)
		}

		return filepath.Join(append([]string{target}, parts[i+1:]...)...), true
	}

	return "", false
}

// sameFile reports whether two paths are one name of one file: the
// same path once links on the way are resolved. The same inode is
// not enough: a hard link is another name of the same inode, and the
// file broom would act on under one name is launchd's under the
// other. The inode decides only for a file that has a single name,
// where two spellings (letter case, on a volume that ignores it) can
// only be that one name.
func sameFile(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}

	resolvedA, errA := filepath.EvalSymlinks(a)
	resolvedB, errB := filepath.EvalSymlinks(b)

	if errA != nil || errB != nil {
		return false
	}

	if resolvedA == resolvedB {
		return true
	}

	one, err := os.Stat(resolvedA)
	if err != nil {
		return false
	}

	other, err := os.Stat(resolvedB)

	return err == nil && os.SameFile(one, other) && names(one) == 1
}

// names is the number of names a file has: its hard link count.
func names(info fs.FileInfo) uint64 {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 1
	}

	return uint64(st.Nlink) //nolint:unconvert,nolintlint // uint16 on Darwin, uint64 on Linux
}

// origin tells what a service that launchd has under a label has to
// do with the file that claims the label. Loaded from this file: the
// state is the file's. Loaded from another file: this file is not
// loaded, and the other one is named. Loaded, and launchd does not
// say from where: nothing is known about this file.
func origin(st launchd.State, path string) (launchd.State, string, bool) {
	switch {
	case !st.Loaded:
		return st, "", false
	case st.Path == "":
		return launchd.State{}, "", true
	case sameFile(st.Path, path):
		return st, "", false
	default:
		return launchd.State{Known: true}, st.Path, false
	}
}

// job describes the launchd job a property list defines.
func (s *scanner) job(ctx context.Context, f folder, path string) Item {
	item := s.file(ctx, f, path)

	defer func() { s.step(item.Label) }()

	// A name that cannot be shown as it is cannot be confirmed as it
	// is: the command on screen would not be the command that runs.
	if printable(path) != path {
		item.Problem = "its file name has characters that cannot be shown"

		return item
	}

	job, err := readJob(path)
	if err != nil {
		item.Problem = problem(err)

		return item
	}

	item.Job = job
	item.Program = job.Executable()

	switch {
	case job.Empty:
		return s.empty(ctx, f, item)
	case job.Label == "":
		item.Problem = "the property list has no Label"

		return item
	case !launchd.ValidLabel(job.Label):
		item.Label = printable(clip(job.Label, maxName))
		item.Problem = "its label cannot be used in a launchctl command"

		return item
	}

	item.Label, item.actionable = job.Label, job.Label

	off := s.guiOff
	if f.domain == launchd.SystemDomain {
		off = s.systemOff
	}

	item.Disabled = off[job.Label]
	item.State, item.Foreign, item.Unsourced = origin(
		s.client.State(ctx, launchd.Target(f.domain, job.Label)), path)

	// An agent limited to the background session is loaded there, not
	// in the graphical one.
	if f.kind == KindUserAgent && !item.State.Loaded && !item.Clash() {
		state, foreign, unsourced := origin(
			s.client.State(ctx, launchd.Target(s.client.UserDomain(), job.Label)), path)

		if state.Loaded || foreign != "" || unsourced {
			item.State, item.Foreign, item.Unsourced = state, foreign, unsourced
			item.Session = s.client.UserDomain()
		}
	}

	item.Gone, item.GoneWhat = missing(s.e, job)
	item.Script = script(job)

	return s.sign(ctx, item)
}

// empty describes a property list that defines nothing. It has no
// label; the only name launchd could know a job of it by is the name
// of the file, so that is what launchd is asked about, in both
// sessions of the user.
func (s *scanner) empty(ctx context.Context, f folder, item Item) Item {
	item.Empty = true

	name := strings.TrimSuffix(filepath.Base(item.Path), ".plist")
	if !launchd.ValidLabel(name) {
		return item
	}

	item.named = name
	item.State = s.client.State(ctx, launchd.Target(f.domain, name))

	if f.kind == KindUserAgent && item.State.Known && !item.State.Loaded {
		if state := s.client.State(ctx, launchd.Target(s.client.UserDomain(), name)); state.Loaded {
			item.State, item.Session = state, s.client.UserDomain()
		}
	}

	return item
}

// file describes a property list as a file, before it is read: where
// it is, whether it is a link, what the engine needs to know it
// again, and what System Settings says about it. Until the property
// list gives a label, the file name stands for it.
func (s *scanner) file(ctx context.Context, f folder, path string) Item {
	item := Item{Kind: f.kind, Path: path, Label: printable(strings.TrimSuffix(filepath.Base(path), ".plist"))}

	if info, err := os.Lstat(path); err == nil {
		item.Names = names(info)

		if info.Mode()&fs.ModeSymlink != 0 {
			item.Link, _ = os.Readlink(path)
			item.Link = printable(item.Link)
		}
	}

	if f.kind == KindUserAgent {
		item.Excluded = s.cfg.Excludes(path)
		item.Stamp, _ = safedelete.Stamp(path)

		if usage, err := fsscan.Measure(ctx, path, s.links); err == nil {
			item.Size = usage.Bytes
		}
	}

	if rec, ok := s.settings[path]; ok {
		item.InSettings, item.SettingsOff = true, !rec.allowed()
		item.Developer, item.TeamID, item.Recorded = rec.Developer, rec.TeamID, true
	}

	return item
}

// problem says why a property list was not read.
func problem(err error) string {
	switch {
	case errors.Is(err, errTwice):
		return "the property list " + err.Error() + ", and readers disagree about which one counts"
	case errors.Is(err, fs.ErrNotExist):
		return "a symbolic link to nothing"
	case errors.Is(err, plist.ErrSymlink):
		return "a symbolic link, which broom does not follow"
	case errors.Is(err, plist.ErrNotRegular):
		return "a named pipe, a device or a socket, not a file: it is never read"
	case errors.Is(err, plist.ErrTooLarge):
		return "too large to be a launchd property list"
	case errors.Is(err, plist.ErrLimit):
		return "nested too deep or holding too much to be a launchd property list"
	case fsscan.Denied(err):
		return "the property list cannot be read (no access)"
	default:
		return "the property list cannot be understood"
	}
}

// interpreters are programs that run a script named by their first
// argument. An agent whose script is gone is as broken as one whose
// program is gone.
var interpreters = []string{
	"sh", "bash", "zsh", "dash", "ksh", "python", "python3", "ruby", "perl", "osascript", "node",
}

// script returns the script a job hands to an interpreter as its
// first argument, when it names one by full path.
func script(job Job) string {
	if len(job.Arguments) > 1 && slices.Contains(interpreters, filepath.Base(job.Executable())) {
		if path := job.Arguments[1]; filepath.IsAbs(path) {
			return path
		}
	}

	return ""
}

// missing finds what a job would run and is no longer there: its
// program or, for a job that hands a script to an interpreter, the
// script.
func missing(e env.Env, job Job) (string, string) {
	if exe := job.Executable(); gone(e, exe) {
		return exe, goneProgram
	}

	if path := script(job); path != "" && gone(e, path) {
		return path, goneScript
	}

	return "", ""
}

// What can be gone.
const (
	goneProgram     = "program"
	goneScript      = "script"
	goneApplication = "application"
)

// sign asks who signed the item's program and which application it
// sits in.
func (s *scanner) sign(ctx context.Context, item Item) Item {
	// A program named by more than a path can hold is not a path:
	// there is nothing to ask codesign about.
	exe := item.Program
	if exe == "" || len(exe) > maxPath || !filepath.IsAbs(exe) ||
		item.GoneWhat == goneProgram || item.GoneWhat == goneApplication {
		return item
	}

	sig, ok := s.signatures[exe]
	if !ok {
		// codesign opens what it is given: a program that is a named
		// pipe or a device would keep it waiting.
		if info, err := os.Stat(s.real(exe)); err == nil && (info.Mode().IsRegular() || info.IsDir()) {
			sig = s.client.Signature(ctx, s.real(exe))
		}

		s.signatures[exe] = sig
	}

	item.Signer = sig

	// For a script the signature is the interpreter's: it says
	// nothing about who made the item. And a name counts only when
	// the chain of certificates is one Apple issues.
	if item.Script == "" {
		if name := sig.Developer(); name != "" {
			item.Developer, item.Unverified = printable(clip(name, maxName)), true
		}

		if team := sig.Team(); team != "" {
			item.TeamID, item.Unverified = printable(clip(team, maxName)), true
		}
	}

	if item.Owner == "" {
		item.Owner = application(exe)
	}

	return item
}

// application returns the name of the outermost application bundle a
// path lies in: "Docker" for /Applications/Docker.app/Contents/...
func application(path string) string {
	for part := range strings.SplitSeq(path, "/") {
		if name, ok := strings.CutSuffix(part, ".app"); ok && name != "" {
			return printable(name)
		}
	}

	return ""
}

// loadStore reads the background items store of the user.
func loadStore(ctx context.Context, e env.Env, client *launchd.Client) (btmStore, error) {
	uuid, err := client.UserUUID(ctx)
	if err != nil {
		return btmStore{}, fmt.Errorf("the user's identifier is not known: %w", err)
	}

	return readBTM(btmDir(e), uuid)
}

// readStore reads the background items store and remembers what it
// says about the jobs defined by property lists.
func (s *scanner) readStore(ctx context.Context) (btmStore, error) {
	store, err := loadStore(ctx, s.e, s.client)
	if err != nil {
		return btmStore{}, err
	}

	for _, rec := range store.Records {
		if path := rec.path(); rec.is(btmLegacy) && path != "" {
			s.settings[s.real(path)] = rec
		}
	}

	return store, nil
}

// storeItems returns the items only the store knows: applications
// and helpers that open at login, and agents and daemons that live
// inside an application. Items that are not registered to start are
// left out, and so is everything defined by a property list in a
// LaunchAgents or LaunchDaemons folder: those are read from there.
func (s *scanner) storeItems(store btmStore) []Item {
	byID := make(map[string]btmRecord, len(store.Records))
	for _, rec := range store.Records {
		byID[rec.Identifier] = rec
	}

	var items []Item

	seen := make(map[string]bool)

	for _, rec := range store.Records {
		if !rec.enabled() || rec.is(btmLegacy) || seen[rec.Identifier] {
			continue
		}

		var kind Kind

		switch {
		case rec.is(btmAgent), rec.is(btmDaemon):
			kind = KindBackground
		case rec.is(btmApp), rec.is(btmLoginItem):
			kind = KindLoginItem
		default:
			continue
		}

		seen[rec.Identifier] = true

		item := Item{
			Kind: kind, Label: cmp.Or(rec.Name, rec.BundleID, rec.Identifier),
			Developer: rec.Developer, TeamID: rec.TeamID, Recorded: true,
			InSettings: true, SettingsOff: !rec.allowed(),
			Program: rec.Executable,
		}

		container, contained := byID[rec.Container]
		item.Path = location(rec, container)

		if contained {
			item.Owner = cmp.Or(container.Name, application(container.path()))
		}

		if kind == KindBackground {
			// The identifier is the type and the launchd label: "8.com.example.agent".
			if _, label, ok := strings.Cut(rec.Identifier, "."); ok && launchd.ValidLabel(label) {
				item.Label, item.actionable = label, label
			}
		}

		items = append(items, item)
	}

	return items
}

// location is where a record's item lives: its own file URL, or its
// path inside the application that contains it.
func location(rec, container btmRecord) string {
	if path := rec.path(); path != "" {
		return path
	}

	base := container.path()
	if base == "" || rec.URL == "" {
		return ""
	}

	rel, err := url.PathUnescape(rec.URL)
	if err != nil {
		return ""
	}

	return filepath.Join(base, rel)
}

// finish completes an item of the store: is it still there, is it
// loaded, who signed it.
func (s *scanner) finish(ctx context.Context, item Item) Item {
	defer s.step(item.Label)

	if item.Path != "" && gone(s.e, item.Path) {
		item.Gone, item.GoneWhat = item.Path, goneApplication
	}

	if item.Kind == KindBackground && item.actionable != "" {
		// Agents live in the user's session, daemons in the system
		// domain; the store does not say which, so ask both.
		item.State = s.client.State(ctx, launchd.Target(s.client.GUIDomain(), item.actionable))
		if !item.State.Loaded {
			if st := s.client.State(ctx, launchd.Target(launchd.SystemDomain, item.actionable)); st.Loaded {
				item.State = st
			}
		}
	}

	item.Path = s.real(item.Path)

	return s.sign(ctx, item)
}
