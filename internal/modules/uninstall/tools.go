package uninstall

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"howett.net/plist"
)

// The tools below ship with macOS. Each one is called only in a way
// that reads: codesign displays a signature, mdls and mdfind query
// Spotlight, launchctl lists what is loaded, pkgutil reads the
// receipts of installer packages. None of them is given a verb that
// changes anything, and none needs administrator rights for what it is
// asked.
const (
	codesignPath  = "/usr/bin/codesign"
	mdlsPath      = "/usr/bin/mdls"
	mdfindPath    = "/usr/bin/mdfind"
	launchctlPath = "/bin/launchctl"
	pkgutilPath   = "/usr/sbin/pkgutil"
)

// How long a tool gets to answer.
const (
	quickTool = 10 * time.Second
	slowTool  = 30 * time.Second
)

// systemFacts asks the tools of the real machine.
type systemFacts struct {
	home string
}

// output runs a prepared command and returns what it printed. The
// program of every command in this file is one of the constants
// above, named where the command is made: the check that only the
// engine changes the disk allows exactly those.
//
//nolint:nonamedreturns // two byte slices need their names
func output(cmd *exec.Cmd) (stdout, stderr []byte, err error) {
	var out, errOut bytes.Buffer

	cmd.Stdout = &out
	cmd.Stderr = &errOut

	err = cmd.Run()

	return out.Bytes(), errOut.Bytes(), err
}

// entitlements is the part of a signature's entitlements broom reads.
type entitlements struct {
	Groups []string `plist:"com.apple.security.application-groups"`
}

// signature displays the code signature of a bundle. The description
// goes to standard error, the entitlements to standard output.
func (systemFacts) signature(ctx context.Context, bundle string) (signature, bool) {
	ctx, cancel := context.WithTimeout(ctx, quickTool)
	defer cancel()

	//nolint:gosec // a fixed program; the argument is a path from the scan
	stdout, stderr, err := output(exec.CommandContext(ctx, codesignPath,
		"--display", "--verbose=2", "--entitlements", "-", "--xml", bundle))
	if err != nil {
		return signature{}, false
	}

	sig := parseSignature(stderr)

	var ent entitlements
	if _, err := plist.Unmarshal(stdout, &ent); err == nil {
		sig.groups = ent.Groups
	}

	return sig, true
}

// parseSignature reads the description codesign prints. Software that
// is part of macOS carries a platform identifier; nothing a developer
// or the App Store ships does, Apple's own applications included.
func parseSignature(description []byte) signature {
	var sig signature

	sc := bufio.NewScanner(bytes.NewReader(description))
	for sc.Scan() {
		key, value, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}

		switch key {
		case "TeamIdentifier":
			if value != "not set" {
				sig.team = value
			}
		case "Platform identifier":
			sig.platform = true
		}
	}

	return sig
}

// lastUsed asks Spotlight when the application was last opened.
func (systemFacts) lastUsed(ctx context.Context, bundle string) (time.Time, bool) {
	ctx, cancel := context.WithTimeout(ctx, quickTool)
	defer cancel()

	//nolint:gosec // a fixed program; the argument is a path from the scan
	stdout, _, err := output(exec.CommandContext(ctx, mdlsPath, "-raw", "-name", "kMDItemLastUsedDate", bundle))
	if err != nil {
		return time.Time{}, false
	}

	t, err := time.Parse("2006-01-02 15:04:05 -0700", strings.TrimSpace(string(stdout)))

	return t, err == nil
}

// bundleAttr is the Spotlight attribute that holds a bundle identifier.
const bundleAttr = "kMDItemCFBundleIdentifier"

// elsewhere asks Spotlight for everything it knows that has a bundle
// identifier: applications wherever they are, and also plug-ins,
// extensions and frameworks, whose settings look like an
// application's. What lies in a Trash does not count: dragging an
// application there is how it gets removed.
func (f systemFacts) elsewhere(ctx context.Context) (map[string][]string, bool) {
	ctx, cancel := context.WithTimeout(ctx, slowTool)
	defer cancel()

	stdout, _, err := output(exec.CommandContext(ctx, mdfindPath, "-attr", bundleAttr, bundleAttr+" == '*'"))
	if err != nil || len(bytes.TrimSpace(stdout)) == 0 {
		// Nothing at all means Spotlight is switched off, not that
		// there are no applications.
		return nil, false
	}

	return parseBundles(stdout, f.home), true
}

// parseBundles reads the lines "path   attribute = identifier" mdfind
// prints, into identifier (lower-cased) to the paths that carry it.
// What lies in a Trash or in a backup is not installed.
func parseBundles(listing []byte, home string) map[string][]string {
	known := make(map[string][]string)

	const mark = "   " + bundleAttr + " = "

	sc := bufio.NewScanner(bytes.NewReader(listing))
	sc.Buffer(nil, maxPlist)

	for sc.Scan() {
		path, id, ok := strings.CutLast(sc.Text(), mark)
		if !ok {
			continue
		}

		path, id = filepath.Clean(path), strings.ToLower(strings.TrimSpace(id))
		if id == "" || id == "(null)" || !filepath.IsAbs(path) || inTrash(path, home) || inBackup(path) {
			continue
		}

		known[id] = append(known[id], path)
	}

	return known
}

