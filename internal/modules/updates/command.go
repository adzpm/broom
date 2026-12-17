package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

const (
	flagCheck = "check"
	flagJSON  = "json"
)

// ErrArguments is an argument the command does not take.
var ErrArguments = errors.New("'broom updates' takes no arguments, see 'broom updates --help'")

// CommandLine builds 'broom updates'. It is named after the module, as
// 'broom startup' is: the list holds every application, up to date or
// not, which a name like "outdated" would not say.
func (m Module) CommandLine(c module.CommandContext) *cli.Command {
	return &cli.Command{
		Name:  ModuleID,
		Usage: "list which applications have a newer version and how to get it; installs nothing",
		Description: "Without --check, prints what is known from disk: Homebrew's records and the cask data\n" +
			"Homebrew keeps (as fresh as its last update; broom does not update it).\n\n" +
			"--check also asks the Sparkle feeds the applications name and the App Store's\n" +
			"lookup, over HTTPS. Nothing else in broom goes online.",
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  flagCheck,
				Usage: "ask the Sparkle feeds and the App Store online",
			},
			&cli.BoolFlag{Name: flagJSON, Usage: "print machine-readable JSON"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Present() {
				return ErrArguments
			}

			deps, err := c.Deps()
			if err != nil {
				return err
			}

			r := m.survey(deps.Env)

			if cmd.Bool(flagCheck) {
				r.check(ctx, m.fetcherOf(deps.Env), deps.Env.Now, nil)
			}

			if cmd.Bool(flagJSON) {
				return writeJSON(c.Out, deps.Env, r)
			}

			writeText(core.TextWriter(c.Out), deps, r)

			return nil
		},
	}
}

// answerJSON is what one source says, in the JSON output.
type answerJSON struct {
	Source    Source `json:"source"`
	Status    Status `json:"status"`
	Installed string `json:"installed,omitempty"`
	Available string `json:"available,omitempty"`
	Note      string `json:"note,omitempty"`
	Error     string `json:"error,omitempty"`
	Token     string `json:"token,omitempty"`
	Command   string `json:"command,omitempty"`
	// DataUpdated is when Homebrew last fetched the data of this answer.
	DataUpdated *time.Time `json:"data_updated,omitempty"`
	Address     string     `json:"address,omitempty"`
	Server      string     `json:"server,omitempty"`
	// Via are the servers the request was sent on to.
	Via          []string `json:"via,omitempty"`
	StorePage    string   `json:"store_page,omitempty"`
	ReleaseNotes string   `json:"release_notes,omitempty"`
}

// entryJSON is one application in the JSON output.
type entryJSON struct {
	Name      string  `json:"name"`
	Path      string  `json:"path"`
	BundleID  string  `json:"bundle_id,omitempty"`
	Installed string  `json:"installed,omitempty"`
	Build     string  `json:"installed_build,omitempty"`
	Status    Status  `json:"status"`
	Available string  `json:"available,omitempty"`
	Source    Source  `json:"source,omitempty"`
	ManagedBy Manager `json:"managed_by,omitempty"`
	How       string  `json:"how,omitempty"`
	Updater   string  `json:"updater,omitempty"`
	Note      string  `json:"note,omitempty"`
	// Sources are every source that knows the application, the one that
	// manages it first.
	Sources []answerJSON `json:"sources"`
}

// reportJSON is the JSON output.
type reportJSON struct {
	Checked bool `json:"checked"`
	Stopped bool `json:"stopped,omitempty"`
	// Servers are the servers a check asks first, or, after a check,
	// every server it reached, redirects included.
	Servers    []string `json:"servers"`
	DurationMS int64    `json:"duration_ms,omitempty"`
	Country    string   `json:"app_store_country"`
	Homebrew   struct {
		Data    string     `json:"data,omitempty"`
		Updated *time.Time `json:"data_updated,omitempty"`
		Problem string     `json:"problem,omitempty"`
		Casks   int        `json:"casks"`
	} `json:"homebrew"`
	Applications []entryJSON `json:"applications"`
}

func writeJSON(out io.Writer, e env.Env, r *Report) error {
	doc := reportJSON{Checked: r.Checked, Stopped: r.Stopped, Servers: r.servers(), Country: r.Country}
	if r.Checked {
		doc.DurationMS = r.Took.Milliseconds()
	}

	doc.Homebrew.Data, doc.Homebrew.Problem, doc.Homebrew.Casks = r.Homebrew.Data, r.Homebrew.Problem, r.Homebrew.Casks
	doc.Homebrew.Updated = timeOrNil(r.Homebrew.Updated)
	doc.Applications = make([]entryJSON, 0, len(r.Entries))

	for _, en := range r.Entries {
		ej := entryJSON{
			Name: en.App.Name, Path: shownPath(e, en.App.Path), BundleID: en.App.ID,
			Installed: en.App.Version(), Build: en.App.Build,
			Status: en.Status(), Available: en.Available(), Source: en.Source(),
			ManagedBy: en.Manager, How: en.How(), Updater: en.Updater, Note: en.Note,
			Sources: make([]answerJSON, 0, len(en.Answers)),
		}

		for _, a := range en.Answers {
			aj := answerJSON{
				Source: a.Source, Status: a.Status, Installed: a.Installed, Available: a.Available,
				Note: a.Note, Token: a.Token, Command: a.Command, DataUpdated: timeOrNil(a.Updated),
				Address: a.Address, Server: a.Host, Via: a.Via, StorePage: storePage(a.TrackID), ReleaseNotes: a.Notes,
			}
			if a.Err != nil {
				aj.Error = a.Err.Error()
			}

			ej.Sources = append(ej.Sources, aj)
		}

		doc.Applications = append(doc.Applications, ej)
	}

	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")

	return enc.Encode(doc)
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	u := t.UTC()

	return &u
}

