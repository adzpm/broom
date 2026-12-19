package bench

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The summary: for every pair of commands and every mode (cold, warm), on
// every runner, the median and spread of each command's wall-clock time,
// the ratio of the medians with a 95% bootstrap interval, and what that
// says: one is faster, or there is no measurable difference (the interval
// holds 1). Then the same across runners: a conclusion holds only if every
// runner says the same.

// hyperfineExport is the part of hyperfine's --export-json this reads:
// schema 2 (hyperfine 2), one measurement per run, and schema 1 (times,
// and the mean user and system time).
type hyperfineExport struct {
	Results []struct {
		Command      string `json:"command"`
		Measurements []struct {
			Wall   valueUnit `json:"time_wall_clock"`
			CPU    valueUnit `json:"time_cpu"`
			Memory valueUnit `json:"memory_peak_resident"`
			Exit   int       `json:"exit_code"`
		} `json:"measurements"`
		Times     []float64 `json:"times"`
		User      float64   `json:"user"`
		System    float64   `json:"system"`
		ExitCodes []int     `json:"exit_codes"`
	} `json:"results"`
}

type valueUnit struct {
	Value float64 `json:"value"`
}

// run is one timed run.
type run struct {
	wall, cpu, memory float64
	exit              int
}

// runs gives the runs of an export, whatever its schema.
func (h *hyperfineExport) runs() []run {
	var out []run

	for _, r := range h.Results {
		for _, m := range r.Measurements {
			out = append(out, run{wall: m.Wall.Value, cpu: m.CPU.Value, memory: m.Memory.Value, exit: m.Exit})
		}

		for i, t := range r.Times {
			x := run{wall: t, cpu: r.User + r.System}
			if i < len(r.ExitCodes) {
				x.exit = r.ExitCodes[i]
			}

			out = append(out, x)
		}
	}

	return out
}

// Sample is the runs of one command in one mode on one runner.
type Sample struct {
	Runner string    `json:"runner"`
	Pair   string    `json:"pair"`
	Mode   string    `json:"mode"`
	Tool   string    `json:"tool"`
	Times  []float64 `json:"times"`
	CPU    []float64 `json:"cpu"`    // user + system, seconds, per run
	Memory []float64 `json:"memory"` // peak resident bytes, per run (hyperfine 2)
	Failed int       `json:"exited_nonzero"`
}

