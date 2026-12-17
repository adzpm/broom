// Package simctl is the one place in broom that runs Xcode's simulator
// tool, xcrun simctl, and it does so only for an action the user
// confirmed, never for a scan: simctl starts Apple's simulator service
// when it does not run, which starts a root daemon and mounts runtime
// images, and on its first run after an update Xcode installs system
// components. A scan reads the device set from disk instead (disk.go).
//
// What runs, after a device's folder went to the Trash and that was
// logged: xcodebuild -checkFirstLaunchStatus (which installs nothing),
// "simctl list --json devices", to learn where simctl keeps the
// device's data, and "simctl delete <UDID>" only when that is exactly
// the folder that moved and nothing is there any more. Besides, two
// tools that only read: "id -P" for the account's home folder, and
// "ps" for the simulators that run.
//
// Everything goes through a Runner: System on the real machine, which
// runs each tool by full path; a Sim in a sandbox and in tests. What
// the tools print is read as untrusted.
package simctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adzpm/broom/internal/core"
)

// Errors of this package. Compare with errors.Is.
var (
	// ErrNotInstalled: Xcode, and with it simctl, is not installed.
	ErrNotInstalled = errors.New("the simulator tools of Xcode are not installed")
	// ErrFirstLaunch: xcodebuild -checkFirstLaunchStatus did not
	// report Xcode ready: simctl would install system components.
	ErrFirstLaunch = errors.New("xcodebuild -checkFirstLaunchStatus did not report Xcode ready")
	// ErrTestGuard: a test binary tried to run the real tools.
	ErrTestGuard = errors.New("test binary refused to run xcrun")
	// ErrNotAllowed: the command is not one of the shapes broom runs.
	ErrNotAllowed = errors.New("not a command broom runs")
	// ErrNoAnswer: the tool did not answer within its time and was stopped.
	ErrNoAnswer = errors.New("did not answer and was stopped")
	// ErrTooLong: the tool printed more than broom reads.
	ErrTooLong = errors.New("printed more than broom reads")
	// ErrUnreadable: what a tool printed is not in the form broom reads.
	ErrUnreadable = errors.New("printed something broom cannot read")
	// ErrFailed: the tool answered with a failure.
	ErrFailed = errors.New("simctl failed")
)

// Output is what a command printed and how it ended.
type Output struct {
	Stdout, Stderr string
	Exit           int
}

// Runner runs one command, given as an argument vector whose first
// element names the tool. It returns an error only when the command
// could not be run at all.
type Runner interface {
	Run(ctx context.Context, argv []string) (Output, error)
	// Installed reports whether Xcode's simulator tools are there. It
	// runs nothing.
	Installed() bool
}

// The tools and words of the commands broom runs.
const (
	xcrun      = "xcrun"
	xcodebuild = "xcodebuild"
	toolID     = "id"
	toolPS     = "ps"
	toolSimctl = "simctl"
	verbDelete = "delete"
)

var (
	argvFirstLaunch = []string{xcodebuild, "-checkFirstLaunchStatus"}
	argvDevices     = []string{xcrun, toolSimctl, "list", "--json", "devices"}
	argvAccount     = []string{toolID, "-P"}
	argvProcesses   = []string{toolPS, "-axww", "-o", "args="}
)

