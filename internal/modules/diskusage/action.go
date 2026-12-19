package diskusage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
)

// Why an entry cannot be offered for the Trash. The engine's own
// refusals come on top, with its reasons.
var (
	errUnread   = errors.New("broom could not read it, so its size is unknown")
	errMount    = errors.New("another volume is mounted here: choose it with o to measure it on its own")
	errAlias    = errors.New("this is the same folder as one shown at the top of the disk")
	errOutside  = errors.New("outside your home folder and other volumes broom only measures")
	errOff      = errors.New("the rule " + RuleTrash + " is switched off in the configuration")
	errChanged  = errors.New("it changed since the scan: press r to measure this folder again")
	errVanished = errors.New("it is no longer there: press r to measure this folder again")
	errTop      = errors.New("this is the folder being measured; go up a level to choose it")
	errLibrary  = errors.New("broom does not move what is in ~/Library: it is configuration and data of " +
		"applications; the junk cleanup and the uninstaller handle it")
	errHidden = errors.New("broom does not move hidden entries at the top of your home folder: " +
		"they are configuration; the junk cleanup handles their caches")
	errHoldsMount = errors.New("another volume is mounted inside it; " +
		"its files would go to the Trash with the folder")
)

// finding turns the entry of a listing into what the engine is asked
// to move: the path, the size from the scan, and the identity of the
// entry, which must still be the one the scan measured.
func finding(e env.Env, cfg config.Config, rule core.Rule, res *Result, parent *Dir, row Row) (core.Finding, error) {
	if row.Dir == nil && row.File == nil {
		return core.Finding{}, errTop
	}

	err := offerable(row)
	if err != nil {
		return core.Finding{}, err
	}

	if !cfg.Enabled(rule.ID) {
		return core.Finding{}, errOff
	}

	path := filepath.Join(parent.Path(res.Path), row.Name)
	if !covered(rule, path) {
		return core.Finding{}, errOutside
	}

	err = notConfiguration(e, path)
	if err != nil {
		return core.Finding{}, err
	}

	// The engine is handed the identity the scan took, and compares it
	// with the disk right before it acts. Looking now as well turns a
	// change into a plain answer here, before any confirmation.
	stamp := scanStamp(parent, row)

	err = unchanged(path, stamp, row)
	if err != nil {
		return core.Finding{}, err
	}

	f := core.Finding{
		Module: ModuleID, RuleID: rule.ID, Path: path, Name: e.Tilde(path),
		Size: row.Size, Files: row.Items,
		Risk: core.RiskCaution, Disposal: core.DisposalTrash, Stamp: stamp,
	}

	if row.Dir != nil && row.Dir.Unread > 0 {
		f.Access = core.AccessPartial
		f.Note = "Parts of it could not be read: it holds more than the size says. " + core.FullDiskAccessHint
	}

	return f, nil
}

// spelledAsOnDisk returns path with each component written the way the
// folder above it lists it. A component the folder lists exactly is
// kept. One it lists under another spelling takes the listed one: a
// volume that ignores letter case finds "library" as well as
// "Library", and one that ignores how an accented letter is written
// finds "é" as one character and as "e" with a combining accent. What
// cannot be listed stays as it is.
func spelledAsOnDisk(path string) string {
	out := "/"

	for name := range strings.SplitSeq(strings.TrimPrefix(path, "/"), "/") {
		out = filepath.Join(out, listedAs(out, name))
	}

	return out
}

// listedAs returns how the folder dir lists name.
//
// A name the folder does not list as it is written, and finds all the
// same, is another spelling of a name it does list. Which one is told
// by what the name leads to, not by rules of spelling: the listed name
// that is the same entry on disk. How a volume compares names (letter
// case, the two ways Unicode writes an accented letter, whatever else
// a filesystem folds) is then the volume's business, and the answer
// is right for all of them.
func listedAs(dir, name string) string {
	f, err := os.Open(dir)
	if err != nil {
		return name
	}

	defer func() { _ = f.Close() }()

	names, err := f.Readdirnames(-1)
	if err != nil || slices.Contains(names, name) {
		return name
	}

	found, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return name // the folder has nothing of that name, however it is spelled
	}

	var same []string

	for _, n := range names {
		listed, err := os.Lstat(filepath.Join(dir, n))
		if err == nil && os.SameFile(found, listed) {
			same = append(same, n)
		}
	}

	// A file with several names in one folder (hard links) is every one
	// of them: the one that differs only in letter case is meant, and
	// without such a one the name stays as it was written.
	if len(same) > 1 {
		same = slices.DeleteFunc(same, func(n string) bool { return !strings.EqualFold(n, name) })
	}

	if len(same) == 1 {
		return same[0]
	}

	return name
}

// notConfiguration refuses what in the home folder is configuration,
// or data the junk and uninstall modules know how to clean: anything
// in ~/Library, and the hidden entries at the top of the home folder
// (~/.zshrc, ~/.docker, ~/.config). What lies inside a hidden folder
// (an emulator image in ~/.android) may still go.
func notConfiguration(e env.Env, path string) error {
	rel, ok := strings.CutPrefix(path, e.Home+"/")
	if !ok {
		return nil
	}

	top, _, below := strings.Cut(rel, "/")

	switch {
	case top == "Library":
		return errLibrary
	case strings.HasPrefix(top, ".") && !below:
		return errHidden
	default:
		return nil
	}
}

