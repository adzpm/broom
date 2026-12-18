package uninstall

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
	"github.com/adzpm/broom/internal/safedelete"
)

// An installer package (.pkg) leaves a receipt: the list of the paths
// it installed, kept by macOS in its installer database and read with
// pkgutil, which needs no administrator rights to read. An application
// a package installed often came with more than its bundle (plug-ins
// in /Library, a daemon, a command in /usr/local), and the receipt is
// where that is written down.
//
// What a receipt says is the word of whoever built the package. broom
// shows it and acts on none of it: an entry of a receipt that lies in a
// system-wide folder is listed as needing administrator rights, one in
// the home folder as named only by the receipt, and no rule declares
// either. The receipt itself stays (pkgutil --forget needs an
// administrator), and broom says so.

// Limits of what is read of the installer database.
const (
	// maxPackageID bounds the identifier of a package.
	maxPackageID = 255
	// maxReceiptLine bounds one path of a receipt.
	maxReceiptLine = 4096
	// maxReceiptBytes bounds what pkgutil prints about one package; a
	// receipt longer than that is not read at all.
	maxReceiptBytes = 32 << 20
	// maxPackageEntries is how many entries of one package are listed;
	// the rest is counted.
	maxPackageEntries = 64
	// maxPkgutilFailures is how many times pkgutil may fail or hang
	// before the rest of the packages are not asked about.
	maxPkgutilFailures = 3
	// maxUninstallers is how many uninstallers of a vendor are named.
	maxUninstallers = 3
	// applePackages start the identifiers of Apple's own packages,
	// which are part of macOS and never shown.
	applePackages = "com.apple."
)

// receipt is what the installer database says about one package that
// installed an application.
type receipt struct {
	id string
	// bundles are the applications it lists, absolute: the bundles it
	// installed, as far as its receipt says.
	bundles []string
	// entries are the top-most entries of everything else it lists
	// that are there, are its own and are not inside an application:
	// what it put into place besides its applications.
	entries []string
	// more counts the entries beyond those listed.
	more int
	// hidden counts the paths it names inside a tree broom never
	// enters (~/.ssh, the system): they are neither looked at nor
	// shown.
	hidden int
	// uninstallers are what it installed that is named like an
	// uninstaller: the vendor's own way out.
	uninstallers []string
}

