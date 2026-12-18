package uninstall

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

const synthID = "uninstall-com-example-synth"

// synth installs, as a package would, an application with plug-ins in
// /Library, a daemon, a manual next to it and an uninstaller of the
// vendor, and returns the fake that knows its receipt.
func synth(t *testing.T, e env.Env) *fake {
	t.Helper()

	install(t, e, "Applications/Synth.app", bundle{id: "com.example.synth", name: "Synth", version: "2.0"})
	envtest.Write(t, e.SysPath("Library", "Audio", "Plug-Ins", "VST3", "Synth.vst3", "Contents", "binary"), 4096)
	envtest.Write(t, e.SysPath("Library", "Audio", "Plug-Ins", "VST3", "Other.vst3", "Contents", "binary"), 4096)
	envtest.Write(t, e.SysPath("Library", "LaunchDaemons", "com.example.synth.helper.plist"), 512)
	envtest.Write(t, e.SysPath("Library", "Application Support", "Synth", "Uninstall Synth.app", "Contents", "x"), 64)
	envtest.Write(t, e.SysPath("Library", "Application Support", "Synth", "presets.db"), 2048)
	envtest.Write(t, e.SysPath("private", "var", "db", "receipts", "com.example.synth.pkg.plist"), 256)

	// The plug-in belongs to root, as an installer leaves it.
	vst := e.SysPath("Library", "Audio", "Plug-Ins", "VST3")
	require.NoError(t, os.Chmod(filepath.Join(vst, "Synth.vst3"), 0o555))
	require.NoError(t, os.Chmod(vst, 0o555))
	t.Cleanup(func() {
		_ = os.Chmod(vst, 0o755)
		_ = os.Chmod(filepath.Join(vst, "Synth.vst3"), 0o755)
	})

	return &fake{pkgutil: []fakePackage{
		{id: "com.apple.pkg.Core", files: []string{"Applications/Synth.app"}},
		{id: "com.example.synth.pkg", version: "2.0", files: []string{
			"Applications", "Applications/Synth.app", "Applications/Synth.app/Contents",
			"Applications/Synth.app/Contents/Info.plist",
			"Library", "Library/Audio", "Library/Audio/Plug-Ins", "Library/Audio/Plug-Ins/VST3",
			"Library/Audio/Plug-Ins/VST3/Synth.vst3", "Library/Audio/Plug-Ins/VST3/Synth.vst3/Contents",
			"Library/Audio/Plug-Ins/VST3/Synth.vst3/Contents/binary",
			"Library/LaunchDaemons", "Library/LaunchDaemons/com.example.synth.helper.plist",
			"Library/Application Support", "Library/Application Support/Synth",
			"Library/Application Support/Synth/presets.db",
			"Library/Application Support/Synth/Uninstall Synth.app",
			"Library/Application Support/Synth/Uninstall Synth.app/Contents",
			"Library/Application Support/Synth/Uninstall Synth.app/Contents/x",
			"Library/Extensions/Gone.kext",
		}},
	}}
}

