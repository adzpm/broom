package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// findingJSON is one finding in the JSON output of scan.
type findingJSON struct {
	Module     string `json:"module"`
	Rule       string `json:"rule"`
	Category   string `json:"category"`
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Files      int64  `json:"files"`
	Risk       string `json:"risk"`
	Disposal   string `json:"disposal"`
	Access     string `json:"access"`
	RunningApp string `json:"running_app,omitempty"`
	Note       string `json:"note,omitempty"`
	// Stays says why a listed entry will not go.
	Stays string `json:"stays,omitempty"`
	// Selected tells whether clean without --rule would take the finding.
	Selected bool `json:"selected"`
	// Along is what goes with the entry that its line does not name:
	// "pair" (a simulator device paired with another), "maybe-pair"
	// (one whose pairs could not be read); absent for nothing.
	Along string `json:"along,omitempty"`
	// Parts are what an entry another program keeps is made of, each
	// named in its commands: the records of the build cache, the
	// references of an image.
	Parts []partJSON `json:"parts,omitempty"`
}

// partJSON is one part of an entry.
type partJSON struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Size int64  `json:"size,omitempty"`
}

// partsJSON are the parts of a finding, for the JSON output.
func partsJSON(f core.Finding) []partJSON {
	out := make([]partJSON, 0, len(f.Parts))
	for _, p := range f.Parts {
		out = append(out, partJSON{ID: p.ID, Name: p.Name, Size: p.Size})
	}

	return out
}

// scanJSON is the JSON output of scan.
type scanJSON struct {
	Findings      []findingJSON `json:"findings"`
	TotalSize     int64         `json:"total_size"`
	SelectedSize  int64         `json:"selected_size"`
	SelectedCount int           `json:"selected_count"`
	// SizeNote reminds a script that the numbers are estimates.
	SizeNote string `json:"size_note"`
	// Config is the configuration file that was read; empty when there
	// is none.
	Config string `json:"config"`
	// MissingExclusions are exclusions that name nothing on disk.
	MissingExclusions []string `json:"missing_exclusions,omitempty"`
	// AbsentRules are rule switches that name nothing that is here now.
	AbsentRules []string `json:"absent_rules,omitempty"`
	// Warnings are what the scan said besides its findings: a folder
	// of the configuration that was not searched, and why.
	Warnings []string `json:"warnings,omitempty"`
}

const sizeNote = "allocated size on disk, hard links counted once; freed space is an estimate"

// scan runs the scan of a module without progress output.
// What the scan says besides its findings (a folder of the
// configuration it did not search) is kept in the session.
func scan(ctx context.Context, m module.Module, s *session) ([]core.Finding, map[string]core.Rule, error) {
	var (
		findings []core.Finding
		declared []core.Rule
		err      error
		mu       sync.Mutex
	)

	opts := module.ScanOptions{
		Env: s.env, Config: s.cfg, Values: s.values,
		Warn: func(text string) {
			mu.Lock()
			defer mu.Unlock()

			s.warnings = append(s.warnings, text)
		},
	}
	quiet := func(ui.ScanEvent) {}

	// A module that writes its rules while it scans hands both over
	// together; every other module knows its rules beforehand.
	if rs, ok := m.(module.RuleScanner); ok {
		findings, declared, err = rs.ScanRules(ctx, opts, quiet)
	} else {
		declared = m.Rules(s.env)
		findings, err = m.Scan(ctx, opts, quiet)
	}

	if err != nil {
		return nil, nil, err
	}

	return findings, ruleSet(declared), nil
}

// ruleSet is rules by their identifier.
func ruleSet(declared []core.Rule) map[string]core.Rule {
	rules := make(map[string]core.Rule, len(declared))
	for _, r := range declared {
		rules[r.ID] = r
	}

	return rules
}

// Scan handles the scan command.
func (a *App) Scan(ctx context.Context, cmd *cli.Command) error {
	err := noArguments(cmd)
	if err != nil {
		return err
	}

	m, err := a.module(cmd)
	if err != nil {
		return err
	}

	s, err := a.session()
	if err != nil {
		return err
	}

	s.module = m

	s.values, err = a.settingValues(cmd, m)
	if err != nil {
		return err
	}

	if r, ok := m.(module.Reporter); ok {
		return r.Report(ctx, module.ReportOptions{
			Env: s.env, Config: s.cfg, Values: s.values,
			Path: cmd.String(placeFlag.Name), Depth: cmd.Int(depthFlag.Name), JSON: cmd.Bool(jsonFlag.Name),
		}, a.raw) // the report is text or JSON: the module wraps the text
	}

	if cmd.IsSet(depthFlag.Name) || cmd.IsSet(placeFlag.Name) {
		return ErrNotAReport
	}

	findings, rules, err := scan(ctx, m, &s)
	if err != nil {
		return err
	}

	taken := wouldTake(ctx, s, findings, rules)

	if cmd.Bool(jsonFlag.Name) {
		return a.scanJSON(s, findings, rules, taken)
	}

	a.about(s)
	a.warn(s)
	a.scanText(s, findings, rules, taken)

	return nil
}