// inTrash reports whether a path lies in the Trash of the user or of
// a volume.
func inTrash(path, home string) bool {
	return inside(path, filepath.Join(home, ".Trash")) || strings.Contains(path, "/.Trashes/")
}

// backupMarks are parts of the paths Time Machine keeps its copies
// under.
var backupMarks = []string{"/Backups.backupdb/", "/.timemachine/", "/.MobileBackups/"}

// inBackup reports whether a path lies in a backup.
func inBackup(path string) bool {
	return slices.ContainsFunc(backupMarks, func(mark string) bool { return strings.Contains(path, mark) })
}

// agents lists what launchd has loaded for the user.
func (systemFacts) agents(ctx context.Context) (map[string]int, bool) {
	ctx, cancel := context.WithTimeout(ctx, quickTool)
	defer cancel()

	stdout, _, err := output(exec.CommandContext(ctx, launchctlPath, "list"))
	if err != nil {
		return nil, false
	}

	return parseLaunchctl(stdout), true
}

// parseLaunchctl reads the table "PID Status Label" launchctl prints.
func parseLaunchctl(table []byte) map[string]int {
	loaded := make(map[string]int)

	sc := bufio.NewScanner(bytes.NewReader(table))
	for sc.Scan() {
		const columns = 3

		fields := strings.SplitN(sc.Text(), "\t", columns)
		if len(fields) != columns || fields[2] == "Label" {
			continue
		}

		// A dash stands for "loaded, not running".
		pid, _ := strconv.Atoi(fields[0])
		loaded[fields[2]] = pid
	}

	return loaded
}

// commandDirs are folders command line tools are installed in, in
// case the PATH broom was started with is shorter than the user's.
// The ones below the home directory are relative to it.
var (
	commandDirs     = []string{"/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/local/sbin"}
	homeCommandDirs = []string{".local/bin", "bin", "go/bin", ".cargo/bin"}
	// brewDirs hold one folder per formula or cask Homebrew installed.
	brewDirs = []string{
		"/opt/homebrew/Cellar", "/opt/homebrew/Caskroom", "/usr/local/Cellar", "/usr/local/Caskroom",
	}
)

// commands lists the names of what is installed without being an
// application bundle: the executables in the folders of PATH and in
// the usual folders of command line tools, and the formulae and casks
// of Homebrew. It reads folder listings and runs nothing.
func (f systemFacts) commands(context.Context) (map[string]bool, bool) {
	names := make(map[string]bool)

	dirs := append(filepath.SplitList(os.Getenv("PATH")), commandDirs...)
	for _, rel := range homeCommandDirs {
		dirs = append(dirs, filepath.Join(f.home, filepath.FromSlash(rel)))
	}

	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue // "." on a PATH says nothing about what is installed
		}

		listNames(dir, false, names)
	}

	for _, dir := range brewDirs {
		listNames(dir, true, names)
	}

	return names, true
}

// listNames adds the names in a folder, lower-cased: the folders in
// it (formulae) or everything else (executables and links to them).
// A formula with a version in its name (python@3.13) also counts
// under its plain name.
func listNames(dir string, folders bool, names map[string]bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if entry.IsDir() != folders {
			continue
		}

		name := strings.ToLower(entry.Name())
		names[name] = true

		if plain, _, versioned := strings.Cut(name, "@"); versioned && plain != "" {
			names[plain] = true
		}
	}
}

// packages lists the packages the installer database knows.
func (systemFacts) packages(ctx context.Context) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(ctx, quickTool)
	defer cancel()

	return capped(exec.CommandContext(ctx, pkgutilPath, "--pkgs"), maxReceiptBytes)
}

// packageInfo describes one package: where it was installed, and its
// version.
func (systemFacts) packageInfo(ctx context.Context, id string) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(ctx, quickTool)
	defer cancel()

	//nolint:gosec // a fixed program; the identifier was checked to be one (packageID)
	return capped(exec.CommandContext(ctx, pkgutilPath, "--pkg-info-plist", id), maxPlist)
}

// packageFiles lists the paths a package installed, relative to where
// it installed them.
func (systemFacts) packageFiles(ctx context.Context, id string) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(ctx, quickTool)
	defer cancel()

	//nolint:gosec // a fixed program; the identifier was checked to be one (packageID)
	return capped(exec.CommandContext(ctx, pkgutilPath, "--files", id), maxReceiptBytes)
}

// capped runs a prepared command and returns what it printed, when it
// succeeded and printed no more than limit bytes. A command that
// prints more is stopped: its answer counts as none.
func capped(cmd *exec.Cmd, limit int) ([]byte, bool) {
	out := &capBuffer{limit: limit}
	cmd.Stdout = out

	if cmd.Run() != nil || out.over {
		return nil, false
	}

	return out.buf.Bytes(), true
}

// capBuffer keeps what is written to it up to a limit, and fails the
// write that goes past it, which ends the command's output.
type capBuffer struct {
	buf   bytes.Buffer
	limit int
	over  bool
}

func (b *capBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		b.over = true

		return 0, errOutputTooLong
	}

	return b.buf.Write(p)
}

// errOutputTooLong stops a tool that prints more than broom reads.
var errOutputTooLong = errors.New("the output is longer than broom reads")
