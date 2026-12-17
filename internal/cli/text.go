package cli

import (
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// Columns of the output, measured as the eye sees them: a label in
// another language may be longer, or wider, than the English one.

// The widths of the columns of a plan: what happens, and the size.
const (
	actionColumn = 13
	sizeColumn   = 8
	ruleColumn   = 22
)

// pad is %-*s as the text is seen.
func pad(s string, width int) string { return ui.PadRight(s, width) }

// padLeft is %*s as the text is seen.
func padLeft(s string, width int) string { return ui.PadLeft(s, width) }

// riskWord is a risk in the language in force.
func riskWord(rule core.Rule) string {
	if rule.Disposal == core.DisposalNone {
		return i18n.T("flow.risk_listed")
	}

	if rule.Risk == core.RiskCaution {
		return i18n.T("flow.risk_caution")
	}

	return i18n.T("flow.risk_safe")
}

// disposalWord says where the entries of a rule go.
func disposalWord(d core.Disposal) string {
	switch d {
	case core.DisposalTrash:
		return i18n.T("cli.disposal_trash")
	case core.DisposalNone:
		return i18n.T("cli.disposal_none")
	case core.DisposalCommand:
		return i18n.T("cli.commands.disposal")
	case core.DisposalPermanent:
		return i18n.T("cli.disposal_permanent")
	default:
		return i18n.T("cli.disposal_permanent")
	}
}

// ruleDisposal is how the entries of a rule go: a rule of another
// program's entries without a command only lists them.
func ruleDisposal(r core.Rule) string {
	if r.Disposal == core.DisposalCommand && r.Command == nil {
		return i18n.T("cli.commands.listed")
	}

	return disposalWord(r.Disposal)
}

// planLine is one line of a plan or a run: what happens, the size, the
// rule, the path and a remark.
func planLine(action, size, rule, path, remark string) string {
	line := pad(action, actionColumn) + " " + padLeft(size, sizeColumn) + "  " + pad(rule, ruleColumn) + " " + path
	if remark != "" {
		line += "  [" + remark + "]"
	}

	return line + "\n"
}

// The widths of the columns of 'broom rules'.
const (
	riskColumn     = 8
	disposalColumn = 10
)

// outcomeWord is what happened to an entry, in the language in force.
func outcomeWord(o safedelete.Outcome) string {
	switch o {
	case safedelete.OutcomeRemoved:
		return i18n.T("cli.outcome.removed")
	case safedelete.OutcomeTrashed:
		return i18n.T("cli.outcome.trashed")
	case safedelete.OutcomeSkipped:
		return i18n.T("cli.outcome.skipped")
	case safedelete.OutcomeRefused:
		return i18n.T("cli.outcome.refused")
	case safedelete.OutcomeFailed:
		return i18n.T("cli.outcome.failed")
	case safedelete.OutcomeCanceled:
		return i18n.T("cli.outcome.canceled")
	default:
		return string(o)
	}
}

// restoreWord is what happened to an entry that was to be put back.
func restoreWord(o safedelete.RestoreOutcome) string {
	switch o {
	case safedelete.RestoreDone:
		return i18n.T("cli.outcome.restored")
	case safedelete.RestoreSkipped:
		return i18n.T("cli.outcome.skipped")
	case safedelete.RestoreRefused:
		return i18n.T("cli.outcome.refused")
	case safedelete.RestoreFailed:
		return i18n.T("cli.outcome.failed")
	case safedelete.RestoreCanceled:
		return i18n.T("cli.outcome.canceled")
	default:
		return string(o)
	}
}
