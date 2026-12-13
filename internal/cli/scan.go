package cli

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/core"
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
	// Selected tells whether clean without --rule would take the finding.
	Selected bool `json:"selected"`
}

// scanJSON is the JSON output of scan.
type scanJSON struct {
	Findings      []findingJSON `json:"findings"`
	TotalSize     int64         `json:"total_size"`
	SelectedSize  int64         `json:"selected_size"`
	SelectedCount int           `json:"selected_count"`
	// SizeNote reminds a script that the numbers are estimates.
	SizeNote string `json:"size_note"`
}

const sizeNote = "allocated size on disk, hard links counted once; freed space is an estimate"

// scan runs the scan of a module without progress output.
func scan(ctx context.Context, m module.Module, s session) ([]core.Finding, map[string]core.Rule, error) {
	rules := make(map[string]core.Rule)
	for _, r := range m.Rules(s.env) {
		rules[r.ID] = r
	}

	findings, err := m.Scan(ctx, module.ScanOptions{Env: s.env, Config: s.cfg}, func(ui.ScanEvent) {})
	if err != nil {
		return nil, nil, err
	}

	return findings, rules, nil
}

// Scan handles the scan command.
func (a *App) Scan(ctx context.Context, cmd *cli.Command) error {
	m, err := a.module(cmd)
	if err != nil {
		return err
	}

	s, err := a.session()
	if err != nil {
		return err
	}

	findings, rules, err := scan(ctx, m, s)
	if err != nil {
		return err
	}

	if cmd.Bool(jsonFlag.Name) {
		return a.scanJSON(findings, rules)
	}

	a.scanText(s, findings, rules)

	return nil
}

func (a *App) scanJSON(findings []core.Finding, rules map[string]core.Rule) error {
	out := scanJSON{Findings: make([]findingJSON, 0, len(findings)), SizeNote: sizeNote}

	for _, f := range findings {
		access := string(f.Access)
		if f.Access == core.AccessFull {
			access = "full"
		}

		out.Findings = append(out.Findings, findingJSON{
			Module: f.Module, Rule: f.RuleID, Category: rules[f.RuleID].Category, Path: f.Path,
			Size: f.Size, Files: f.Files, Risk: string(f.Risk), Disposal: string(f.Disposal),
			Access: access, RunningApp: f.RunningApp, Note: f.Note, Selected: f.Preselected(),
		})

		out.TotalSize += f.Size

		if f.Preselected() {
			out.SelectedSize += f.Size
			out.SelectedCount++
		}
	}

	enc := json.NewEncoder(a.out)
	enc.SetIndent("", "  ")

	return enc.Encode(out)
}

func (a *App) scanText(s session, findings []core.Finding, rules map[string]core.Rule) {
	if len(findings) == 0 {
		fmt.Fprintln(a.out, "Nothing to clean.")

		return
	}

	var (
		category, rule       string
		total, selected      int64
		selectedCount, blind int
	)

	for i, f := range findings {
		r := rules[f.RuleID]

		if r.Category != category {
			category = r.Category

			if i > 0 {
				fmt.Fprintln(a.out)
			}

			fmt.Fprintln(a.out, category)
		}

		if f.RuleID != rule {
			rule = f.RuleID

			count, size := ruleTotals(findings, rule)
			fmt.Fprintf(a.out, "  %s (%s) · %s · %s, %s\n", r.Title, r.ID, r.Risk,
				core.Plural(count, "item"), core.FormatBytes(size))
		}

		fmt.Fprintf(a.out, "    %8s  %s%s\n", core.FormatBytes(f.Size), s.env.Tilde(f.Path), remark(f))

		total += f.Size

		if f.Preselected() {
			selected += f.Size
			selectedCount++
		}

		if f.Access == core.AccessNone {
			blind++
		}
	}

	fmt.Fprintf(a.out, "\nFound %s, ≈ %s. 'broom clean' would take %s, ≈ %s.\n",
		core.Plural(len(findings), "item"), core.FormatBytes(total),
		core.Plural(selectedCount, "item"), core.FormatBytes(selected))

	if blind > 0 {
		fmt.Fprintf(a.out, "%s could not be read. %s\n", core.Plural(blind, "location"), core.FullDiskAccessHint)
	}
}

func ruleTotals(findings []core.Finding, rule string) (int, int64) {
	var (
		count int
		size  int64
	)

	for _, f := range findings {
		if f.RuleID == rule {
			count++
			size += f.Size
		}
	}

	return count, size
}

// remark is the bracketed note after a path.
func remark(f core.Finding) string {
	switch {
	case f.Access == core.AccessNone:
		return "  [no access]"
	case f.RunningApp != "":
		return "  [in use by " + f.RunningApp + "]"
	case f.Access == core.AccessPartial:
		return "  [partly readable]"
	default:
		return ""
	}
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

		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")

		return enc.Encode(out)
	}

	category := ""

	for _, r := range rules {
		if r.Category != category {
			if category != "" {
				fmt.Fprintln(a.out)
			}

			category = r.Category
			fmt.Fprintln(a.out, category)
		}

		state := ""
		if !s.cfg.Enabled(r.ID) {
			state = "  [off in config]"
		}

		fmt.Fprintf(a.out, "  %-24s %-8s %s%s\n", r.ID, r.Risk, r.Title, state)

		if r.Risk == core.RiskCaution {
			fmt.Fprintf(a.out, "  %-24s %-8s %s\n", "", "", r.Caution)
		}
	}

	return nil
}
