package uninstall

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/core"
)

// Identifiers of the module and of its rules. Every application gets
// a rule of its own, named after its bundle identifier; the two below
// stand for no application.
const (
	// ModuleID is the identifier of the uninstaller.
	ModuleID = "uninstall"

	rulePrefix = "uninstall-"
	// orphansID is the rule of leftovers whose application is gone.
	orphansID = rulePrefix + "orphans"
	// adminID is the rule of everything that needs administrator
	// rights. It is never executed.
	adminID = rulePrefix + "needs-admin"
)

// Categories, in display order.
const (
	catApps    = "Applications"
	catAdmin   = "Needs administrator rights, not removed"
	catOrphans = "Leftovers of removed applications"
)

// state says what happens to an item.
type state int

const (
	// stateGoes: the item may go; its rule declares it.
	stateGoes state = iota
	// stateKept: listed, and stays: another application shares it, or
	// the application itself cannot go.
	stateKept
	// stateInUse: stays, because the application or the agent runs.
	stateInUse
	// stateAdmin: needs administrator rights.
	stateAdmin
	// stateDenied: a folder that could not be read.
	stateDenied
)

// item is one entry a scan reports, before it is measured.
type item struct {
	path string
	// label names it on screen: "Caches/com.example.editor".
	label string
	// why says how it was matched.
	why string
	// hold says why it stays, when it does.
	hold  string
	state state
	// ruleID is the rule the finding is reported under.
	ruleID string
	// user is who uses it right now, for stateInUse.
	user string
	// id is the bundle identifier an orphan is named after.
	id string
	// bundle is set for the application itself.
	bundle bool
	// home is the bundle of the application the item belongs to, and
	// owner describes that application to the process list. Orphans
	// have neither.
	home  string
	owner core.App
	// agent is the label of the launch agent a property list defines.
	agent string
	// stays says in a word or two why a listed item will not go.
	stays string
	// receipt is set for what only the receipt of a package names: it
	// is listed, and no rule ever declares it.
	receipt bool
	// cask is set for the record of a Homebrew cask whose application
	// broom did not find: listed with the leftovers of removed
	// applications, and left to Homebrew. unsure is set when broom cannot
	// tell whether that application is installed (survey.orphanCasks).
	cask   bool
	unsure bool
}

// note is the remark shown with the finding.
func (it item) note() string {
	return strings.TrimSpace(it.why + " " + it.hold)
}

// plan is what a scan reports: the items, and the rules that declare
// those of them that may go.
type plan struct {
	rules []core.Rule
	items []item
}

// What the texts below repeat.
const (
	holdAdmin = "It is in a system-wide folder, which needs administrator rights. broom does not use them."
	holdStays = "It stays as long as the application stays."
	lossApp   = "Settings, sign-ins and data stored in these folders go with it."
	lossGone  = "If one of these applications is only installed where broom does not look, it loses its settings and data."
)

// appItems lists what belongs to an application: the bundle first,
// then what it left in the Library, then what needs administrator
// rights.
func (s *survey) appItems(a *app) []item {
	bundle := item{
		path: a.path, label: a.file(), ruleID: a.ruleID, bundle: true, home: a.path, owner: a.owner(),
		why: s.bundleWhy(a),
	}

	switch a.block {
	case blockNone:
	case blockLocked:
		bundle.state, bundle.ruleID, bundle.hold = stateAdmin, adminID, a.reason
	case blockRunning:
		bundle.state, bundle.user, bundle.hold = stateInUse, a.running, a.reason
	case blockFlagged:
		bundle.state, bundle.stays, bundle.hold = stateKept, "locked in Finder", a.reason
	case blockUnread:
		// Listed, so that it is known why it is passed over; nothing is
		// listed with it, because nothing can be told to be its own.
		bundle.state, bundle.stays, bundle.hold = stateKept, "Info.plist not read", a.reason

		return []item{bundle}
	case blockSystem, blockLink, blockConfig:
		return nil
	}

	items := []item{bundle}

	var admin []item

	for _, c := range s.claims {
		if !slices.Contains(c.owners, a) || s.cfg.Excludes(c.entry.path) {
			continue
		}

		it := s.leftover(a, c)
		if it.state == stateAdmin {
			admin = append(admin, it)
		} else {
			items = append(items, it)
		}
	}

	items, admin = s.installedWith(a, items, admin)

	if bundle.state == stateAdmin {
		// Keep what needs administrator rights together, at the end.
		return append(items[1:], append([]item{bundle}, admin...)...)
	}

	return append(items, admin...)
}

