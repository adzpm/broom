package bench

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// What each tool found, measured by one walk of our own: for every item of
// the manifest, the space (allocated blocks, a file with several names
// once) of its files that lie in or below a path a tool listed. A tool that
// lists a folder above an item covers all of it; one that lists part of
// it covers that part. The tools' own size figures are kept beside it.

// Listing is what one tool listed.
type Listing struct {
	Label string `json:"label"`
	// Paths it listed, absolute, with the size it gave for each (-1: none).
	Paths map[string]int64 `json:"-"`
	// Its own total, as it printed it, in bytes.
	OwnTotal int64 `json:"own_total"`
	Entries  int   `json:"entries"`
}

// Coverage is the result of cover.
type Coverage struct {
	Tools []string       `json:"tools"`
	Items []ItemCoverage `json:"items"`
	// Outside: for each tool, what it listed outside the data of the
	// benchmark (the runner's own caches), its entries and its own sizes.
	Outside map[string]OutsideList `json:"outside"`
	Totals  map[string]ToolTotal   `json:"totals"`
}

// ItemCoverage is one item: its size by our walk, and what of it each tool covered.
type ItemCoverage struct {
	Item

	Allocated int64            `json:"allocated"`
	Covered   map[string]int64 `json:"covered"`
	// Entries: how many of a tool's listed paths lie in or above the item.
	Entries map[string]int `json:"entries"`
}

// OutsideList is what a tool listed beyond the benchmark's data.
type OutsideList struct {
	Entries int      `json:"entries"`
	Bytes   int64    `json:"bytes"`
	Sample  []string `json:"sample"`
}

// ToolTotal sums up one tool.
type ToolTotal struct {
	OwnTotal int64 `json:"own_total"`
	Entries  int   `json:"entries"`
}

func coverMain(args []string) error {
	fl := flag.NewFlagSet("cover", flag.ContinueOnError)
	manifest := fl.String("manifest", "", "the manifest home wrote")
	out := fl.String("out", "", "where to write the coverage")

	if err := fl.Parse(args); err != nil {
		return err
	}

	if *manifest == "" || *out == "" || fl.NArg() == 0 {
		return errUsage
	}

	var m Manifest
	if err := readJSON(*manifest, &m); err != nil {
		return err
	}

	var listings []*Listing

	for _, a := range fl.Args() {
		label, rest, ok := strings.Cut(a, "=")
		format, file, ok2 := strings.Cut(rest, ":")

		if !ok || !ok2 {
			return fmt.Errorf("%w: %s", errArgument, a)
		}

		l, err := readListing(label, format, file, m.Home)
		if err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}

		listings = append(listings, l)
	}

	c, err := cover(&m, listings)
	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(*out, append(data, '\n'), 0o644)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	return json.Unmarshal(data, v)
}