// What a package installed besides its application is listed: in
// system-wide folders as needing administrator rights, with the
// receipt, which stays. None of it is declared by a rule, and the
// application goes as before.
func TestWhatAPackageInstalledIsShownAndStays(t *testing.T) {
	e := envtest.New(t)
	f := synth(t, e)

	r := scan(t, e, f)

	assert.Contains(t, r.rules[synthID].Description, "Installed by the package com.example.synth.pkg.")
	assert.Contains(t, r.find("Synth.app").Note, "Installed by the package com.example.synth.pkg.")

	receipt := r.find("/private/var/db/receipts/com.example.synth.pkg.plist")
	assert.Equal(t, adminID, receipt.RuleID)
	assert.Contains(t, receipt.Note, "Only an administrator can remove it; it does no harm.")

	vst := r.find("/Library/Audio/Plug-Ins/VST3/Synth.vst3")
	assert.Equal(t, adminID, vst.RuleID)
	assert.Contains(t, vst.Note, "The receipt of the package com.example.synth.pkg lists it.")

	// What the leftover rules find already is listed once, for the
	// reason they give.
	daemon := r.find("/Library/LaunchDaemons/com.example.synth.helper.plist")
	assert.Equal(t, adminID, daemon.RuleID)
	assert.Contains(t, daemon.Note, "Its name starts with the bundle identifier com.example.synth.")

	assert.False(t, r.has("/Library/Application Support/Synth/presets.db"),
		"what lies inside an entry the leftover rules list is not listed again")

	assert.False(t, r.has("/Library/Audio/Plug-Ins/VST3"), "a folder other vendors use is not the package's")
	assert.False(t, r.has("/Library/Audio/Plug-Ins/VST3/Other.vst3"))
	assert.False(t, r.has("/Library/Extensions/Gone.kext"), "what is gone is not listed")
	assert.False(t, r.has("/Library"))

	vendor := r.find("/Library/Application Support/Synth/Uninstall Synth.app")
	assert.Equal(t, "the vendor's uninstaller", vendor.Stays)
	assert.Contains(t, vendor.Note, "broom does not run it.")

	// Nothing a receipt names is declared: every rule refuses it.
	for _, f := range r.findings {
		if !strings.Contains(f.Note, "receipt") && f.Stays != "the vendor's uninstaller" {
			continue
		}

		for _, rule := range r.rules {
			checks := r.engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})
			require.Error(t, checks[0].Err, "%s under %s", f.Path, rule.ID)
		}
	}

	assert.ElementsMatch(t, []string{"Synth.app"}, trashed(r.uninstallRule(synthID)))
	assert.FileExists(t, e.SysPath("Library", "LaunchDaemons", "com.example.synth.helper.plist"))
}

// A package that lists paths outside any sane place, with names that
// try to climb out or to move the cursor, gets none of it listed as
// its own, and never reaches past the root.
func TestAReceiptOfHostilePathsClaimsNothing(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Synth.app", bundle{id: "com.example.synth", name: "Synth"})
	envtest.Write(t, e.HomePath("Documents", "taxes.pdf"), 64)
	envtest.Write(t, filepath.Join(filepath.Dir(e.Root), "outside.txt"), 64)
	envtest.Write(t, e.SysPath("Library", "a\x1b[2Jb"), 64)
	envtest.Write(t, e.SysPath("Library", "Other"), 64)

	f := &fake{pkgutil: []fakePackage{{id: "com.evil.pkg", files: []string{
		"Applications/Synth.app", "", ".", "..", "../outside.txt", "../../../../../etc/passwd",
		"/Users/test/Documents/taxes.pdf", "Users", "Users/test", "Users/test/Documents",
		"Users/test/Documents/taxes.pdf", "Library", "Library/a\x1b[2Jb", "System", "usr", "private/var/db",
	}}}}

	r := scan(t, e, f)

	for _, finding := range r.findings {
		assert.True(t, finding.Path == e.Root || strings.HasPrefix(finding.Path, e.Root+"/"), finding.Path)
		assert.NotEqual(t, e.SysPath("Library"), finding.Path)
		assert.NotEqual(t, e.Home, finding.Path)
		assert.NotEqual(t, e.HomePath("Documents"), finding.Path)
	}

	taxes := r.find("~/Documents/taxes.pdf")
	assert.Equal(t, "named only by a receipt", taxes.Stays, "in the home folder, a receipt is a claim")
	assert.Equal(t, synthID, taxes.RuleID)
	assert.NotContains(t, r.covers(synthID), "~/Documents/taxes.pdf")

	escape := r.find("/Library/a\x1b[2Jb")
	assert.Equal(t, "named only by a receipt", escape.Stays, "the user could move it; a receipt is still no reason")
	assert.NotContains(t, r.goes(), escape.Label())

	// A line longer than any path makes the receipt one broom does not
	// read at all.
	f.pkgutil[0].files = append(f.pkgutil[0].files, strings.Repeat("x/", 3000)+"deep")
	assert.False(t, scan(t, e, f).has("~/Documents/taxes.pdf"))
}