// Stats sums up a sample.
type Stats struct {
	N      int     `json:"n"`
	Median float64 `json:"median"`
	P25    float64 `json:"p25"`
	P75    float64 `json:"p75"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	CPU    float64 `json:"cpu_median"`
	Memory float64 `json:"memory_median"`
	Failed int     `json:"failed"`
}

// Comparison is one pair in one mode on one runner.
type Comparison struct {
	Runner string           `json:"runner"`
	Pair   string           `json:"pair"`
	Mode   string           `json:"mode"`
	Stats  map[string]Stats `json:"stats"`
	// Ratio is the median of the second tool over the first's, with its
	// 95% bootstrap interval; Verdict reads it.
	First, Second string  `json:"-"`
	Ratio         float64 `json:"ratio"`
	Low           float64 `json:"ratio_low"`
	High          float64 `json:"ratio_high"`
	Verdict       string  `json:"verdict"`
	// Main is the same for broom built from the commit (broom-main), when
	// it was timed: Mole's median over its median.
	Main *Ratio `json:"main,omitempty"`
}

// Ratio is a ratio of medians with its 95% bootstrap interval and verdict.
type Ratio struct {
	Ratio   float64 `json:"ratio"`
	Low     float64 `json:"ratio_low"`
	High    float64 `json:"ratio_high"`
	Verdict string  `json:"verdict"`
}

// ratioOf is median(b)/median(a), its interval, and what it says of a.
func ratioOf(a, b []float64, name string) Ratio {
	r := Ratio{Ratio: median(b) / median(a)}
	r.Low, r.High = bootstrap(a, b)

	switch {
	case r.Low > 1:
		r.Verdict = name + " faster"
	case r.High < 1:
		r.Verdict = "Mole faster"
	default:
		r.Verdict = "no measurable difference"
	}

	return r
}

func summaryMain(args []string) error {
	fl := flag.NewFlagSet("summary", flag.ContinueOnError)
	in := fl.String("in", "", "folder holding one results folder per runner")
	out := fl.String("out", "", "where to write summary.md and summary.json")

	if err := fl.Parse(args); err != nil {
		return err
	}

	if *in == "" || *out == "" {
		return errUsage
	}

	samples, err := readSamples(*in)
	if err != nil {
		return err
	}

	if len(samples) == 0 {
		return fmt.Errorf("%w below %s", errNoTimings, *in)
	}

	comps := compare(samples)

	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(map[string]any{"samples": samples, "comparisons": comps}, "", "  ")
	if err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(*out, "summary.json"), append(data, '\n'), 0o644); err != nil {
		return err
	}

	md := markdown(*in, comps)

	return os.WriteFile(filepath.Join(*out, "summary.md"), []byte(md), 0o644)
}

// readSamples reads <in>/<runner>/timings/<pair>/<mode>/<round>-<tool>.json.
func readSamples(in string) ([]*Sample, error) {
	byKey := map[string]*Sample{}

	err := filepath.WalkDir(in, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".json") {
			return err
		}

		rel, _ := filepath.Rel(in, p)
		parts := strings.Split(filepath.ToSlash(rel), "/")

		if len(parts) != 5 || parts[1] != "timings" {
			return nil
		}

		runner, pair, mode := parts[0], parts[2], parts[3]
		_, tool, ok := strings.Cut(strings.TrimSuffix(parts[4], ".json"), "-")

		if !ok {
			return nil
		}

		var h hyperfineExport
		if err := readJSON(p, &h); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}

		key := strings.Join([]string{runner, pair, mode, tool}, "\x00")
		s := byKey[key]

		if s == nil {
			s = &Sample{Runner: runner, Pair: pair, Mode: mode, Tool: tool}
			byKey[key] = s
		}

		for _, r := range h.runs() {
			// A run that ended with an error is counted and kept: Mole's
			// purge exits 1 when, after its whole scan, it skipped a
			// folder in use. Its time is that of the same work.
			if r.exit != 0 {
				s.Failed++
			}

			s.Times = append(s.Times, r.wall)
			s.CPU = append(s.CPU, r.cpu)
			s.Memory = append(s.Memory, r.memory)
		}

		return nil
	})

	samples := make([]*Sample, 0, len(byKey))
	for _, s := range byKey {
		samples = append(samples, s)
	}

	sort.Slice(samples, func(i, j int) bool {
		a, b := samples[i], samples[j]

		return a.Runner+a.Pair+a.Mode+a.Tool < b.Runner+b.Pair+b.Mode+b.Tool
	})

	return samples, err
}

func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return math.NaN()
	}

	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))

	return sorted[lo] + (sorted[hi]-sorted[lo])*(pos-float64(lo))
}

func median(xs []float64) float64 {
	s := slices.Clone(xs)
	slices.Sort(s)

	return quantile(s, 0.5)
}

func stats(s *Sample) Stats {
	t := slices.Clone(s.Times)
	slices.Sort(t)

	st := Stats{N: len(t), Failed: s.Failed}
	if len(t) == 0 {
		return st
	}

	st.Median = quantile(t, 0.5)
	st.P25 = quantile(t, 0.25)
	st.P75 = quantile(t, 0.75)
	st.Min = t[0]
	st.Max = t[len(t)-1]

	st.CPU = median(s.CPU)
	if len(s.Memory) > 0 {
		st.Memory = median(s.Memory)
	}

	return st
}

// bootstrap gives the 95% interval of median(b)/median(a), from 10,000
// resamples with a fixed seed, so the summary is the same every time.
func bootstrap(a, b []float64) (float64, float64) {
	if len(a) == 0 || len(b) == 0 {
		return math.NaN(), math.NaN()
	}

	r := rand.New(rand.NewPCG(1, 2))
	ratios := make([]float64, 10000)
	ra := make([]float64, len(a))
	rb := make([]float64, len(b))

	for i := range ratios {
		for j := range ra {
			ra[j] = a[r.IntN(len(a))]
		}

		for j := range rb {
			rb[j] = b[r.IntN(len(b))]
		}

		ratios[i] = median(rb) / median(ra)
	}

	slices.Sort(ratios)

	return quantile(ratios, 0.025), quantile(ratios, 0.975)
}

// pairs: which tools of a pair are compared, first over second. A pair's
// folder holds the timings of its tools; the first tool named here is the
// reference (broom's release).
var pairOrder = []string{"broom", "mole", "mole-sudo", "broom-main", "broom-home"}

// orderOf: the place of a tool in the tables; one not named comes last.
func orderOf(tool string) int {
	if i := slices.Index(pairOrder, tool); i >= 0 {
		return i
	}

	return len(pairOrder)
}

func compare(samples []*Sample) []Comparison {
	type key struct{ runner, pair, mode string }

	groups := map[key]map[string]*Sample{}

	var keys []key

	for _, s := range samples {
		k := key{s.Runner, s.Pair, s.Mode}
		if groups[k] == nil {
			groups[k] = map[string]*Sample{}
			keys = append(keys, k)
		}

		groups[k][s.Tool] = s
	}

	comps := make([]Comparison, 0, len(keys))

	for _, k := range keys {
		g := groups[k]
		c := Comparison{Runner: k.runner, Pair: k.pair, Mode: k.mode, Stats: map[string]Stats{}}

		for tool, s := range g {
			c.Stats[tool] = stats(s)
		}

		a, b := g["broom"], g["mole"]
		if a != nil && b != nil && len(a.Times) > 0 && len(b.Times) > 0 {
			c.First, c.Second = "broom", "mole"
			r := ratioOf(a.Times, b.Times, "broom")
			c.Ratio, c.Low, c.High, c.Verdict = r.Ratio, r.Low, r.High, r.Verdict
		}

		if m := g["broom-main"]; m != nil && b != nil && len(m.Times) > 0 && len(b.Times) > 0 {
			r := ratioOf(m.Times, b.Times, "broom-main")
			c.Main = &r
		}

		comps = append(comps, c)
	}

	return comps
}

func secs(v float64) string {
	switch {
	case math.IsNaN(v):
		return "–"
	case v < 1:
		return fmt.Sprintf("%.0f ms", v*1000)
	case v < 10:
		return fmt.Sprintf("%.2f s", v)
	default:
		return fmt.Sprintf("%.1f s", v)
	}
}

func markdown(in string, comps []Comparison) string {
	var b strings.Builder

	b.WriteString(versions(in))

	type pm struct{ pair, mode string }

	var order []pm

	seen := map[pm]bool{}

	for _, c := range comps {
		k := pm{c.Pair, c.Mode}
		if !seen[k] {
			seen[k] = true
			order = append(order, k)
		}
	}

	for _, k := range order {
		fmt.Fprintf(&b, "### %s, %s\n\n", k.pair, k.mode)
		b.WriteString("| Runner | Command | n | Median | p25–p75 | Min–max | CPU (median) | Memory (median) " +
			"| Mole / broom (95% interval) | Verdict |\n")
		b.WriteString("|---|---|---|---|---|---|---|---|---|---|\n")

		verdicts := map[string]bool{}

		for _, c := range comps {
			if c.Pair == k.pair && c.Mode == k.mode {
				writeRows(&b, c, verdicts)
			}
		}

		b.WriteString(across(comps, k.pair, k.mode))

		switch len(verdicts) {
		case 0:
			b.WriteString("\n")
		case 1:
			for v := range verdicts {
				fmt.Fprintf(&b, "\nEvery runner: %s.\n\n", v)
			}
		default:
			b.WriteString("\nThe runners do not agree: no conclusion.\n\n")
		}
	}

	b.WriteString(startupTable(in))
	b.WriteString(extraTables(in))
	b.WriteString(findingsTables(in))

	return b.String()
}

// writeRows writes the rows of one comparison, one per command, and notes
// its verdict.
func writeRows(b *strings.Builder, c Comparison, verdicts map[string]bool) {
	tools := make([]string, 0, len(c.Stats))
	for t := range c.Stats {
		tools = append(tools, t)
	}

	slices.SortFunc(tools, func(x, y string) int { return orderOf(x) - orderOf(y) })

	for _, t := range tools {
		s := c.Stats[t]
		ratio, verdict := "", ""

		if t == c.First && c.Verdict != "" {
			ratio = fmt.Sprintf("%.2f (%.2f–%.2f)", c.Ratio, c.Low, c.High)
			verdict = c.Verdict
			verdicts[c.Verdict] = true
		}

		// broom built from the commit, against Mole: shown on its row, not
		// counted in the verdict of the release.
		if t == "broom-main" && c.Main != nil {
			ratio = fmt.Sprintf("%.2f (%.2f–%.2f)", c.Main.Ratio, c.Main.Low, c.Main.High)
			verdict = c.Main.Verdict
		}

		failed := ""
		if s.Failed > 0 {
			failed = fmt.Sprintf(" (%d exit≠0)", s.Failed)
		}

		fmt.Fprintf(b, "| %s | %s | %d%s | %s | %s–%s | %s–%s | %s | %.0f MB | %s | %s |\n",
			c.Runner, t, s.N, failed, secs(s.Median), secs(s.P25), secs(s.P75), secs(s.Min), secs(s.Max),
			secs(s.CPU), s.Memory/1e6, ratio, verdict)
	}
}

// extraTables copies the small tables the script wrote per runner
// (memory, start-up, install size) into one table each.
func extraTables(in string) string {
	var b strings.Builder

	for _, name := range []string{"memory.tsv", "startup.tsv", "sizes.tsv"} {
		files, _ := filepath.Glob(filepath.Join(in, "*", name))
		if len(files) == 0 {
			continue
		}

		sort.Strings(files)
		fmt.Fprintf(&b, "### %s\n\n", strings.TrimSuffix(name, ".tsv"))

		header := false

		for _, f := range files {
			runner := filepath.Base(filepath.Dir(f))
			rows := medianRows(f)

			for i, row := range rows {
				if i == 0 {
					if !header {
						fmt.Fprintf(&b, "| runner | %s |\n|---|%s\n",
							strings.Join(row, " | "), strings.Repeat("---|", len(row)))

						header = true
					}

					continue
				}

				fmt.Fprintf(&b, "| %s | %s |\n", runner, strings.Join(row, " | "))
			}
		}

		b.WriteString("\n")
	}

	return b.String()
}

// medianRows reads a tab-separated table whose first columns name a
// measurement and whose last columns are numbers, one row per repetition,
// and gives one row per measurement with the median of every number and
// the count of repetitions.
func medianRows(path string) [][]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var (
		header []string
		order  []string
		groups = map[string][][]float64{}
		labels = map[string][]string{}
	)

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		cols := strings.Split(sc.Text(), "\t")
		if header == nil {
			header = cols

			continue
		}

		var lab []string

		var nums []float64

		for _, c := range cols {
			if v, err := strconv.ParseFloat(c, 64); err == nil && len(lab) > 0 {
				nums = append(nums, v)
			} else if len(nums) == 0 {
				lab = append(lab, c)
			}
		}

		k := strings.Join(lab, "\t")
		if _, ok := groups[k]; !ok {
			order = append(order, k)
			labels[k] = lab
		}

		groups[k] = append(groups[k], nums)
	}

	rows := [][]string{append(slices.Clone(header), "n")}

	for _, k := range order {
		row := slices.Clone(labels[k])
		reps := groups[k]

		for col := range reps[0] {
			var xs []float64

			for _, r := range reps {
				if col < len(r) {
					xs = append(xs, r[col])
				}
			}

			row = append(row, strconv.FormatFloat(median(xs), 'f', -1, 64))
		}

		rows = append(rows, append(row, strconv.Itoa(len(reps))))
	}

	return rows
}

// findingsTables sums up the coverage of each runner: for every group and
// kind of the data, its size by our walk and how much of it each tool
// listed, in GB, and what each listed outside the data. The data is the
// same on every runner; a runner whose figures differ from the first's is
// shown too.
func findingsTables(in string) string {
	files, _ := filepath.Glob(filepath.Join(in, "*", "coverage.json"))
	sort.Strings(files)

	var b strings.Builder

	var first string

	for _, f := range files {
		var c Coverage
		if err := readJSON(f, &c); err != nil {
			fmt.Fprintf(&b, "%s: %v\n\n", f, err)

			continue
		}

		table := coverageTable(&c)
		if table == first {
			fmt.Fprintf(&b, "### What each found, %s\n\nThe same as above.\n\n", filepath.Base(filepath.Dir(f)))

			continue
		}

		if first == "" {
			first = table
		}

		fmt.Fprintf(&b, "### What each found, %s\n\n%s\n", filepath.Base(filepath.Dir(f)), table)
	}

	return b.String()
}

func coverageTable(c *Coverage) string {
	type key struct{ group, kind string }

	var order []key

	alloc := map[key]int64{}
	covered := map[key]map[string]int64{}
	count := map[key]int{}

	for _, it := range c.Items {
		k := key{it.Group, it.Kind}
		if _, ok := alloc[k]; !ok {
			order = append(order, k)
			covered[k] = map[string]int64{}
		}

		alloc[k] += it.Allocated
		count[k]++

		for t, v := range it.Covered {
			covered[k][t] += v
		}
	}

	var b strings.Builder

	// broom's listing apart from its preselection, as its own column.
	const listed, selected, notSelected = "broom", "broom (selected for you)", "broom, listed and not selected"

	tools := slices.Clone(c.Tools)
	if slices.Contains(tools, listed) && slices.Contains(tools, selected) {
		tools = slices.Insert(tools, slices.Index(tools, selected)+1, notSelected)

		for _, k := range order {
			covered[k][notSelected] = covered[k][listed] - covered[k][selected]
		}
	}

	fmt.Fprintf(&b, "| Group | What | Items | Size (GB) | %s |\n|---|---|---|---|%s\n",
		strings.Join(tools, " | "), strings.Repeat("---|", len(tools)))

	for _, k := range order {
		fmt.Fprintf(&b, "| %s | %s | %d | %.2f |", k.group, k.kind, count[k], float64(alloc[k])/1e9)

		for _, t := range tools {
			fmt.Fprintf(&b, " %.2f |", float64(covered[k][t])/1e9)
		}

		b.WriteString("\n")
	}

	b.WriteString("| | outside the data: entries, GB as the tool gives it | | |")

	for _, t := range tools {
		o := c.Outside[t]
		fmt.Fprintf(&b, " %d, %.2f |", o.Entries, float64(o.Bytes)/1e9)
	}

	b.WriteString("\n")

	return b.String()
}

// versions: what each runner measured, from its env.txt.
func versions(in string) string {
	files, _ := filepath.Glob(filepath.Join(in, "*", "env.txt"))
	sort.Strings(files)

	keys := []string{"image", "macos", "cpu", "broom", "mole", "mole_script", "hyperfine", "gtimeout", "spotlight",
		"started", "finished"}

	var b strings.Builder

	fmt.Fprintf(&b, "| runner | %s |\n|---|%s\n", strings.Join(keys, " | "), strings.Repeat("---|", len(keys)))

	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}

		vals := map[string]string{}

		for line := range strings.SplitSeq(string(data), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				vals[k] = v
			}
		}

		row := make([]string, 0, len(keys))
		for _, k := range keys {
			row = append(row, vals[k])
		}

		fmt.Fprintf(&b, "| %s | %s |\n", filepath.Base(filepath.Dir(f)), strings.Join(row, " | "))
	}

	return b.String() + "\n"
}

// across: one line under a table, the ranges over the runners: of the
// ratio and its intervals, and of each tool's medians, as the doc quotes
// them (never rounded: two decimals for ratios, the medians as printed).
func across(comps []Comparison, pair, mode string) string {
	var ratios, lows, highs []float64

	medians := map[string][]float64{}

	for _, c := range comps {
		if c.Pair != pair || c.Mode != mode {
			continue
		}

		if c.Verdict != "" {
			ratios = append(ratios, c.Ratio)
			lows = append(lows, c.Low)
			highs = append(highs, c.High)
		}

		for t, st := range c.Stats {
			medians[t] = append(medians[t], st.Median)
		}
	}

	if len(ratios) == 0 {
		return ""
	}

	tools := make([]string, 0, len(medians))
	for t := range medians {
		tools = append(tools, t)
	}

	slices.SortFunc(tools, func(x, y string) int { return orderOf(x) - orderOf(y) })

	var parts []string
	for _, t := range tools {
		parts = append(parts, fmt.Sprintf("%s %s–%s", t, secs(slices.Min(medians[t])), secs(slices.Max(medians[t]))))
	}

	return fmt.Sprintf("\nOver the runners: Mole / broom %.2f–%.2f (intervals from %.2f to %.2f); medians %s.\n",
		slices.Min(ratios), slices.Max(ratios), slices.Min(lows), slices.Max(highs), strings.Join(parts, ", "))
}

// startupTable: the start-up of each tool on each runner (median of its
// runs), with the ratio Mole over broom, its 95% bootstrap interval and the
// verdict, read from startup.tsv.
func startupTable(in string) string {
	files, _ := filepath.Glob(filepath.Join(in, "*", "startup.tsv"))
	sort.Strings(files)

	if len(files) == 0 {
		return ""
	}

	var b strings.Builder

	b.WriteString("### start-up\n\n" +
		"| Runner | n | broom (median) | Mole (median) | Mole / broom (95% interval) | Verdict |\n" +
		"|---|---|---|---|---|---|\n")

	for _, f := range files {
		times := map[string][]float64{}

		for i, row := range readTSV(f) {
			if i == 0 || len(row) < 3 {
				continue
			}

			if v, err := strconv.ParseFloat(row[2], 64); err == nil {
				times[row[0]] = append(times[row[0]], v)
			}
		}

		a, m := times["broom"], times["mole"]
		if len(a) == 0 || len(m) == 0 {
			continue
		}

		lo, hi := bootstrap(a, m)
		verdict := "no measurable difference"

		switch {
		case lo > 1:
			verdict = "broom faster"
		case hi < 1:
			verdict = "Mole faster"
		}

		fmt.Fprintf(&b, "| %s | %d | %s | %s | %.2f (%.2f–%.2f) | %s |\n", filepath.Base(filepath.Dir(f)), len(a),
			secs(median(a)), secs(median(m)), median(m)/median(a), lo, hi, verdict)
	}

	return b.String() + "\n"
}

func readTSV(path string) [][]string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var rows [][]string

	for line := range strings.SplitSeq(strings.TrimRight(string(data), "\n"), "\n") {
		rows = append(rows, strings.Split(line, "\t"))
	}

	return rows
}