// wouldTake returns the paths a plain 'broom clean' would act on:
// what it would choose, minus what the engine refuses. The scan asks
// the engine, so that it never promises more than clean does.
func wouldTake(ctx context.Context, s session, findings []core.Finding, rules map[string]core.Rule) map[string]bool {
	taken := make(map[string]bool)

	for _, check := range s.engine.PlanWith(ctx, scoped(s, choose(findings, rules, nil, false)), nil) {
		if check.Err == nil {
			taken[check.Item.Finding.Path] = true
		}
	}

	return taken
}

func (a *App) scanJSON(s session, findings []core.Finding, rules map[string]core.Rule, taken map[string]bool) error {
	out := scanJSON{
		Findings: make([]findingJSON, 0, len(findings)), SizeNote: sizeNote,
		Config: s.cfg.Path, MissingExclusions: s.cfg.Missing(), AbsentRules: s.cfg.Absent,
		Warnings: s.warnings,
	}

	for _, f := range findings {
		access := string(f.Access)
		if f.Access == core.AccessFull {
			access = "full"
		}

		out.Findings = append(out.Findings, findingJSON{
			Module: f.Module, Rule: f.RuleID, Category: rules[f.RuleID].Category, Path: f.Path,
			Size: f.Size, Files: f.Files, Risk: string(f.Risk), Disposal: string(f.Disposal),
			Access: access, RunningApp: f.RunningApp, Note: f.Note, Stays: f.Stays, Selected: taken[f.Path],
			Along: string(f.Along),
			Parts: partsJSON(f),
		})

		// What a rule only lists counts toward no total (see scanText).
		if rules[f.RuleID].Disposal != core.DisposalNone {
			out.TotalSize += f.Size
		}

		if taken[f.Path] {
			out.SelectedSize += f.Size
			out.SelectedCount++
		}
	}

	enc := json.NewEncoder(a.raw)
	enc.SetIndent("", "  ")

	return enc.Encode(out)
}

func (a *App) scanText(s session, findings []core.Finding, rules map[string]core.Rule, taken map[string]bool) {
	if len(findings) == 0 {
		fmt.Fprintln(a.out, i18n.T("cli.nothing_to_clean"))

		return
	}

	var (
		category, rule       string
		total, selected      int64
		selectedCount, blind int
		found                int
	)

	for i, f := range findings {
		r := rules[f.RuleID]

		if r.Category != category {
			category = r.Category

			if i > 0 {
				fmt.Fprintln(a.out)
			}

			fmt.Fprintln(a.out, core.OneLine(i18n.Text(category)))
		}

		if f.RuleID != rule {
			rule = f.RuleID

			count, size := ruleTotals(findings, rule)
			fmt.Fprintf(a.out, "  %s (%s) · %s · %s, %s\n", core.OneLine(i18n.Text(r.Title)), r.ID, riskWord(r),
				i18n.N("flow.items", count), i18n.Bytes(size))
		}

		fmt.Fprintf(a.out, "    %s  %s%s%s\n", padLeft(i18n.Bytes(f.Size), sizeColumn), s.shown(f.Path),
			alias(f, r), remark(f, r))
		fmt.Fprint(a.out, partLines(f, "      "))

		// What a rule only lists (it moves nothing) is shown, and is
		// not something found to clean: it counts toward no total.
		if r.Disposal != core.DisposalNone {
			found, total = found+1, total+f.Size
			selected, selectedCount, blind = tally(f, taken, selected, selectedCount, blind)
		}
	}

	if s.module != nil && s.module.Info().Explicit {
		fmt.Fprintln(a.out, "\n"+i18n.N("cli.scan.found_explicit", found, "size", i18n.Bytes(total),
			"module", s.module.Info().ID))
	} else {
		fmt.Fprintln(a.out, "\n"+i18n.N("cli.scan.found", found, "size", i18n.Bytes(total),
			"taken", i18n.N("flow.items", selectedCount), "taken_size", i18n.Bytes(selected)))
	}

	if s.module == nil || !s.module.Info().Explicit {
		a.line(leftLines(s, findings, rules))
	}

	if blind > 0 {
		fmt.Fprintln(a.out, i18n.N("cli.scan.unreadable", blind, "hint", i18n.Text(blindHint(findings))))
	}
}

// blindHint is the hint after the count of what the scan could not
// read: Full Disk Access, unless file permissions closed all of it,
// which Full Disk Access does not open. The note of each entry says
// which.
func blindHint(findings []core.Finding) string {
	for _, f := range findings {
		if f.Access == core.AccessNone && f.RunningApp == "" && !strings.Contains(f.Note, core.PermissionsHint) {
			return core.FullDiskAccessHint
		}
	}

	return core.PermissionsHint
}