// servers are the servers the check reached, those it asked and those
// they sent it on to; before a check, those a check asks first.
func (r *Report) servers() []string {
	if !r.Checked {
		return r.Hosts()
	}

	var asked []string

	for _, en := range r.Entries {
		for _, a := range en.Answers {
			if !a.Asked {
				continue
			}

			for _, host := range append([]string{a.Host}, a.Via...) {
				if !slices.Contains(asked, host) {
					asked = append(asked, host)
				}
			}
		}
	}

	slices.Sort(asked)

	return asked
}

// Columns of the text output.
const (
	cliStatusColumn  = 16
	cliNameColumn    = 24
	cliVersionColumn = 16
	// cliMaxColumn bounds how wide a column grows for one long entry.
	cliMaxColumn = 40
)

// writeText prints the list for a person.
func writeText(out io.Writer, deps ui.Deps, r *Report) {
	e := deps.Env

	// The columns are as wide as their widest entry, within a bound: a
	// long name does not run into the version.
	nameColumn, versionColumn := cliNameColumn, cliVersionColumn
	rows := make([][2]string, len(r.Entries))

	for i, en := range r.Entries {
		versions := shownVersion(en.App.Version())
		if avail := en.Available(); avail != "" && avail != en.App.Version() {
			versions += " → " + printable(avail)
		}

		rows[i] = [2]string{core.Visible(en.App.Name), versions}
		nameColumn = min(max(nameColumn, ui.StringWidth(rows[i][0])), cliMaxColumn)
		versionColumn = min(max(versionColumn, ui.StringWidth(versions)), cliMaxColumn)
	}

	for i, en := range r.Entries {
		fmt.Fprintln(out, strings.TrimRight("  "+ui.PadRight(statusWord(en.Status()), cliStatusColumn)+"  "+
			ui.PadRight(rows[i][0], nameColumn)+"  "+ui.PadRight(rows[i][1], versionColumn)+"  "+
			sourceName(en.Source()), " "))

		for _, line := range explain(e, en, false) {
			fmt.Fprintln(out, "  "+strings.Repeat(" ", cliStatusColumn)+"  "+line)
		}
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, tally(r))

	if line := brewLine(e, r); line != "" {
		fmt.Fprintln(out, line)
	}

	fmt.Fprintln(out, networkLine(r))
}

// shownVersion is the installed version, or a dash.
func shownVersion(v string) string {
	if v == "" {
		return "—"
	}

	return printable(v)
}

// tally counts the applications by status, in one line.
func tally(r *Report) string {
	counts := make(map[Status]int)
	for _, en := range r.Entries {
		counts[en.Status()]++
	}

	var parts []string

	add := func(s Status, text string) {
		if counts[s] > 0 {
			parts = append(parts, text)
		}
	}

	add(StatusUpdate, i18n.N("updates.updates", counts[StatusUpdate]))
	add(StatusUpToDate, i18n.N("updates.count_up_to_date", counts[StatusUpToDate]))
	add(StatusNoneKnown, i18n.N("updates.count_none_known", counts[StatusNoneKnown]))
	add(StatusUnknown, i18n.N("updates.count_unknown", counts[StatusUnknown]))
	add(StatusFailed, i18n.N("updates.count_failed", counts[StatusFailed]))
	add(StatusNotChecked, i18n.N("updates.count_not_checked", counts[StatusNotChecked]))

	if len(parts) == 0 {
		return i18n.T("updates.none")
	}

	return i18n.T("updates.cli_tally", "applications", i18n.N("updates.applications", len(r.Entries)),
		"counts", strings.Join(parts, ", "))
}

// brewLine says how old Homebrew's data is.
func brewLine(e env.Env, r *Report) string {
	switch {
	case r.Homebrew.Casks == 0:
		return ""
	case r.Homebrew.Data == "":
		return i18n.T("updates.brew_no_data")
	default:
		return i18n.T("updates.brew_data", "date", i18n.Date(r.Homebrew.Updated.In(e.Now().Location())),
			"age", age(e.Now(), r.Homebrew.Updated))
	}
}

// networkLine says what a check asks, or asked.
func networkLine(r *Report) string {
	switch {
	case r.Checked && r.Stopped:
		return i18n.T("updates.cli_stopped")
	case r.Checked:
		return i18n.T("updates.cli_checked", "servers", i18n.N("updates.servers", len(r.servers())),
			"seconds", i18n.Decimal(r.Took.Seconds(), 1))
	case r.Pending() == 0:
		return i18n.T("updates.cli_nothing_online")
	default:
		return i18n.T("updates.cli_would_ask", "applications", i18n.N("updates.about_applications", r.Pending()),
			"servers", i18n.N("updates.servers", len(r.Hosts())))
	}
}

// day is a day, for how old Homebrew's data is.
const day = 24 * time.Hour

// age is how long ago a moment was, in days or hours.
func age(now, then time.Time) string {
	d := now.Sub(then)

	switch {
	case d < time.Hour:
		return i18n.T("updates.age_now")
	case d < day:
		return i18n.N("updates.age_hours", int(d.Hours()))
	default:
		return i18n.N("updates.age_days", int(d/day))
	}
}