// installedWith adds what the installer of an application keeps of
// it: the record of its Homebrew cask, and what its package installed
// besides it, as the receipt says (listed, never declared). What is
// listed already, or lies inside what is, is not listed twice; an
// uninstaller of the vendor is named all the same.
func (s *survey) installedWith(a *app, items, admin []item) ([]item, []item) {
	for _, c := range a.casks {
		if !s.cfg.Excludes(c.record) {
			items = append(items, s.caskItem(a, c))
		}
	}

	listed := func(path string, within bool) bool {
		has := func(it item) bool {
			return strings.EqualFold(it.path, path) || (within && insideFold(path, it.path))
		}

		return slices.ContainsFunc(items, has) || slices.ContainsFunc(admin, has)
	}

	for _, it := range s.packageItems(a) {
		switch {
		case listed(it.path, it.stays != vendorStays) || s.cfg.Excludes(it.path) || s.ix.listed(it.path) ||
			s.othersOwn(a, it.path):
		case it.state == stateAdmin:
			admin = append(admin, it)
		default:
			items = append(items, it)
		}
	}

	return items, admin
}

// othersOwn reports whether a path is, or lies inside, what the
// leftover rules give to another application, or the record of a cask
// of another: a receipt never takes the place of what a rule finds.
func (s *survey) othersOwn(a *app, path string) bool {
	return slices.ContainsFunc(s.claims, func(c claim) bool {
		return !slices.Contains(c.owners, a) && (strings.EqualFold(c.entry.path, path) || insideFold(path, c.entry.path))
	}) || slices.ContainsFunc(s.casks, func(c *cask) bool {
		return !slices.Contains(a.casks, c) && strings.EqualFold(c.record, path)
	})
}

// leftover turns a claim into an item of the application.
func (s *survey) leftover(a *app, c claim) item {
	it := item{
		path: c.entry.path, label: c.entry.label(), why: c.why(), ruleID: a.ruleID,
		home: a.path, owner: a.owner(),
	}

	keep := func(stays, hold string) {
		it.state, it.stays, it.hold = stateKept, stays, hold
	}

	switch {
	case c.entry.loc.admin:
		it.state, it.ruleID, it.hold = stateAdmin, adminID, holdAdmin
	case a.block == blockRunning:
		it.state, it.user, it.hold = stateInUse, a.running, a.reason
	case a.block == blockLocked:
		keep("the application stays", holdStays+" broom cannot move the application itself; once it is gone, "+
			"this is offered under leftovers of removed applications.")
	case a.block == blockFlagged:
		keep("the application stays", holdStays+" The application is locked in Finder.")
	case c.doubt != "":
		keep("may be another application's", c.doubt)
	case len(c.owners) > 1:
		keep("shared", "Also belongs to "+others(c.owners, a)+", which stays installed: not removed.")
	case len(c.unsure) > 0:
		keep("may be shared", "Not every signature of "+others(c.unsure, a)+
			", of the same developer, could be read: it may use this as well. Not removed.")
	case len(a.copies) > 0:
		keep("another copy is installed", "Another copy of the application is at "+s.env.Tilde(a.copies[0])+
			" and may use this as well: not removed.")
	case c.entry.loc.agents:
		s.agentState(&it, c.entry)
	}

	return it
}