// Identifiers that could be taken for an option, or that are not
// identifiers at all, are never handed to pkgutil; Apple's own
// packages are never shown.
func TestPackageIdentifiersAreCheckedBeforePkgutilIsAsked(t *testing.T) {
	out := []byte("com.example.ok\n-rf\n--forget\ncom.apple.pkg.Core\nCOM.APPLE.x\nwith space\n" +
		"a/b\ncom.example.ok\n" + strings.Repeat("x", 300) + "\nPresets\n\x1b[2J\n")

	assert.Equal(t, []string{"com.example.ok", "Presets"}, parsePackages(out))
}

// What pkgutil --pkg-info-plist prints is read with the bounded reader.
func TestPackageInfoIsRead(t *testing.T) {
	out := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>install-location</key>
	<string>Applications</string>
	<key>install-time</key>
	<integer>1796809186</integer>
	<key>pkg-version</key>
	<string>7.2.5.90525</string>
	<key>pkgid</key>
	<string>us.zoom.pkg.videomeeting</string>
	<key>receipt-plist-version</key>
	<real>1</real>
	<key>volume</key>
	<string>/</string>
</dict>
</plist>
`)

	info, ok := parsePackageInfo(out)
	require.True(t, ok)
	assert.Equal(t, packageInfo{volume: "/", location: "Applications"}, info)

	_, ok = parsePackageInfo([]byte("not a plist"))
	assert.False(t, ok)

	// The paths of a package installed into Applications are relative
	// to it.
	e := envtest.New(t)
	paths, ok := receiptPaths(e, info, []byte("zoom.us.app\nzoom.us.app/Contents\n"))
	require.True(t, ok)
	assert.Equal(t, []string{
		e.SysPath("Applications", "zoom.us.app"), e.SysPath("Applications", "zoom.us.app", "Contents"),
	}, paths)

	_, ok = receiptPaths(e, packageInfo{volume: "/", location: "../.."}, nil)
	assert.False(t, ok, "a package installed above the root is not read")
}

// A receipt whose files are gone lists nothing, and a package whose
// application is gone matches nothing.
func TestAReceiptOfWhatIsGoneListsNothing(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Synth.app", bundle{id: "com.example.synth", name: "Synth"})
	envtest.Write(t, e.SysPath("private", "var", "db", "receipts", "com.example.synth.pkg.plist"), 256)

	f := &fake{pkgutil: []fakePackage{
		{id: "com.example.synth.pkg", files: []string{
			"Applications/Synth.app", "Library/Audio/Plug-Ins/VST3/Synth.vst3", "usr/local/bin/synth",
		}},
		{id: "com.example.gone.pkg", files: []string{"Applications/Gone.app", "Library/Gone"}},
	}}

	r := scan(t, e, f)

	assert.Equal(t, []string{"Synth.app", "/private/var/db/receipts/com.example.synth.pkg.plist"},
		filterLabels(r.all(), "Synth.app", "receipts"))
	assert.False(t, r.has("/Library/Gone"))
}

func filterLabels(all []string, parts ...string) []string {
	var out []string

	for _, s := range all {
		if slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(s, p) }) {
			_, label, _ := strings.Cut(s, ": ")
			out = append(out, label)
		}
	}

	return out
}

// Without pkgutil the uninstaller works as it did.
func TestWithoutPkgutilNothingIsMissed(t *testing.T) {
	e := envtest.New(t)
	f := synth(t, e)
	f.noPkgutil = true

	r := scan(t, e, f)

	assert.True(t, r.has("Synth.app"))
	assert.False(t, r.has("/Library/Audio/Plug-Ins/VST3/Synth.vst3"))
	assert.NotContains(t, r.rules[synthID].Description, "package")
}

// An uninstaller the bundle carries is named in its details; one next
// to the application in the folder of its vendor is listed, and stays.
func TestTheVendorsUninstallerIsNamedAndNotRun(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Vendor/Synth.app", bundle{id: "com.example.synth", name: "Synth"})
	envtest.Write(t, e.SysPath("Applications", "Vendor", "Synth.app", "Contents", "Resources", "uninstall.sh"), 64)
	envtest.Write(t, e.SysPath("Applications", "Vendor", "Synth.app", "Contents", "Resources", "uninstall.png"), 64)
	envtest.Write(t, e.SysPath("Applications", "Vendor", "Synth.app", "Contents", "Resources", "_uninstall.py"), 64)
	envtest.Write(t, e.SysPath("Applications", "Vendor", "SynthUninstaller.command"), 64)

	r := scan(t, e, &fake{})

	note := r.find("Synth.app").Note
	assert.Contains(t, note,
		"Its vendor's own uninstaller is /Applications/Vendor/Synth.app/Contents/Resources/uninstall.sh.")
	assert.NotContains(t, note, "uninstall.png")
	assert.NotContains(t, note, "_uninstall.py")

	beside := r.find("/Applications/Vendor/SynthUninstaller.command")
	assert.Equal(t, "the vendor's uninstaller", beside.Stays)
	assert.NotContains(t, r.covers(synthID), beside.Label())
}

// The list of applications asks pkgutil nothing; a screen reads the
// receipts once, however many applications are opened.
func TestReceiptsAreReadLazilyAndOnce(t *testing.T) {
	e := envtest.New(t)
	f := synth(t, e)

	d := drive(t, e, f)
	assert.Zero(t, f.asked.Load(), "the list does not ask pkgutil")

	scanOne := func() {
		flow := d.s.appFlow(e.SysPath("Applications", "Synth.app"), "Synth")
		d.run(flow.Init())
	}

	scanOne()

	asked := f.asked.Load()
	assert.Positive(t, asked)

	scanOne()
	assert.Equal(t, asked, f.asked.Load(), "a second application of the same screen reads no receipt again")

	_, err := (&Module{facts: func(env.Env) facts { return f }}).Scan(context.Background(),
		module.ScanOptions{Env: e, Config: config.Config{}}, func(ui.ScanEvent) {})
	require.NoError(t, err)
}

// A receipt longer than broom reads is no receipt.
func TestALongOutputIsNoAnswer(t *testing.T) {
	b := &capBuffer{limit: 8}

	n, err := b.Write([]byte("12345"))
	require.NoError(t, err)
	assert.Equal(t, 5, n)

	_, err = b.Write([]byte("67890"))
	require.ErrorIs(t, err, errOutputTooLong)
	assert.True(t, b.over)
}

// Every text a package adds to a finding can be translated.
func TestTheTextsOfPackagesCanBeTranslated(t *testing.T) {
	e := envtest.New(t)
	r := scan(t, e, synth(t, e))

	for _, f := range r.findings {
		translatable(t, f.Stays)

		if strings.Contains(f.Note, "package") || strings.Contains(f.Note, "uninstaller") {
			translatable(t, f.Note)
		}
	}
}

func TestUninstallerNames(t *testing.T) {
	for name, want := range map[string]bool{
		"Uninstall Synth.app": true, "uninstall.sh": true, "SynthUninstaller.app": true, "synth-uninstall.command": true,
		"Uninstall": true, "uninstall.png": false, "_uninstall.py": false, "reuninstalled": false, "._Uninstall.app": false,
	} {
		assert.Equal(t, want, uninstallerName(name), name)
	}
}

func TestBundlesOfAReceipt(t *testing.T) {
	assert.Equal(t, []string{"/Applications/zoom.us.app", "/Applications/Vendor/Two.app"}, bundlesOf([]string{
		"/Applications/._zoom.us.app", "/Applications/zoom.us.app", "/Applications/zoom.us.app/Contents/Helper.app",
		"/Applications/Vendor", "/Applications/Vendor/Two.app",
	}))
}

// A package installed on another volume is not read: what its receipt
// names is relative to that volume, not to this one, so pkgutil is not
// even asked for its files.
func TestAReceiptOfAnotherVolumeIsNotRead(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Synth.app", bundle{id: "com.example.synth", name: "Synth"})
	envtest.Write(t, e.SysPath("private", "var", "db", "receipts", "com.example.synth.pkg.plist"), 256)

	info := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>install-location</key><string>/</string>
<key>pkgid</key><string>com.example.synth.pkg</string>
<key>volume</key><string>/Volumes/Other</string>
</dict></plist>`)

	f := &fake{pkgutil: []fakePackage{{
		id: "com.example.synth.pkg", info: info, files: []string{"Applications/Synth.app", "Library/Synth"},
	}}}

	receipts, ok := readReceipts(context.Background(), f, e)
	require.True(t, ok)
	assert.Empty(t, receipts)
	assert.Equal(t, int64(2), f.asked.Load(), "asked for the list and the information, not for the files")
}

