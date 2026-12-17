package updates

import (
	"errors"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
)

// What the list says, in the words of the language in force: the same
// lines in the details pane of the interface and under each row of
// 'broom updates'. Every text from outside (a version, a host, an
// address) goes through printable first.

// statusWord is the word for a status.
func statusWord(s Status) string {
	switch s {
	case StatusUpdate:
		return i18n.T("updates.status_update")
	case StatusUpToDate:
		return i18n.T("updates.status_up_to_date")
	case StatusFailed:
		return i18n.T("updates.status_failed")
	case StatusNotChecked:
		return i18n.T("updates.status_not_checked")
	case StatusNoneKnown:
		return i18n.T("updates.status_none_known")
	case StatusUnknown:
		return i18n.T("updates.status_unknown")
	default:
		return i18n.T("updates.status_unknown")
	}
}

// badgeWord is the word at the end of a row: the status, or what
// keeps a feed from being asked.
func badgeWord(en *Entry) string {
	if a := en.primary(); a != nil && errors.Is(a.Err, ErrInsecure) {
		return i18n.T("updates.status_insecure")
	}

	return statusWord(en.Status())
}

// sourceName names a source. The names are names: never translated.
func sourceName(s Source) string {
	switch s {
	case SourceHomebrew:
		return "Homebrew"
	case SourceSparkle:
		return "Sparkle"
	case SourceAppStore:
		return "App Store"
	default:
		return "—"
	}
}

// explain says what each source said of an application, how to update
// it, and what else is known. brief leaves out the path, which the
// pane of the interface shows on a line of its own.
func explain(e env.Env, en *Entry, withPath bool) []string {
	var lines []string

	if withPath {
		where := shownPath(e, en.App.Path)
		if en.App.ID != "" {
			where += " · " + en.App.ID
		}

		lines = append(lines, printable(where))
	}

	for i, a := range en.Answers {
		line := said(e, a, en.App)
		if i == 0 && len(en.Answers) > 1 {
			line = i18n.T("updates.manages", "line", line)
		}

		lines = append(lines, line)

		if a.Note != "" {
			lines = append(lines, "  "+i18n.Text(a.Note))
		}
	}

	// Another source knows of a version Homebrew does not offer yet.
	if en.Manager == ManagedByHomebrew && en.Status() == StatusUpdate && en.Source() != SourceHomebrew {
		lines = append(lines, i18n.T("updates.brew_not_yet"))
	}

	if how := en.How(); how != "" && en.Status() == StatusUpdate {
		lines = append(lines, i18n.T("updates.how", "how", i18n.Text(how)))
	}

	if en.Note != "" {
		lines = append(lines, i18n.Text(en.Note))
	}

	// What came from outside was made printable where it came in; this
	// is the net under that, for every line the screen and the command
	// line print.
	for i := range lines {
		lines[i] = printable(lines[i])
	}

	return lines
}

// said is the line of one source.
func said(e env.Env, a Answer, app App) string {
	source := sourceLabel(e, a)

	switch {
	case a.Status == StatusNotChecked:
		return i18n.T("updates.said_not_checked", "source", source)
	case a.Status == StatusFailed && errors.Is(a.Err, ErrInsecure):
		return i18n.T("updates.said_insecure", "source", source)
	case a.Status == StatusFailed:
		return i18n.T("updates.said_failed", "source", source, "reason", i18n.Text(reason(a.Err)))
	case a.Status == StatusNoneKnown && !a.Updated.IsZero():
		return i18n.T("updates.said_brew_none_known", "source", source, "installed", printable(a.Installed),
			"date", i18n.Date(a.Updated.In(e.Now().Location())))
	case a.Source == SourceHomebrew && a.Available != "":
		return i18n.T("updates.said_brew", "source", source, "installed", printable(a.Installed),
			"available", printable(a.Available))
	case a.Source == SourceHomebrew:
		return i18n.T("updates.said_brew_alone", "source", source, "installed", printable(a.Installed))
	case a.Available != "":
		return i18n.T("updates.said_offer", "source", source, "available", printable(a.Available),
			"installed", printable(app.Version()))
	default:
		return source
	}
}

// sourceLabel names a source with what it is about: the cask and the
// age of Homebrew's data, the server of a feed, the App Store's country.
func sourceLabel(e env.Env, a Answer) string {
	switch a.Source {
	case SourceHomebrew:
		if a.Updated.IsZero() {
			return i18n.T("updates.src_brew", "token", a.Token)
		}

		return i18n.T("updates.src_brew_data", "token", a.Token,
			"date", i18n.Date(a.Updated.In(e.Now().Location())))
	case SourceSparkle:
		if a.Host == "" {
			return "Sparkle"
		}

		return i18n.T("updates.src_sparkle", "host", printable(a.Host))
	case SourceAppStore:
		return "App Store"
	default:
		return sourceName(a.Source)
	}
}

// reason is why a source could not be asked, in English: the reason
// of an error of this module, or a plain word for anything else, which
// may hold what a server said.
func reason(err error) string {
	for _, known := range []error{
		ErrInsecure, ErrBadAddress, ErrTooLarge, ErrStatus, ErrRedirects, ErrRedirectHTTP, ErrRedirectLocal,
		ErrUnreachable, ErrTimeout, ErrCertificate, errFeed, errNotLookup, ErrTestGuard,
	} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}

	return ErrUnreachable.Error()
}