// agentState decides about the property list of a launch agent.
// Unloading an agent changes the state of the system, which broom
// does not do here: the list of an agent launchd has loaded stays,
// running or not, and so does one launchd could not be asked about.
// The same is asked again right before the move (see guard).
func (s *survey) agentState(it *item, en *entry) {
	label := en.stem
	if en.agent != nil && en.agent.Label != "" {
		label = en.agent.Label
	}

	it.agent = label

	pid, loaded := s.loaded[label]

	switch {
	case !s.loadedOK:
		it.state, it.stays = stateKept, "launchd could not be asked"
		it.hold = "broom could not ask launchd whether this launch agent is loaded, so it stays."
	case loaded:
		state := "loaded"
		if pid > 0 {
			state = fmt.Sprintf("running (process %d)", pid)
		}

		it.state, it.user = stateInUse, "the launch agent "+label
		it.hold = "launchd has the agent " + label + " " + state + ". Quit the application or switch it off " +
			"in the startup items first, then scan again."
	}
}

// appRule writes the rule of an application: it declares, folder by
// folder, exactly the entries that may go, and nothing else.
func (s *survey) appRule(a *app, items []item) core.Rule {
	description := a.name
	if a.version != "" {
		description += " " + a.version
	}

	if a.id != "" {
		description += " · " + a.id
	}

	description += " · " + s.env.Tilde(a.path) + "."

	if a.store {
		description += " From the App Store, which can install it again."
	}

	var b strings.Builder

	b.WriteString(description)

	for _, c := range a.casks {
		b.WriteString(" Installed with Homebrew as the cask " + c.token + ".")
		b.WriteString(s.recordExcluded(c))
	}

	for _, r := range s.packagesOf(a) {
		b.WriteString(" Installed by the package " + r.id + ".")
	}

	description = b.String()

	if a.block != blockNone {
		description += " " + a.reason
	}

	return core.Rule{
		ID: a.ruleID, Title: a.name, Description: description, Category: catApps,
		Risk: core.RiskCaution, Caution: lossApp, Disposal: core.DisposalTrash,
		Roots: declare(items, a.ruleID), Apps: []core.App{a.owner()},
	}
}

// adminRule is the rule of what needs administrator rights. The
// engine refuses every finding of it.
func adminRule(items []item) core.Rule {
	return core.Rule{
		ID: adminID, Title: "System-wide leftovers and locked applications", Category: catAdmin,
		Description: "What an application put where only an administrator may write, and applications " +
			"the user has no right to move. Listed, not removed.",
		Risk: core.RiskCaution, Caution: "broom does not use administrator rights: none of this is removed.",
		Disposal: core.DisposalTrash, RequiresAdmin: true, Roots: declare(items, adminID),
	}
}

// orphanRule is the rule of leftovers whose application is gone. With
// declared unset it covers nothing, so that the engine refuses all of
// them: that is the rule a scan hands out, because an orphan is a
// judgment about one entry. The interface declares the orphans it
// shows, and the command line the one whose path is named.
func orphanRule(items []item, declared bool) core.Rule {
	r := core.Rule{
		ID: orphansID, Title: "Leftovers of removed applications", Category: catOrphans,
		Description: "Settings, caches and data named after a bundle identifier that no installed application, " +
			"none of their helpers, nothing Spotlight knows and no command line tool has. " +
			"Taken one by one: in the interface, or by path with --path.",
		Risk: core.RiskCaution, Caution: lossGone, Disposal: core.DisposalTrash,
		// An orphan is named after the bundle identifier of the
		// application that left it, and that is all that is known of its
		// owner: there is no application here to name in Apps. The scan
		// leaves an entry alone while a process with that identifier
		// runs; the flow asks the same again right before its
		// confirmation, for an application started since (from a disk
		// image, where neither broom nor Spotlight looks), and it asks
		// by name only for a rule that says so.
		OwnerByName: true,
	}

	if declared {
		r.Roots = declare(items, orphansID)
	}

	return r
}

