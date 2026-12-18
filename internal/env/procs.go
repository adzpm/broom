package env

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/core"
)

// Proc is one running process.
type Proc struct {
	PID int `json:"pid"`
	// Path is the executable path as the system reports it.
	Path string `json:"path"`
	// Name is the application name, when the process is an application.
	Name string `json:"name,omitempty"`
	// BundleID is the bundle identifier, when the process is an application.
	BundleID string `json:"bundle_id,omitempty"`
}

// ProcessLister lists running processes.
type ProcessLister interface {
	Processes(ctx context.Context) ([]Proc, error)
}

// StaticProcesses is a fixed process list for tests.
type StaticProcesses []Proc

// Processes returns the fixed list.
func (s StaticProcesses) Processes(context.Context) ([]Proc, error) {
	return s, nil
}

// fileProcesses reads the process list of a sandbox from a JSON file.
type fileProcesses struct{ path string }

func (f fileProcesses) Processes(context.Context) ([]Proc, error) {
	data, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var procs []Proc

	err = json.Unmarshal(data, &procs)
	if err != nil {
		return nil, err
	}

	return procs, nil
}

// SystemProcesses lists the processes of the real machine with ps, and
// adds application names and bundle identifiers from lsappinfo. Both
// tools ship with macOS and only read.
type SystemProcesses struct{}

const (
	psPath        = "/bin/ps"
	lsappinfoPath = "/usr/bin/lsappinfo"
)

// processTimeout is how long ps and lsappinfo each get to answer. Both
// answer in milliseconds; a tool that hangs must not hang every
// command of broom with it. Without an answer there is no process
// list, and callers treat application data as possibly in use.
const processTimeout = 10 * time.Second

// Processes runs ps and lsappinfo.
func (SystemProcesses) Processes(ctx context.Context) ([]Proc, error) {
	out, err := answer(ctx, func(ctx context.Context) *exec.Cmd {
		return exec.CommandContext(ctx, psPath, "-axo", "pid=,comm=")
	})
	if err != nil {
		return nil, err
	}

	procs := parsePS(out)

	// lsappinfo exists only on macOS and knows only applications; its
	// absence leaves bundle identifiers empty, which path matching covers.
	apps, err := answer(ctx, func(ctx context.Context) *exec.Cmd {
		return exec.CommandContext(ctx, lsappinfoPath, "list")
	})
	if err == nil {
		procs = mergeApps(procs, parseLSAppInfo(apps))
	}

	return procs, nil
}

// answer runs a tool and returns what it printed, or fails when the
// tool does not answer within processTimeout.
func answer(ctx context.Context, tool func(context.Context) *exec.Cmd) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, processTimeout)
	defer cancel()

	out, err := tool(ctx).Output()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%w within %s", errNoAnswer, processTimeout)
	}

	return out, err
}

// errNoAnswer: a tool the process list is read with hung.
var errNoAnswer = errors.New("the list of running processes was not answered")

func parsePS(out []byte) []Proc {
	var procs []Proc

	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())

		pidText, path, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}

		pid, err := strconv.Atoi(pidText)
		if err != nil {
			continue
		}

		procs = append(procs, Proc{PID: pid, Path: strings.TrimSpace(path)})
	}

	return procs
}

var (
	lsHeader = regexp.MustCompile(`^\s*\d+\) "(.*)" ASN:`)
	lsBundle = regexp.MustCompile(`^\s*bundleID="(.*)"`)
	lsExec   = regexp.MustCompile(`^\s*executable path="(.*)"`)
	lsPID    = regexp.MustCompile(`^\s*pid = (\d+)`)
)

func parseLSAppInfo(out []byte) []Proc {
	var (
		apps []Proc
		cur  *Proc
	)

	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()

		if m := lsHeader.FindStringSubmatch(line); m != nil {
			apps = append(apps, Proc{Name: m[1]})
			cur = &apps[len(apps)-1]

			continue
		}

		if cur == nil {
			continue
		}

		if m := lsBundle.FindStringSubmatch(line); m != nil {
			cur.BundleID = m[1]
		} else if m := lsExec.FindStringSubmatch(line); m != nil {
			cur.Path = m[1]
		} else if m := lsPID.FindStringSubmatch(line); m != nil {
			cur.PID, _ = strconv.Atoi(m[1])
		}
	}

	return apps
}

func mergeApps(procs, apps []Proc) []Proc {
	byPID := make(map[int]int, len(procs))
	for i, p := range procs {
		byPID[p.PID] = i
	}

	for _, app := range apps {
		i, ok := byPID[app.PID]
		if !ok {
			procs = append(procs, app)

			continue
		}

		procs[i].Name = app.Name
		procs[i].BundleID = app.BundleID

		if procs[i].Path == "" {
			procs[i].Path = app.Path
		}
	}

	return procs
}

// Snapshot is the set of processes running at one moment.
type Snapshot struct {
	procs []Proc
}

// NewSnapshot builds a snapshot from a process list.
func NewSnapshot(procs []Proc) Snapshot {
	return Snapshot{procs: procs}
}

// App reports whether the application is running.
func (s Snapshot) App(app core.App) bool {
	for _, p := range s.procs {
		if p.BundleID != "" && matchesBundle(app, p.BundleID) {
			return true
		}

		for _, bundle := range app.Bundles {
			if strings.Contains(p.Path, "/"+bundle+"/") {
				return true
			}
		}
	}

	return false
}

func matchesBundle(app core.App, id string) bool {
	for _, want := range app.BundleIDs {
		if strings.EqualFold(id, want) {
			return true
		}
	}

	if app.BundlePrefix == "" || !hasPrefixFold(id, app.BundlePrefix) {
		return false
	}

	for _, except := range app.Except {
		if strings.EqualFold(id, except) {
			return false
		}
	}

	return true
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// appBinary is what the executable path of an application contains.
const appBinary = ".app/Contents/MacOS/"

// Blind reports whether the snapshot cannot tell which applications
// are running by identifier or name: applications run, but none of
// them carries either (the tool that knows them did not answer, as
// happens without a graphical session). Folders named after an
// application cannot be matched then, and must be treated as possibly
// in use.
func (s Snapshot) Blind() bool {
	apps := false

	for _, p := range s.procs {
		if p.BundleID != "" || p.Name != "" {
			return false
		}

		if strings.Contains(p.Path, appBinary) {
			apps = true
		}
	}

	return apps
}

// AnyApp returns the name of the first running application of the list.
func (s Snapshot) AnyApp(apps []core.App) string {
	for _, app := range apps {
		if s.App(app) {
			return app.Name
		}
	}

	return ""
}

// Owner returns the name of a running application whose bundle
// identifier or name equals the given directory name, ignoring case.
// Cache and log folders are named after one or the other.
func (s Snapshot) Owner(dirName string) string {
	for _, p := range s.procs {
		if p.BundleID != "" && strings.EqualFold(p.BundleID, dirName) {
			return displayName(p)
		}

		if p.Name != "" && strings.EqualFold(p.Name, dirName) {
			return p.Name
		}
	}

	return ""
}

// Process returns the name of the running process of that id, when
// there is one: its application's name, its bundle identifier, or the
// name of its executable.
func (s Snapshot) Process(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}

	for _, p := range s.procs {
		if p.PID == pid {
			return displayName(p), true
		}
	}

	return "", false
}

func displayName(p Proc) string {
	if p.Name != "" {
		return p.Name
	}

	if p.BundleID != "" {
		return p.BundleID
	}

	return filepath.Base(p.Path)
}