var (
	ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	// A size as Mole prints it: 1.20GB, 850.6MB, 12KB, 0B.
	moleSize = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s?(B|KB|MB|GB|TB)\b`)
)

// parseMoleSize reads a size Mole printed (decimal units).
func parseMoleSize(s string) int64 {
	m := moleSize.FindStringSubmatch(s)
	if m == nil {
		return -1
	}

	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return -1
	}

	mult := map[string]float64{"B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12}[m[2]]

	return int64(v * mult)
}

func untilde(p, home string) string {
	if p == "~" {
		return home
	}

	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}

	return p
}

// readListing reads one tool's output in one of the formats:
//
//	broom-json      broom scan --json: findings[].path and size
//	broom-selected  the same, only what broom selects for you
//	mole-list       ~/.config/mole/clean-list.txt of mo clean --dry-run: "path  # size"
//	mole-dry        lines of a dry run naming a path: "[DRY RUN] path, size" (purge)
//	mole-paths      any line holding an absolute or ~ path, with a size after it (uninstall, installer)
//	mole-analyze    mo analyze --json: large_files[]
func readListing(label, format, file, home string) (*Listing, error) {
	l := &Listing{Label: label, Paths: map[string]int64{}}

	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}

	switch format {
	case "broom-json", "broom-selected":
		err = l.readBroom(data, format == "broom-selected")
	case "mole-analyze":
		err = l.readMoleAnalyze(data)
	case "mole-list", "mole-dry", "mole-paths":
		l.readMoleLines(data, format, home)
	case "mole-installer":
		l.readMoleInstaller(data, home)
	default:
		err = fmt.Errorf("%w %q", errFormat, format)
	}

	return l, err
}

func (l *Listing) readBroom(data []byte, selectedOnly bool) error {
	var v struct {
		Findings []struct {
			Path     string `json:"path"`
			Size     int64  `json:"size"`
			Selected bool   `json:"selected"`
		} `json:"findings"`
	}

	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}

	for _, f := range v.Findings {
		if selectedOnly && !f.Selected || !strings.HasPrefix(f.Path, "/") {
			continue // not selected, or not a path (docker:..., simctl:...)
		}

		l.add(f.Path, f.Size)
	}

	return nil
}

func (l *Listing) readMoleAnalyze(data []byte) error {
	var v struct {
		LargeFiles []struct {
			Path string `json:"path"`
			Size int64  `json:"size"`
		} `json:"large_files"`
	}

	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}

	for _, f := range v.LargeFiles {
		l.add(f.Path, f.Size)
	}

	return nil
}

// installerRow is a row of mo installer: the file's name, its size, and
// where it is ("Downloads", "Desktop"...).
var installerRow = regexp.MustCompile(`^\s*(?:[●○]\s+)?(\S.*?)\s{2,}([0-9.]+\s?[KMGT]?B)\s*\|\s*(\S.*?)\s*$`)

// readMoleInstaller reads the rows of mo installer. A row names a file in
// one of the user's folders; the folders of other places (Homebrew, Mail)
// are not in the data, and are kept as they are named.
func (l *Listing) readMoleInstaller(data []byte, home string) {
	for line := range strings.SplitSeq(ansi.ReplaceAllString(string(data), ""), "\n") {
		m := installerRow.FindStringSubmatch(line)
		if m == nil {
			continue
		}

		dir := m[3]
		switch dir {
		case "Downloads", "Desktop", "Documents":
			dir = filepath.Join(home, dir)
		}

		l.add(filepath.Join(dir, m[1]), parseMoleSize(m[2]))
	}
}

// readMoleLines reads what Mole printed, line by line. The paths under a
// heading that says they are kept ("Personal data kept"), and a line that
// says one is kept or could not be removed, are not what it found to remove.
func (l *Listing) readMoleLines(data []byte, format, home string) {
	sc := bufio.NewScanner(strings.NewReader(ansi.ReplaceAllString(string(data), "")))
	sc.Buffer(make([]byte, 1<<20), 1<<20)

	kept := false

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if heading(line) {
			kept = strings.Contains(strings.ToLower(line), "kept")

			continue
		}

		if kept || strings.Contains(line, "Kept (") || strings.Contains(line, "Could not remove") ||
			strings.Contains(line, "denied access") {
			continue
		}

		if p, size, ok := moleLine(format, line, home); ok {
			l.add(p, size)
		}
	}
}

// heading: a line that starts a section of Mole's output ("Files to be
// removed:", "Personal data kept", "=== App caches ===").
func heading(line string) bool {
	if line == "" || pathStart.MatchString(line) {
		return false
	}

	return strings.HasSuffix(line, ":") || strings.HasPrefix(line, "Personal data") || strings.HasPrefix(line, "===")
}

// moleLine reads a path and its size from a line Mole printed.
func moleLine(format, line, home string) (string, int64, bool) {
	switch format {
	case "mole-list":
		return moleListLine(line, home)
	case "mole-dry":
		return moleDryLine(line, home)
	default:
		return molePathLine(line, home)
	}
}

// moleListLine: "path  # size" in clean-list.txt.
func moleListLine(line, home string) (string, int64, bool) {
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "===") {
		return "", 0, false
	}

	p, size, _ := strings.Cut(line, "  # ")

	return untilde(strings.TrimSpace(p), home), parseMoleSize(size), true
}

// moleDryLine: "[DRY RUN] path, size" of mo purge --dry-run.
func moleDryLine(line, home string) (string, int64, bool) {
	_, rest, ok := strings.Cut(line, "[DRY RUN] ")
	if !ok {
		return "", 0, false
	}

	before, after, ok := strings.CutLast(rest, ", ")
	if !ok {
		return untilde(rest, home), -1, true
	}

	return untilde(before, home), parseMoleSize(after), true
}

// pathStart finds where a path starts in a line: "~/", or "/" followed by
// one of the places the data is in.
var pathStart = regexp.MustCompile(`~/|/(?:Users|Applications|Library|private)/`)

// molePathLine: a line holding a path of the home or /Applications, with
// perhaps a size after it ("path, 12.3MB", "path · 12.3MB", "path (12.3MB)").
func molePathLine(line, home string) (string, int64, bool) {
	loc := pathStart.FindStringIndex(line)
	if loc == nil {
		return "", 0, false
	}

	rest := line[loc[0]:]
	size := int64(-1)

	for _, sep := range []string{", ", " · ", " (", " | ", "  "} {
		if k := strings.LastIndex(rest, sep); k > 0 {
			if s := parseMoleSize(rest[k:]); s >= 0 {
				size = s
				rest = rest[:k]

				break
			}
		}
	}

	return untilde(strings.TrimRight(rest, " ,"), home), size, true
}

func (l *Listing) add(p string, size int64) {
	p = filepath.Clean(p)
	if _, dup := l.Paths[p]; !dup {
		l.Entries++
		if size > 0 {
			l.OwnTotal += size
		}
	}

	l.Paths[p] = size
}

// listedAbove reports whether the path or a folder above it is listed.
func (l *Listing) listedAbove(p string) bool {
	for {
		if _, ok := l.Paths[p]; ok {
			return true
		}

		parent := filepath.Dir(p)
		if parent == p {
			return false
		}

		p = parent
	}
}

func cover(m *Manifest, listings []*Listing) (*Coverage, error) {
	c := &Coverage{Outside: map[string]OutsideList{}, Totals: map[string]ToolTotal{}}
	for _, l := range listings {
		c.Tools = append(c.Tools, l.Label)
		c.Totals[l.Label] = ToolTotal{OwnTotal: l.OwnTotal, Entries: l.Entries}
	}

	seen := map[[2]uint64]bool{}
	inData := map[string]map[string]bool{}

	for _, l := range listings {
		inData[l.Label] = map[string]bool{}
	}

	// An item inside another (a project's node_modules in the project) is
	// measured as itself, not as part of the one around it.
	inner := map[string][]string{}

	for _, it := range m.Items {
		for _, o := range m.Items {
			if strings.HasPrefix(o.Path, it.Path+"/") {
				inner[it.Path] = append(inner[it.Path], o.Path)
			}
		}
	}

	for _, it := range m.Items {
		ic, err := coverItem(it, listings, seen, inner[it.Path])
		if err != nil {
			return nil, err
		}

		for _, l := range listings {
			for lp := range l.Paths {
				if within(lp, inner[it.Path]) {
					continue
				}

				if lp == it.Path || strings.HasPrefix(lp, it.Path+"/") || strings.HasPrefix(it.Path, lp+"/") {
					ic.Entries[l.Label]++
					inData[l.Label][lp] = true
				}
			}
		}

		c.Items = append(c.Items, ic)
	}

	for _, l := range listings {
		c.Outside[l.Label] = outside(l, inData[l.Label])
	}

	return c, nil
}

// within reports whether a path is one of the folders or below one.
func within(p string, folders []string) bool {
	for _, f := range folders {
		if p == f || strings.HasPrefix(p, f+"/") {
			return true
		}
	}

	return false
}

// coverItem walks one item: its allocated size, and what of it each listing
// covers. A file with several names counts once, where it is met first.
func coverItem(it Item, listings []*Listing, seen map[[2]uint64]bool, inner []string) (ItemCoverage, error) {
	ic := ItemCoverage{Item: it, Covered: map[string]int64{}, Entries: map[string]int{}}

	before := map[string]bool{}
	for _, b := range it.Before {
		before[b] = true
	}

	err := filepath.WalkDir(it.Path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() && (d.Name() == ".git" || slices.Contains(inner, p)) {
			return filepath.SkipDir
		}

		if rel, _ := filepath.Rel(it.Path, p); before[rel] {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return nil
		}

		key := [2]uint64{uint64(int64(st.Dev)), st.Ino}
		if seen[key] {
			return nil
		}

		seen[key] = true
		blocks := st.Blocks * 512
		ic.Allocated += blocks

		for _, l := range listings {
			if l.listedAbove(p) {
				ic.Covered[l.Label] += blocks
			}
		}

		return nil
	})

	return ic, err
}

// outside is what a listing holds beyond the data of the benchmark.
func outside(l *Listing, inData map[string]bool) OutsideList {
	var o OutsideList

	paths := make([]string, 0, len(l.Paths))
	for p := range l.Paths {
		paths = append(paths, p)
	}

	sort.Strings(paths)

	for _, p := range paths {
		if inData[p] {
			continue
		}

		o.Entries++
		if l.Paths[p] > 0 {
			o.Bytes += l.Paths[p]
		}

		if len(o.Sample) < 40 {
			o.Sample = append(o.Sample, p)
		}
	}

	return o
}