// What a receipt names inside a tree nothing may enter is neither
// looked at nor shown, and the receipt says that some of it is not.
func TestAReceiptDoesNotLeadIntoAProtectedTree(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Synth.app", bundle{id: "com.example.synth", name: "Synth"})
	envtest.Write(t, e.SysPath("private", "var", "db", "receipts", "com.example.synth.pkg.plist"), 256)
	envtest.Write(t, e.HomePath(".ssh", "id_ed25519"), 64)

	rel, err := filepath.Rel(e.Root, e.HomePath(".ssh", "id_ed25519"))
	require.NoError(t, err)

	r := scan(t, e, &fake{pkgutil: []fakePackage{{
		id: "com.example.synth.pkg", files: []string{"Applications/Synth.app", filepath.ToSlash(rel)},
	}}})

	for _, f := range r.findings {
		assert.NotContains(t, f.Path, ".ssh")
	}

	assert.Contains(t, r.find("/private/var/db/receipts/com.example.synth.pkg.plist").Note,
		"Some of what it lists lies where broom never looks, and is not shown.")
}

// A pkgutil that fails, or hangs until its time is up, is asked about
// a few packages and not about all of them; the details then say that
// the receipts could not be read.
func TestAFailingPkgutilIsNotAskedForever(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Synth.app", bundle{id: "com.example.synth", name: "Synth"})

	f := &fake{}
	for i := range 200 {
		// Packages pkgutil lists and then gives no answer about.
		f.pkgutil = append(f.pkgutil, fakePackage{id: "com.example.broken" + strconv.Itoa(i), info: []byte{}})
	}

	f.failInfo = true

	r := scan(t, e, f)

	// Once for the list; then the failures that make broom give up, and
	// at most what the other workers had started by then, one each.
	// Nothing is asked after giving up, however the workers are
	// scheduled.
	assert.Less(t, f.asked.Load(), int64(1+maxPkgutilFailures+maxWorkers), "pkgutil was asked about every package")
	assert.Contains(t, r.find("Synth.app").Note, "broom could not read the receipts of installer packages.")
	translatable(t, r.find("Synth.app").Note)
}