// declare builds the roots of a rule from the items that may go: one
// root per folder, with the names of its entries spelled out. The
// engine matches entries as patterns, so the names are escaped.
func declare(items []item, ruleID string) []core.Root {
	var roots []core.Root

	index := make(map[string]int)

	for _, it := range items {
		// What only a receipt names is never declared, whatever state
		// it is shown in: a receipt is a claim, not a reason to move.
		if it.ruleID != ruleID || it.receipt || it.cask || (it.state != stateGoes && it.state != stateAdmin) {
			continue
		}

		dir := filepath.Dir(it.path)

		i, seen := index[dir]
		if !seen {
			i = len(roots)
			index[dir] = i

			roots = append(roots, core.Root{Path: dir})
		}

		roots[i].Entries = append(roots[i].Entries, globEscape(filepath.Base(it.path)))
	}

	// The engine judges a path by the first root that holds it. A
	// folder inside another root (Preferences/ByHost inside
	// Preferences) therefore comes before the root around it.
	slices.SortStableFunc(roots, func(a, b core.Root) int {
		return cmp.Compare(strings.Count(b.Path, sep), strings.Count(a.Path, sep))
	})

	return roots
}

const sep = string(filepath.Separator)

// deniedItems reports the folders that could not be listed, so that
// what may have been missed there is not passed over in silence.
func (s *survey) deniedItems(ruleID string) []item {
	items := make([]item, 0, len(s.lib.denied))

	for _, loc := range s.lib.denied {
		if !loc.admin {
			items = append(items, item{path: loc.dir, label: loc.label, state: stateDenied, ruleID: ruleID})
		}
	}

	return items
}

// appPlan is what the screen of one application shows.
func (s *survey) appPlan(a *app) plan {
	items := s.appItems(a)

	// A rule that is switched off reports nothing, here as in a scan.
	if !s.cfg.Enabled(adminID) {
		items = slices.DeleteFunc(items, func(it item) bool { return it.ruleID == adminID })
	}

	items = append(items, s.deniedItems(a.ruleID)...)

	return plan{items: items, rules: []core.Rule{s.appRule(a, items), adminRule(items)}}
}

// orphanPlan is what the screen of the orphans shows.
func (s *survey) orphanPlan() plan {
	items := s.orphanItems()
	items = append(items, s.orphanCasks()...)
	items = append(items, s.deniedItems(orphansID)...)

	return plan{items: items, rules: []core.Rule{orphanRule(items, true)}}
}

// everything is what a whole scan reports: every application with
// what belongs to it, then what needs administrator rights, then the
// orphans. The orphans are listed and not declared.
func (s *survey) everything() plan {
	var (
		p     plan
		admin []item
	)

	// What several applications share is reported once, with the first
	// of them that reports it: a path is one finding. What only a
	// receipt names is not reported where any application's own rule
	// finds the same path, whichever application comes first; that rule
	// reports it. (othersOwn drops such an item before it gets here;
	// this holds the same for a whole scan, should anything else let one
	// through.)
	seen := make(map[string]bool)
	all := make([][]item, len(s.apps))

	for i, a := range s.apps {
		all[i] = s.appItems(a)

		for _, it := range all[i] {
			if !it.receipt {
				seen[it.path] = true
			}
		}
	}

	taken := make(map[string]bool)

	for i, a := range s.apps {
		if a.block == blockSystem || a.block == blockLink {
			continue // no rule: there is nothing broom could ever do
		}

		items := all[i]

		p.rules = append(p.rules, s.appRule(a, items))

		for _, it := range items {
			if taken[it.path] || (it.receipt && seen[it.path]) {
				continue
			}

			taken[it.path] = true

			if it.ruleID == adminID {
				admin = append(admin, it)
			} else {
				p.items = append(p.items, it)
			}
		}
	}

	var orphans []item

	// The two rules that stand for no application can be switched off
	// like any other: what they would report is then not looked for.
	// Rules, which asks nothing but the disk, has no use for them.
	if s.depth > onDisk && s.cfg.Enabled(orphansID) {
		orphans = slices.Concat(s.orphanItems(), s.orphanCasks(), s.deniedItems(orphansID))
	}

	if !s.cfg.Enabled(adminID) {
		admin = nil
	}

	p.rules = append(p.rules, adminRule(admin), orphanRule(orphans, false))
	p.items = append(append(p.items, admin...), orphans...)

	return p
}