// packageID is the shape of a package identifier broom asks pkgutil
// about: nothing that could be taken for an option, no space, no
// control character, no path.
var packageID = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._+@-]*$`)

// parsePackages reads what pkgutil --pkgs prints: one identifier a
// line. Apple's own and what does not look like an identifier are
// left out.
func parsePackages(out []byte) []string {
	var ids []string

	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(nil, maxReceiptLine)

	for sc.Scan() {
		id := strings.TrimSpace(sc.Text())
		if len(id) > maxPackageID || !packageID.MatchString(id) || hasPrefixFold(id, applePackages) ||
			slices.Contains(ids, id) {
			continue
		}

		ids = append(ids, id)
	}

	return ids
}

// packageInfo is what pkgutil --pkg-info-plist says of a package.
type packageInfo struct {
	volume, location string
}

// parsePackageInfo reads the property list pkgutil --pkg-info-plist
// prints, with the bounded reader.
func parsePackageInfo(out []byte) (packageInfo, bool) {
	dict, err := plist.DecodeDict(out, plist.Limits{Size: maxPlist, Depth: maxPlistDepth, Nodes: maxPlistValues})
	if err != nil {
		return packageInfo{}, false
	}

	info := packageInfo{volume: text(dict, "volume"), location: text(dict, "install-location")}

	return info, info.volume != ""
}

// receiptPaths turns what pkgutil --files prints into absolute paths
// below the root of the environment: each line is relative to where
// the package was installed. A line that climbs out with "..", that is
// empty or too long, or that would land outside the root is dropped.
func receiptPaths(e env.Env, info packageInfo, out []byte) ([]string, bool) {
	base := filepath.Join(e.Root, info.volume, info.location)
	if base != e.Root && !inside(base, e.Root) {
		return nil, false
	}

	var paths []string

	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(nil, maxReceiptLine)

	for sc.Scan() {
		line := sc.Text()
		if line == "" || slices.Contains(strings.Split(line, "/"), "..") || strings.ContainsRune(line, 0) {
			continue
		}

		path := filepath.Join(base, line)
		if inside(path, e.Root) {
			paths = append(paths, path)
		}
	}

	return paths, sc.Err() == nil
}

// readReceipts reads the receipts of every package that is not Apple's
// and lists an application: one pkgutil to list them, then for each
// its information and its paths, several at a time. The receipts of
// packages that list no application are read and let go.
func readReceipts(ctx context.Context, f facts, e env.Env) ([]receipt, bool) {
	out, ok := f.packages(ctx)
	if !ok {
		return nil, false
	}

	ids := parsePackages(out)
	found := make([]*receipt, len(ids))
	jobs := make(chan int)
	look := newLooker(e)

	// A pkgutil that fails, or hangs until its time is up, again and
	// again is not asked about the rest: the answer is then none.
	ctx, giveUp := context.WithCancel(ctx)
	defer giveUp()

	var (
		wg       sync.WaitGroup
		failures atomic.Int64
	)

	for range min(maxWorkers, runtime.NumCPU()) {
		wg.Go(func() {
			for i := range jobs {
				// Given up: the jobs still handed out are not asked
				// about. The feeder may hand out a few more after that,
				// as select picks among ready cases at random.
				if ctx.Err() != nil {
					continue
				}

				r, ok := readReceipt(ctx, f, e, look, ids[i])
				found[i] = r

				if !ok && failures.Add(1) >= maxPkgutilFailures {
					giveUp()
				}
			}
		})
	}

feed:
	for i := range ids {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}

	close(jobs)
	wg.Wait()

	if ctx.Err() != nil || failures.Load() >= maxPkgutilFailures {
		return nil, false
	}

	var receipts []receipt

	for _, r := range found {
		if r != nil {
			receipts = append(receipts, *r)
		}
	}

	return receipts, true
}

// readReceipt reads one package. It returns nil for one that lists no
// application, is on another volume, or could not be read; and false
// when pkgutil gave no answer.
func readReceipt(ctx context.Context, f facts, e env.Env, look *looker, id string) (*receipt, bool) {
	out, ok := f.packageInfo(ctx, id)
	if !ok {
		return nil, false
	}

	info, ok := parsePackageInfo(out)
	if !ok || info.volume != "/" {
		return nil, true
	}

	out, ok = f.packageFiles(ctx, id)
	if !ok {
		return nil, false
	}

	paths, ok := receiptPaths(e, info, out)
	if !ok {
		return nil, true
	}

	r := &receipt{id: id, bundles: bundlesOf(paths)}
	if len(r.bundles) == 0 {
		return nil, true
	}

	// What lies in a tree nothing may enter is counted and not looked
	// at: a receipt does not make broom stat a key in ~/.ssh.
	paths = slices.DeleteFunc(paths, func(p string) bool {
		if look.sealed(p) {
			r.hidden++

			return true
		}

		return false
	})

	r.entries, r.more = look.tops(paths, r.bundles)
	// An uninstaller inside an application is one when it stands where
	// a bundle keeps what it carries (Contents/Frameworks/...), not
	// anywhere deep inside.
	r.uninstallers = slices.DeleteFunc(look.uninstallers(paths), func(u string) bool {
		return slices.ContainsFunc(r.bundles, func(b string) bool {
			rel, ok := strings.CutPrefix(strings.ToLower(u), strings.ToLower(b)+sep)

			return ok && strings.Count(rel, sep) > len([]string{"Contents", "<folder>"})
		})
	})

	return r, true
}

// bundlesOf picks the applications out of the paths of a receipt: the
// bundles that are not inside another one.
func bundlesOf(paths []string) []string {
	var bundles []string

	for _, path := range paths {
		if !strings.EqualFold(filepath.Ext(path), appSuffix) || strings.HasPrefix(filepath.Base(path), "._") ||
			slices.ContainsFunc(bundles, func(b string) bool { return insideFold(path, b) }) {
			continue
		}

		if !slices.ContainsFunc(bundles, func(b string) bool { return strings.EqualFold(b, path) }) {
			bundles = append(bundles, path)
		}
	}

	return bundles
}

// insideFold is inside, in any letter case: the volume of macOS does
// not tell them apart, and a receipt need not spell a path as the disk
// does.
func insideFold(path, dir string) bool {
	return hasPrefixFold(path, strings.TrimSuffix(dir, sep)+sep)
}

// looker answers what the disk says about the paths of receipts: what
// is there, and which folders something else lives in as well.
type looker struct {
	env env.Env
	// protected are the paths the engine protects, and every folder
	// above one, lower-cased: never shown as a package's own.
	protected map[string]bool
	// trees are the trees nothing may enter (ProtectTree), lower-cased.
	trees []string
}

// sealed reports whether a path lies in a tree nothing may enter, or
// is one: a tree of the denylist, or a library package or a backup
// store, which the engine protects by name wherever they are
// (safedelete.ProtectedName).
func (l *looker) sealed(path string) bool {
	lower := strings.ToLower(path)

	if slices.ContainsFunc(l.trees, func(tree string) bool { return lower == tree || inside(lower, tree) }) {
		return true
	}

	rel, err := filepath.Rel(l.env.Root, path)
	if err != nil {
		return true
	}

	return slices.ContainsFunc(strings.Split(rel, sep), safedelete.ProtectedName)
}

func newLooker(e env.Env) *looker {
	l := &looker{env: e, protected: make(map[string]bool)}

	for _, p := range safedelete.HardDenylist(e.Root, e.Home) {
		if p.Level == safedelete.ProtectTree {
			l.trees = append(l.trees, strings.ToLower(p.Path))
		}

		for dir := p.Path; ; dir = filepath.Dir(dir) {
			l.protected[strings.ToLower(dir)] = true

			if dir == filepath.Dir(dir) || dir == e.Root {
				break
			}
		}
	}

	return l
}

// tops collapses the paths of a receipt to what the package put into
// place: for every path, the top-most folder or file above it (or the
// path itself) that the receipt lists, that is there, that the engine
// does not protect, and that holds nothing the receipt does not list.
// A folder something else lives in as well (/Library, the folder of
// plug-ins all vendors share) is not the package's: the entries the
// package put into it are. A path whose entry is gone is left out, so
// is what lies in one of the bundles, and a folder that holds one of
// them is never an entry itself: the application is not part of what
// its package put next to it. At most maxPackageEntries are returned;
// more counts the rest.
//
//nolint:nonamedreturns // the list and how many more there are
func (l *looker) tops(paths, bundles []string) (entries []string, more int) {
	skip := func(path string) bool {
		return slices.ContainsFunc(bundles, func(b string) bool {
			return strings.EqualFold(path, b) || insideFold(path, b) || insideFold(b, path)
		})
	}

	listed := make(map[string]bool, len(paths))
	for _, p := range paths {
		listed[strings.ToLower(p)] = true
	}

	shared := make(map[string]bool)
	taken := make(map[string]bool)

	sorted := slices.Clone(paths)
	slices.Sort(sorted)

	for _, p := range sorted {
		if skip(p) || l.under(p, taken) {
			continue
		}

		top := l.top(p, listed, shared, skip)
		if top == "" || skip(top) || taken[strings.ToLower(top)] {
			continue
		}

		taken[strings.ToLower(top)] = true

		if len(entries) < maxPackageEntries {
			entries = append(entries, top)
		} else {
			more++
		}
	}

	return entries, more
}

// under reports whether a path is, or lies inside, one already taken.
func (l *looker) under(path string, taken map[string]bool) bool {
	for dir := path; dir != l.env.Root && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if taken[strings.ToLower(dir)] {
			return true
		}
	}

	return false
}

// top finds the entry of the package a path belongs to, from the root
// down. It returns nothing when there is none.
func (l *looker) top(path string, listed, shared map[string]bool, skip func(string) bool) string {
	rel, err := filepath.Rel(l.env.Root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}

	at := l.env.Root

	for comp := range strings.SplitSeq(rel, sep) {
		at = filepath.Join(at, comp)
		key := strings.ToLower(at)

		if !listed[key] || l.protected[key] || at == l.env.Home || inside(l.env.Home, at) || skip(at) {
			continue
		}

		st, err := os.Lstat(at)
		if err != nil {
			return "" // gone: what the receipt says of it is history
		}

		if !st.IsDir() {
			return at
		}

		own, seen := shared[key]
		if !seen {
			own = l.holdsOnly(at, listed)
			shared[key] = own
		}

		if own {
			return at
		}
	}

	return ""
}

// holdsOnly reports whether a folder holds nothing, at any depth, but
// what the receipt lists, and is not one of the folders of the layout
// of macOS that everything installed shares. A folder that cannot be
// listed holds, for all broom knows, something else. The look stops at
// the first entry the receipt does not list, so it never visits more
// than the receipt names.
func (l *looker) holdsOnly(dir string, listed map[string]bool) bool {
	if l.layout(dir) {
		return false
	}

	stack := []string{dir}

	for len(stack) > 0 {
		at := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		entries, err := os.ReadDir(at)
		if err != nil {
			return false
		}

		for _, d := range entries {
			path := filepath.Join(at, d.Name())
			if !listed[strings.ToLower(path)] {
				return false
			}

			if d.IsDir() {
				stack = append(stack, path)
			}
		}
	}

	return true
}

// layout reports whether a folder is one of those macOS lays out for
// everything installed to share: what stands directly in /Library, in
// /Library/Audio and its Plug-Ins, in /usr/local and in ~/Library
// (Application Support, LaunchDaemons, VST3, bin, share). A package
// puts things into them; they are not its own, even where it is the
// only one that did.
func (l *looker) layout(dir string) bool {
	parent := strings.ToLower(filepath.Dir(dir))

	for _, shared := range []string{
		l.env.SysPath("Library"), l.env.SysPath("Library", "Audio"), l.env.SysPath("Library", "Audio", "Plug-Ins"),
		l.env.SysPath("usr", "local"), l.env.HomePath("Library"),
	} {
		if parent == strings.ToLower(shared) {
			return true
		}
	}

	return false
}

// uninstallers picks what a receipt lists that is named like an
// uninstaller and is there: "Uninstall Example.app", "uninstall.sh".
func (l *looker) uninstallers(paths []string) []string {
	var out []string

	sorted := slices.Clone(paths)
	slices.Sort(sorted)

	for _, p := range sorted {
		if len(out) == maxUninstallers {
			break
		}

		if uninstallerName(filepath.Base(p)) && uninstallerOnDisk(p) &&
			!slices.ContainsFunc(out, func(u string) bool { return insideFold(p, u) }) {
			out = append(out, p)
		}
	}

	return out
}

// uninstallerOnDisk reports whether an uninstaller is there, as what
// its name says: a program without an extension is a file.
func uninstallerOnDisk(path string) bool {
	st, err := os.Lstat(path)

	return err == nil && (filepath.Ext(path) != "" || st.Mode().IsRegular())
}

// uninstallerExts are the kinds of file an uninstaller comes as: an
// application, a script, an installer package, or a program without
// an extension.
var uninstallerExts = []string{appSuffix, ".sh", ".command", ".tool", ".pkg", ".py", ""}

// uninstallerName reports whether a name is that of an uninstaller:
// "uninstall" starts it or one of its words ("Uninstall Example.app",
// "example-uninstall.sh", "ExampleUninstaller.app"), and it is of a
// kind an uninstaller comes as. "_uninstall.py", a module of a
// language, is not one.
func uninstallerName(name string) bool {
	if !slices.Contains(uninstallerExts, strings.ToLower(filepath.Ext(name))) || strings.HasPrefix(name, "._") {
		return false
	}

	const word = "uninstall"

	for at := 0; ; {
		i := strings.Index(strings.ToLower(name[at:]), word)
		if i < 0 {
			return false
		}

		i += at
		if i == 0 || strings.ContainsRune(" -.", rune(name[i-1])) || name[i] == 'U' {
			return true
		}

		at = i + len(word)
	}
}

// bundleUninstallerDirs are where a bundle keeps an uninstaller of its
// vendor's.
var bundleUninstallerDirs = []string{"Resources", "MacOS", "SharedSupport", "Helpers", "Library", "Frameworks"}

// bundleUninstallers names the uninstallers an application carries,
// and those that stand next to it in the folder of its vendor.
func bundleUninstallers(e env.Env, a *app) []string {
	var dirs []string

	for _, d := range bundleUninstallerDirs {
		dirs = append(dirs, filepath.Join(a.path, "Contents", d))
	}

	if parent := filepath.Dir(a.path); !slices.Contains(applicationDirs(e), parent) {
		dirs = append(dirs, parent)
	}

	var out []string

	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		for _, d := range entries {
			path := filepath.Join(dir, d.Name())
			if len(out) < maxUninstallers && path != a.path && uninstallerName(d.Name()) && uninstallerOnDisk(path) {
				out = append(out, path)
			}
		}
	}

	return out
}

// packagesOf are the receipts of the packages that installed an
// application.
func (s *survey) packagesOf(a *app) []receipt {
	var out []receipt

	for _, r := range s.receipts {
		if slices.ContainsFunc(r.bundles, func(b string) bool { return strings.EqualFold(b, a.path) }) {
			out = append(out, r)
		}
	}

	return out
}

// What the details say of a package.
const (
	receiptStays   = "Only an administrator can remove it; it does no harm."
	receiptHidden  = "Some of what it lists lies where broom never looks, and is not shown."
	receiptsUnread = "broom could not read the receipts of installer packages."
	receiptHome    = "A receipt is the word of whoever built the package: broom does not take anything on that alone."
	byReceipt      = "named only by a receipt"
	vendorNotRun   = "broom does not run it."
	vendorOwn      = "The vendor's own uninstaller of this application."
	vendorStays    = "the vendor's uninstaller"
	receiptsDir    = "private/var/db/receipts"
	receiptSuffix  = ".plist"
)

// bundleWhy says what the bundle of an application is: where it lies,
// which package installed it, and the uninstaller it carries.
func (s *survey) bundleWhy(a *app) string {
	var why strings.Builder

	why.WriteString("The application itself, in " + s.env.Tilde(filepath.Dir(a.path)) + ".")

	// An excluded record is not listed: the details of the application
	// say why it stays.
	for _, c := range a.casks {
		why.WriteString(s.recordExcluded(c))
	}

	if s.depth >= withPackages && !s.receiptsOK {
		why.WriteString(" " + receiptsUnread)
	}

	for _, r := range s.packagesOf(a) {
		why.WriteString(" Installed by the package " + r.id + ".")
	}

	for _, u := range s.uninstallersOf(a) {
		if insideFold(u, a.path) {
			why.WriteString(" Its vendor's own uninstaller is " + s.shown(u) + ". " + vendorNotRun)
		}
	}

	return why.String()
}

// uninstallersOf are the uninstallers of an application's vendor: those
// its packages installed, those it carries, and those next to it.
func (s *survey) uninstallersOf(a *app) []string {
	if s.depth < withPackages {
		return nil
	}

	var out []string

	for _, r := range s.packagesOf(a) {
		out = append(out, r.uninstallers...)
	}

	return compactStrings(append(out, bundleUninstallers(s.env, a)...))
}

// packageItems lists what the packages of an application installed
// besides it: the receipt itself, which stays; the entries the receipt
// names, in system-wide folders as needing administrator rights and in
// the home folder as named only by the receipt; and the uninstallers
// of the vendor outside the bundle, which broom does not run. Nothing
// of it is declared by a rule.
func (s *survey) packageItems(a *app) []item {
	var items []item

	add := func(it item) {
		it.home, it.owner, it.receipt = a.path, a.owner(), true
		items = append(items, it)
	}

	// The vendor's uninstallers outside the bundle, from the receipts and
	// from next to the application: named as such, wherever else they
	// would be listed.
	vendor := slices.DeleteFunc(s.uninstallersOf(a), func(u string) bool { return insideFold(u, a.path) })

	for _, u := range vendor {
		add(item{
			path: u, label: s.shown(u), ruleID: a.ruleID, state: stateKept, stays: vendorStays,
			why: vendorOwn, hold: vendorNotRun,
		})
	}

	for _, r := range s.packagesOf(a) {
		path := s.env.SysPath(filepath.FromSlash(receiptsDir), r.id+receiptSuffix)
		hold := receiptStays

		if r.more > 0 {
			hold += " The receipt lists " + strconv.Itoa(r.more) + " more entries outside the application, not shown."
		}

		if r.hidden > 0 {
			hold += " " + receiptHidden
		}

		add(item{
			path: path, label: s.shown(path), ruleID: adminID, state: stateAdmin, hold: hold,
			why: "macOS's receipt of the package " + r.id + ".",
		})

		for _, p := range r.entries {
			if slices.ContainsFunc(vendor, func(u string) bool { return strings.EqualFold(u, p) }) {
				continue
			}

			it := item{path: p, label: s.shown(p), why: "The receipt of the package " + r.id + " lists it."}

			// What the user could move is still not taken on a receipt's
			// word; what needs an administrator is said to.
			if p == s.env.Home || inside(p, s.env.Home) || movable(p) {
				it.ruleID, it.state, it.stays, it.hold = a.ruleID, stateKept, byReceipt, receiptHome
			} else {
				it.ruleID, it.state, it.hold = adminID, stateAdmin, holdAdmin
			}

			add(it)
		}
	}

	return items
}