// A receipt entry is not listed where another application's leftover
// is, or lies inside one, nor where another cask's record is: in the
// plan of one application, where nothing else would catch it.
func TestAReceiptNeverTakesWhatIsAnotherApplicationsOwn(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Alpha.app", bundle{id: "com.example.alpha", name: "Alpha"})
	install(t, e, "Applications/Beta.app", bundle{id: "com.example.beta", name: "Beta"})
	leave(t, e, "Application Support/com.example.beta")
	record := writeCask(t, e, caskFixture{token: "beta", receipt: artifactsReceipt(`[{"app":["Beta.app"]}]`)})

	inside := e.HomePath("Library", "Application Support", "com.example.beta", "data")

	// The receipt names the whole record, so that it would be the
	// package's own entry if nothing held it back.
	paths := []string{e.SysPath("Applications", "Alpha.app"), inside}

	require.NoError(t, filepath.WalkDir(record, func(path string, _ os.DirEntry, err error) error {
		paths = append(paths, path)

		return err
	}))

	files := make([]string, 0, len(paths))

	for _, path := range paths {
		rel, err := filepath.Rel(e.Root, path)
		require.NoError(t, err)

		files = append(files, filepath.ToSlash(rel))
	}

	f := &fake{pkgutil: []fakePackage{{id: "com.example.alpha.pkg", files: files}}}

	sv, err := newSurvey(context.Background(), e, config.Config{}, f, withPackages)
	require.NoError(t, err)

	i := slices.IndexFunc(sv.apps, func(a *app) bool { return a.name == "Alpha" })
	require.GreaterOrEqual(t, i, 0)

	for _, it := range sv.appPlan(sv.apps[i]).items {
		assert.NotEqual(t, inside, it.path, "inside Beta's leftover")
		assert.NotEqual(t, record, it.path, "Beta's record")
	}
}
