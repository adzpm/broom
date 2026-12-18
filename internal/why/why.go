// Package why says why the engine left an entry alone, or could not put
// it back, in the language in force.
package why

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
)

// Explain turns an error of the engine into a short phrase in the
// language in force: what safedelete.Explain says in English, for the
// interface and for what the command line prints for a person. The
// removal log keeps the English reasons.
func Explain(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, safedelete.ErrVanished):
		return i18n.T("engine.vanished")
	case errors.Is(err, safedelete.ErrChanged):
		return i18n.T("engine.changed")
	}

	if denied, ok := errors.AsType[*safedelete.DeniedError](err); ok {
		return i18n.T("engine.protected", "reason", i18n.Text(denied.Reason))
	}

	if text, ok := explainCheck(err); ok {
		return text
	}

	if text, ok := explainEngine(err); ok {
		return text
	}

	return explainRestore(err)
}

// For is Explain for the entry that err stopped. An entry the scan
// could read only in part, or that holds another user's folder, which
// the system then refused, is called what its mark in the list calls
// it ("partly readable", "another user's"): "no access" would say that
// nothing of it could be read. A look through it before a move to the
// Trash says itself which folder it could not read.
func For(f core.Finding, err error) string {
	if mark := Mark(f, err); mark != "" {
		return i18n.Text(mark)
	}

	return Explain(err)
}

// Mark is the mark in the list (in English) of an entry that err
// stopped because of what the scan already knew of it, or "": the
// system refused an entry the scan could read only in part, one that
// holds another user's folder, or one that holds something locked (see
// For).
func Mark(f core.Finding, err error) string {
	if !errors.Is(err, safedelete.ErrNoAccess) || errors.Is(err, safedelete.ErrUnchecked) {
		return ""
	}

	switch f.Access {
	case core.AccessPartial:
		return MarkPartlyReadable
	case core.AccessHeld:
		return MarkHeld
	case core.AccessLocked:
		return MarkLocked
	case core.AccessFull, core.AccessNone:
		return ""
	default:
		return ""
	}
}

// The marks in the list of an entry that cannot go whole.
const (
	MarkPartlyReadable = "partly readable"
	MarkHeld           = "another user's"
	MarkLocked         = "locked"
)

// Refused is what refused the entry that err stopped, for its hint:
// Full Disk Access lifts a refusal by macOS privacy protection (EPERM),
// and not one by file permissions (EACCES). Of an entry the scan could
// read only in part, every kind it met counts, not only the one that
// stopped the removal first. Of an entry that holds another user's
// folder, or something locked, its mark says all there is: Full Disk
// Access lifts neither.
func Refused(f core.Finding, err error) core.Refusals {
	switch {
	case !errors.Is(err, safedelete.ErrNoAccess), f.Access == core.AccessHeld, f.Access == core.AccessLocked,
		errors.Is(err, safedelete.ErrLocked):
		// A lock (one set after the scan, too) is lifted by unlocking.
		return 0
	case f.Access == core.AccessPartial && f.Refused != 0:
		return f.Refused
	default:
		return core.RefusalOf(err)
	}
}

// Hints are the distinct hints for the results, one a line, Full Disk
// Access first.
func Hints(results []safedelete.Result) []string {
	var all core.Refusals

	for _, r := range results {
		all |= Refused(r.Item.Finding, r.Err)
	}

	return all.Hints()
}

func explainEngine(err error) (string, bool) {
	cases := []struct {
		is   error
		text string
	}{
		{safedelete.ErrLocked, i18n.Text("locked")},
		{safedelete.ErrNoAccess, i18n.T("engine.no_access")},
		{safedelete.ErrCrossDevice, i18n.T("engine.cross_device")},
		{safedelete.ErrSymlinkInPath, i18n.T("engine.symlink")},
		{safedelete.ErrNoTrash, i18n.T("engine.no_trash")},
		{safedelete.ErrAlreadyTrashed, i18n.T("engine.already_trashed")},
		{safedelete.ErrIncomplete, i18n.T("engine.incomplete")},
		{safedelete.ErrNotDeclared, i18n.T("engine.not_declared")},
		{safedelete.ErrLog, i18n.T("engine.log")},
		{safedelete.ErrNoCommand, i18n.T("engine.commands.only_listed")},
		{safedelete.ErrStillThere, i18n.T("engine.commands.still_there")},
	}

	if partly, ok := errors.AsType[*safedelete.PartlyError](err); ok {
		return i18n.T("engine.commands.partly", "ran", len(partly.Ran), "total", partly.Total,
			"detail", commandFailure(partly.Err)), true
	}

	if stayed, ok := errors.AsType[*safedelete.StayedError](err); ok {
		if stayed.Count == 1 {
			return i18n.T("engine.commands.stayed_one", "reason", i18n.Text(stayed.First.Reason)), true
		}

		return i18n.N("engine.commands.stayed", stayed.Count, "reason", i18n.Text(stayed.First.Reason)), true
	}

	if errors.Is(err, safedelete.ErrStayed) {
		return i18n.T("engine.commands.unread"), true
	}

	if errors.Is(err, safedelete.ErrCommand) {
		return i18n.T("engine.commands.failed", "detail", commandFailure(err)), true
	}

	for _, c := range cases {
		if errors.Is(err, c.is) {
			return c.text, true
		}
	}

	return "", false
}

// explainCheck explains what the last checks found: the look through
// a folder, and a rule's guard.
func explainCheck(err error) (string, bool) {
	switch {
	case errors.Is(err, safedelete.ErrGuard):
		return i18n.Text(strings.TrimPrefix(err.Error(), safedelete.ErrGuard.Error()+": ")), true
	case errors.Is(err, context.Canceled):
		return i18n.T("engine.canceled"), true
	case errors.Is(err, safedelete.ErrHoldsMount), errors.Is(err, safedelete.ErrUnchecked),
		errors.Is(err, safedelete.ErrNotMovable):
		return i18n.Text(err.Error()), true
	}

	return "", false
}

func explainRestore(err error) string {
	cases := []struct {
		is   error
		text string
	}{
		{safedelete.ErrNotInTrash, i18n.T("engine.not_in_trash")},
		{safedelete.ErrReplaced, i18n.T("engine.replaced")},
		{safedelete.ErrOccupied, i18n.T("engine.occupied")},
		{safedelete.ErrFolderInTrash, i18n.T("engine.folder_in_trash")},
		{safedelete.ErrNoIdentity, i18n.T("engine.no_identity")},
		{safedelete.ErrNotMounted, i18n.T("engine.not_mounted")},
		{safedelete.ErrRestored, i18n.T("engine.restored")},
		{safedelete.ErrSuperseded, i18n.T("engine.superseded")},
		{safedelete.ErrNotLogged, i18n.T("engine.not_logged")},
		{safedelete.ErrNotTrash, i18n.T("engine.not_trash")},
	}

	if errors.Is(err, safedelete.ErrNoParent) {
		if errors.Is(err, unix.ENOTDIR) {
			return i18n.T("engine.file_where_folder_was")
		}

		return i18n.T("engine.no_parent")
	}

	for _, c := range cases {
		if errors.Is(err, c.is) {
			return c.text
		}
	}

	return i18n.Text(err.Error())
}

// commandFailure is what a program said when its command failed, in
// the language in force where the catalog knows the words.
func commandFailure(err error) string {
	return core.OneLine(i18n.Text(strings.TrimPrefix(err.Error(), safedelete.ErrCommand.Error()+": ")))
}