// tally adds a finding to what the scan would take and to what it could
// not read.
func tally(f core.Finding, taken map[string]bool, selected int64, count, blind int) (int64, int, int) {
	if taken[f.Path] {
		selected += f.Size
		count++
	}

	// What is in use is not taken anyway: Full Disk Access would not
	// change that (a macOS service's cache is always in use).
	if f.Access == core.AccessNone && f.RunningApp == "" {
		blind++
	}

	return selected, count, blind
}

func ruleTotals(findings []core.Finding, rule string) (int, int64) {
	var (
		count int
		size  int64
	)

	for _, f := range findings {
		// What is only listed, and stays, is not the rule's to take.
		if f.RuleID == rule && f.Stays == "" {
			count++
			size += f.Size
		}
	}

	return count, size
}

// alias is what an entry is called besides its path, for the entries
// whose path says little to a person: an image of Docker by its tags,
// a simulator device by its name.
func alias(f core.Finding, rule core.Rule) string {
	if f.Name == "" || (f.OnDisk() && rule.Then == nil) {
		return ""
	}

	return "  (" + core.OneLine(i18n.Text(f.Name)) + ")"
}

// remark is the bracketed note after a path.
func remark(f core.Finding, rule core.Rule) string {
	switch {
	case f.RunningApp == core.OpenFilesUnknown:
		return "  [" + i18n.T("cli.scan.open_files_unknown") + "]"
	case f.RunningApp != "":
		return "  [" + i18n.T("cli.scan.in_use_by", "app", core.OneLine(f.RunningApp)) + "]"
	case f.Access == core.AccessNone:
		return "  [" + access(f) + "]"
	case f.Stays != "":
		return "  [" + i18n.T("cli.scan.stays", "why", core.OneLine(i18n.Text(f.Stays))) + "]"
	case heldBack(f, rule):
		// And whether it can go whole, which taking it by path needs.
		if mark := access(f); mark != "" {
			return "  [" + i18n.T("cli.scan.held_back") + "; " + mark + "]"
		}

		return "  [" + i18n.T("cli.scan.held_back") + "]"
	case f.Access == core.AccessPartial, f.Access == core.AccessHeld, f.Access == core.AccessLocked:
		return "  [" + access(f) + "]"
	default:
		return ""
	}
}

// heldBack reports whether the scan itself decided that an entry of a
// safe rule must not be taken without the user looking at it.
func heldBack(f core.Finding, rule core.Rule) bool {
	return f.Risk == core.RiskCaution && rule.Risk != core.RiskCaution
}

// ruleJSON is one rule in the JSON output of rules.
type ruleJSON struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Category      string   `json:"category"`
	Risk          string   `json:"risk"`
	Caution       string   `json:"caution,omitempty"`
	Disposal      string   `json:"disposal"`
	RequiresAdmin bool     `json:"requires_admin"`
	Enabled       bool     `json:"enabled"`
	Roots         []string `json:"roots"`
}

// Rules handles the rules command.
func (a *App) Rules(_ context.Context, cmd *cli.Command) error {
	err := noArguments(cmd)
	if err != nil {
		return err
	}

	m, err := a.module(cmd)
	if err != nil {
		return err
	}

	s, err := a.session()
	if err != nil {
		return err
	}

	rules := m.Rules(s.env)

	if cmd.Bool(jsonFlag.Name) {
		return a.rulesJSON(s, rules)
	}

	category := ""

	for _, r := range rules {
		if r.Category != category {
			if category != "" {
				fmt.Fprintln(a.out)
			}

			category = r.Category
			fmt.Fprintln(a.out, core.OneLine(i18n.Text(category)))
		}

		state := ""
		if !s.cfg.Enabled(r.ID) {
			state = "  [" + i18n.T("cli.rules.off") + "]"
		}

		fmt.Fprintf(a.out, "  %-24s %s %s %s%s\n", r.ID, pad(riskWord(r), riskColumn),
			pad(disposalWord(r.Disposal), disposalColumn), core.OneLine(i18n.Text(r.Title)), state)

		if r.Risk == core.RiskCaution {
			fmt.Fprintf(a.out, "  %-24s %s %s %s\n", "", pad("", riskColumn), pad("", disposalColumn),
				core.OneLine(i18n.Text(r.Caution)))
		}
	}

	return nil
}

func (a *App) rulesJSON(s session, rules []core.Rule) error {
	out := make([]ruleJSON, 0, len(rules))

	for _, r := range rules {
		roots := make([]string, 0, len(r.Roots))
		for _, root := range r.Roots {
			roots = append(roots, root.Path)
		}

		out = append(out, ruleJSON{
			ID: r.ID, Title: r.Title, Description: r.Description, Category: r.Category,
			Risk: string(r.Risk), Caution: r.Caution, Disposal: string(r.Disposal),
			RequiresAdmin: r.RequiresAdmin, Enabled: s.cfg.Enabled(r.ID), Roots: roots,
		})
	}

	enc := json.NewEncoder(a.raw)
	enc.SetIndent("", "  ")

	return enc.Encode(out)
}