// identifier is the form of a device's UDID.
var identifier = regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$`)

// ValidID reports whether id is a UDID of the form simctl gives.
func ValidID(id string) bool { return identifier.MatchString(id) }

// ForgetArgv is the command that makes CoreSimulator forget a device.
func ForgetArgv(udid string) []string { return []string{xcrun, toolSimctl, verbDelete, udid} }

// Allowed reports whether argv is one of the commands broom runs, word
// for word. Never "delete unavailable" or "delete all", nothing about
// runtimes: one device, by its UDID.
func Allowed(argv []string) bool {
	switch {
	case slices.Equal(argv, argvFirstLaunch), slices.Equal(argv, argvDevices),
		slices.Equal(argv, argvAccount), slices.Equal(argv, argvProcesses):
		return true
	case len(argv) == len(ForgetArgv("")) && slices.Equal(argv[:3], ForgetArgv("")[:3]):
		return ValidID(argv[3])
	default:
		return false
	}
}

// Client asks the tools and changes through simctl.
type Client struct {
	run Runner
}

// New builds a client that works through the runner.
func New(run Runner) *Client { return &Client{run: run} }

// Limits of what broom reads.
const (
	maxItems  = 10_000
	maxName   = 256
	maxDetail = 200
)

// Ready says whether simctl may be asked: Xcode is installed, and
// xcodebuild -checkFirstLaunchStatus, which installs nothing, reports
// it ready. Otherwise simctl would install system components on its
// first run (it did on a test Mac: XcodeSystemResources.pkg, and a
// restart of the simulator service).
func (c *Client) Ready(ctx context.Context) error {
	if !c.run.Installed() {
		return ErrNotInstalled
	}

	out, err := c.run.Run(ctx, argvFirstLaunch)
	if err != nil {
		return err
	}

	if out.Exit != 0 {
		return fmt.Errorf("%w (status %d)", ErrFirstLaunch, out.Exit)
	}

	return nil
}

// Listed is a device as simctl lists it: where it keeps its data.
type Listed struct {
	UDID string
	// DataPath is the folder of the device's data, as simctl says:
	// "<the device's folder>/data".
	DataPath string
	State    string
}

// Devices asks simctl for the devices of its default set. Call Ready
// first: this starts the simulator service when it does not run.
func (c *Client) Devices(ctx context.Context) ([]Listed, error) {
	out, err := c.run.Run(ctx, argvDevices)
	if err != nil {
		return nil, err
	}

	if out.Exit != 0 {
		return nil, fmt.Errorf("%w with status %d: %s", ErrFailed, out.Exit, detail(out.Stderr))
	}

	return parseDevices(out.Stdout)
}

// Forget runs "simctl delete <UDID>", the one command that changes
// what CoreSimulator knows. Its caller makes sure the device's data is
// gone first: simctl deletes what it finds.
func (c *Client) Forget(ctx context.Context, argv []string) (core.Ran, error) {
	if !Allowed(argv) || len(argv) != len(ForgetArgv("")) || argv[2] != verbDelete {
		return core.Ran{}, ErrNotAllowed
	}

	out, err := c.run.Run(ctx, argv)
	if err != nil {
		return core.Ran{}, err
	}

	if out.Exit != 0 {
		return core.Ran{}, fmt.Errorf("%w with status %d: %s", ErrFailed, out.Exit, detail(out.Stderr))
	}

	return core.Ran{}, nil
}

// AccountHome is the home folder of the account in the user database,
// whatever HOME says: where CoreSimulator keeps its device set.
func (c *Client) AccountHome(ctx context.Context) (string, error) {
	out, err := c.run.Run(ctx, argvAccount)
	if err != nil {
		return "", err
	}

	// name:password:uid:gid:class:change:expire:gecos:home:shell
	const fields, home = 10, 8

	parts := strings.Split(strings.TrimSpace(out.Stdout), ":")
	if out.Exit != 0 || len(parts) != fields || !filepath.IsAbs(parts[home]) {
		return "", ErrUnreadable
	}

	return filepath.Clean(parts[home]), nil
}

// Running reports whether a simulator runs off a device folder: its
// launchd_sim is started with a file in the device's data. It reads
// the process list; it starts nothing.
func (c *Client) Running(ctx context.Context, folder string) (bool, error) {
	out, err := c.run.Run(ctx, argvProcesses)
	if err != nil {
		return false, err
	}

	if out.Exit != 0 {
		return false, fmt.Errorf("%w: ps exited with status %d", ErrUnreadable, out.Exit)
	}

	mark := filepath.Join(folder, "data") + "/"

	for line := range strings.SplitSeq(out.Stdout, "\n") {
		if strings.Contains(line, mark) {
			return true, nil
		}
	}

	return false, nil
}

// The form of "simctl list --json devices". Xcode 16 names the time of
// the last boot lastBootedAt, later ones lastUsedAt; broom does not
// read it from here.
type listOutput struct {
	Devices map[string][]struct {
		UDID     string `json:"udid"`
		DataPath string `json:"dataPath"` //nolint:tagliatelle // simctl's name
		State    string `json:"state"`
	} `json:"devices"`
}

func parseDevices(text string) ([]Listed, error) {
	var out listOutput

	err := json.Unmarshal([]byte(strings.TrimSpace(text)), &out)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}

	var listed []Listed

	for _, devices := range out.Devices {
		for _, d := range devices {
			if !ValidID(d.UDID) || len(listed) >= maxItems {
				continue // not one broom can name
			}

			path := d.DataPath
			if !filepath.IsAbs(path) || filepath.Clean(path) != path {
				path = "" // not a place broom can compare
			}

			listed = append(listed, Listed{UDID: d.UDID, DataPath: path, State: name(d.State)})
		}
	}

	slices.SortFunc(listed, func(a, b Listed) int { return strings.Compare(a.UDID, b.UDID) })

	return listed, nil
}

// lastBoot reads the time of a device's last boot under every name
// Xcode gave it: lastBootedAt, lastUsedAt. Zero when none is there.
func lastBoot(values map[string]any) time.Time {
	for _, key := range []string{"lastBootedAt", "lastUsedAt"} {
		switch v := values[key].(type) {
		case time.Time:
			return v.UTC()
		case string:
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				return t.UTC()
			}
		}
	}

	return time.Time{}
}

func name(text string) string { return core.OneLine(bound(text, maxName)) }

func detail(text string) string {
	return core.OneLine(bound(strings.Join(strings.Fields(text), " "), maxDetail))
}

func bound(text string, n int) string {
	if len(text) <= n {
		return text
	}

	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}

	return text[:n] + "…"
}