// offerable tells whether the scan knows enough about an entry to
// offer it at all.
func offerable(row Row) error {
	switch {
	case row.File != nil && row.File.Flags&fileUnread != 0:
		return errUnread
	case row.Dir == nil:
		return nil
	case row.Dir.Flags&flagDenied != 0:
		return errUnread
	case row.Dir.Flags&flagMount != 0:
		return errMount
	case row.Dir.Flags&flagAlias != 0:
		return errAlias
	case row.Dir.Flags&flagHoldsMount != 0:
		return errHoldsMount
	default:
		return nil
	}
}

// covered reports whether a root of the rule lies above the path.
func covered(rule core.Rule, path string) bool {
	for _, root := range rule.Roots {
		if strings.HasPrefix(path, root.Path+"/") {
			return true
		}
	}

	return false
}

// scanStamp is the identity of an entry as the scan took it. A file
// is on the device of its folder.
func scanStamp(parent *Dir, row Row) core.Stamp {
	if row.Dir != nil {
		d := row.Dir

		return core.Stamp{Dev: d.Dev, Ino: d.Ino, Type: fs.ModeDir, Born: d.Born, Modified: d.Modified}
	}

	f := row.File

	return core.Stamp{Dev: parent.Dev, Ino: f.Ino, Type: f.Type(), Born: f.Born, Modified: f.Modified, Size: f.Length}
}

// unchanged reports whether the entry at path is still the one the
// scan measured: the same object, for a folder with nothing added or
// taken away directly inside, for a file with the same allocated size
// (a file rewritten in place keeps its identity, not its size).
func unchanged(path string, stamp core.Stamp, row Row) error {
	now, err := safedelete.Stamp(path)
	if err != nil {
		if errors.Is(err, safedelete.ErrVanished) {
			return errVanished
		}

		return err
	}

	if now != stamp {
		return errChanged
	}

	if row.File != nil {
		var st unix.Stat_t

		err := unix.Lstat(path, &st)
		if err != nil || allocated(&st) != row.File.Size {
			return errChanged
		}
	}

	return nil
}

// errMissing is why a named path that is not there cannot be taken.
var errMissing = errors.New("it does not exist")

// Resolve turns a path named on the command line ('broom clean --module
// diskusage --path ...') into what the engine is asked to move: the
// entry as it is now, measured, with the identity the engine checks
// again before it acts. It asks the engine first, so that a refused
// folder is not measured for nothing, and changes nothing on disk.
func (Module) Resolve(ctx context.Context, opts module.ScanOptions, path string) (core.Finding, core.Rule, error) {
	e := opts.Env
	rule := trashRule(e)

	// The folder the entry is in may be spelled through a link (/tmp on
	// macOS is /private/tmp): resolve it, never the entry itself. What
	// is listed and moved is then the real path.
	if parent, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(parent, filepath.Base(path))
	}

	// A volume that ignores letter case finds ~/library/Caches as well
	// as ~/Library/Caches. Every check below compares spellings, so
	// they get the one the disk has.
	path = spelledAsOnDisk(path)

	switch {
	case !opts.Config.Enabled(rule.ID):
		return core.Finding{}, rule, errOff
	case !covered(rule, path):
		return core.Finding{}, rule, errOutside
	}

	err := notConfiguration(e, path)
	if err != nil {
		return core.Finding{}, rule, err
	}

	stamp, err := safedelete.Stamp(path)
	if err != nil {
		if errors.Is(err, safedelete.ErrVanished) {
			return core.Finding{}, rule, errMissing
		}

		return core.Finding{}, rule, err
	}

	f := core.Finding{
		Module: ModuleID, RuleID: rule.ID, Path: path, Name: e.Tilde(path), Files: 1,
		Risk: core.RiskCaution, Disposal: core.DisposalTrash, Stamp: stamp,
	}

	engine := safedelete.New(e, safedelete.WithExclusions(opts.Config.Exclude))

	check := engine.PlanWith(ctx, []safedelete.Item{{Rule: rule, Finding: f}}, nil)[0]
	if check.Err != nil {
		return core.Finding{}, rule, check.Err
	}

	return measured(ctx, e, rule, f)
}

// measured fills in the size of a finding Resolve accepted.
func measured(ctx context.Context, e env.Env, rule core.Rule, f core.Finding) (core.Finding, core.Rule, error) {
	if !f.Stamp.Type.IsDir() {
		var st unix.Stat_t

		err := unix.Lstat(f.Path, &st)
		if err != nil {
			return core.Finding{}, rule, err
		}

		f.Size = allocated(&st)

		return f, rule, nil
	}

	res, err := Scan(ctx, f.Path, nil, e.Now)
	if err != nil {
		return core.Finding{}, rule, err
	}

	if res.Root.Flags&flagDenied != 0 && len(res.Root.Dirs)+len(res.Root.Files) == 0 {
		return core.Finding{}, rule, errUnread
	}

	f.Size, f.Files = res.Root.Size, res.Root.Items

	if res.Root.Unread > 0 {
		f.Access = core.AccessPartial
	}

	return f, rule, nil
}
