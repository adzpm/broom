package safedelete

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/unix"
)

// Reasons the engine refuses or fails an item. Compare with errors.Is.
var (
	// ErrNotClean: the path is empty, relative, not clean or has a NUL byte.
	ErrNotClean = errors.New("path is not absolute and clean")
	// ErrBadRoot: a root declared by the rule is itself not absolute and clean.
	ErrBadRoot = errors.New("rule declares a root that is not absolute and clean")
	// ErrOutsideRoot: the path is not below any root its rule declares.
	ErrOutsideRoot = errors.New("path is outside the roots declared by its rule")
	// ErrNotDeclared: the path is below a root, but is not one of the
	// entries the rule declares there.
	ErrNotDeclared = errors.New("path is not among the entries its rule declares")
	// ErrLog: the removal log could not be written, so the run stopped.
	ErrLog = errors.New("cannot write the removal log")
	// ErrRootItself: the path is a root and the rule does not allow removing it.
	ErrRootItself = errors.New("path is a rule root and the rule does not allow removing the root itself")
	// ErrSymlinkInPath: a directory between the root and the entry is a symbolic link.
	ErrSymlinkInPath = errors.New("path passes through a symbolic link")
	// ErrProtected: the denylist or a user exclusion covers the path.
	ErrProtected = errors.New("path is protected")
	// ErrCrossDevice: the entry lives on another filesystem than its root.
	ErrCrossDevice = errors.New("path is on another filesystem than its rule root")
	// ErrChanged: the entry is not the one the scan saw.
	ErrChanged = errors.New("path changed since the scan")
	// ErrVanished: the entry no longer exists. Not a failure: nothing to do.
	ErrVanished = errors.New("path no longer exists")
	// ErrNoStamp: the finding carries no identity from the scan.
	ErrNoStamp = errors.New("finding has no scan stamp")
	// ErrRequiresAdmin: the rule needs administrator rights.
	ErrRequiresAdmin = errors.New("rule requires administrator rights, which broom does not use")
	// ErrBadDisposal: the finding names an unknown disposal mode, or asks
	// for permanent removal under a rule that declares the Trash.
	ErrBadDisposal = errors.New("disposal mode is unknown or harsher than the rule allows")
	// ErrNoTrash: there is no usable Trash for the volume of the entry.
	ErrNoTrash = errors.New("no usable Trash folder for this volume")
	// ErrHoldsMount: a directory to be moved to the Trash has another
	// volume mounted somewhere inside it.
	ErrHoldsMount = errors.New("another volume is mounted inside it")
	// ErrUnchecked: a directory to be moved to the Trash could not be
	// looked through in full, so what it holds cannot be vouched for.
	ErrUnchecked = errors.New("could not look through all of it to check what it holds")
	// ErrAlreadyTrashed: the entry is in the Trash already.
	ErrAlreadyTrashed = errors.New("path is already in the Trash")
	// ErrNoAccess: the system denied the operation (file permissions or
	// macOS privacy protection).
	ErrNoAccess = errors.New("no access")
	// ErrLocked: the entry carries a flag that keeps it in place
	// (Finder: Get Info, Locked). It wraps ErrNoAccess as well: the
	// system refused.
	ErrLocked = errors.New("locked")
	// ErrNotMovable: the entry cannot be moved to the Trash: it, or
	// the folder it is in, belongs to another user or is locked. The
	// error that wraps it says which.
	ErrNotMovable = errors.New("cannot be moved")
	// ErrIncomplete: a directory could not be emptied completely.
	ErrIncomplete = errors.New("some entries inside could not be removed")
	// ErrGuard: the guard of the rule held the entry back right before
	// it would have gone. The reason is wrapped.
	ErrGuard = errors.New("held back")
	// ErrTestGuard: a test binary tried to act outside the temporary directory.
	ErrTestGuard = errors.New("test binary refused to act outside the temporary directory")
)

// Reasons the engine does not put a trashed entry back. Compare with
// errors.Is.
var (
	// ErrNotLogged: the removal log has no such entry moved to the Trash.
	ErrNotLogged = errors.New("the removal log has no such entry in the Trash")
	// ErrRestored: the log says the entry was put back already.
	ErrRestored = errors.New("entry was restored already")
	// ErrSuperseded: a later run moved the same object to the Trash
	// again; that run is the one to undo.
	ErrSuperseded = errors.New("entry was trashed again by a later run")
	// ErrNotTrash: the logged Trash path is not in a Trash folder broom uses.
	ErrNotTrash = errors.New("logged path is not inside a Trash folder broom uses")
	// ErrNotMounted: the volume whose Trash holds the entry is not mounted.
	ErrNotMounted = errors.New("the volume of the entry is not mounted")
	// ErrNotInTrash: nothing is at the logged Trash path any more. Not a
	// failure: there is nothing to put back.
	ErrNotInTrash = errors.New("entry is no longer in the Trash")
	// ErrReplaced: another object has the entry's name in the Trash.
	ErrReplaced = errors.New("another entry has taken its place in the Trash")
	// ErrOccupied: something exists at the original path. Nothing is
	// ever replaced or merged; the entry stays in the Trash unless it
	// is restored next to it under a new name.
	ErrOccupied = errors.New("something else is at the original path now")
	// ErrFolderInTrash: the folder the entry was in is in the Trash
	// too. The engine does not make an empty folder in its place: the
	// real one is put back first (*FolderInTrashError says which).
	ErrFolderInTrash = errors.New("the folder it was in is in the Trash too")
	// ErrNoIdentity: the log line has no creation time for the entry,
	// and the filesystem records one. An inode number alone does not
	// say that the object is the one that was trashed.
	ErrNoIdentity = errors.New("the log has no creation time to recognize the entry by")
	// ErrNoParent: the folder the entry was in is gone and the engine
	// will not recreate it (it recreates folders inside the home
	// directory only), or something that is not a folder stands there.
	ErrNoParent = errors.New("the folder it was in is gone")
)

// DeniedError says which protection covers a path.
type DeniedError struct {
	// Path is the protected path that matched.
	Path string
	// Reason tells why it is protected.
	Reason string
}

func (e *DeniedError) Error() string {
	return fmt.Sprintf("path is protected: %s (%s)", e.Path, e.Reason)
}

// Is makes errors.Is(err, ErrProtected) true.
func (e *DeniedError) Is(target error) bool { return target == ErrProtected }

// classify turns a raw system error into the engine's vocabulary.
func classify(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.ENOENT):
		return ErrVanished
	case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM), errors.Is(err, unix.EROFS):
		return fmt.Errorf("%w: %w", ErrNoAccess, err)
	default:
		return err
	}
}

// explainNoAccess is Explain for a refusal of the system: of a locked
// entry, that it is locked.
func explainNoAccess(err error) string {
	if errors.Is(err, ErrLocked) {
		return "locked"
	}

	return "no access"
}

// Explain turns an engine error into a short phrase for the user.
func Explain(err error) string {
	var denied *DeniedError

	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrVanished):
		return "already gone"
	case errors.Is(err, ErrChanged):
		return "changed since the scan"
	case errors.As(err, &denied):
		return "protected: " + denied.Reason
	case errors.Is(err, context.Canceled), errors.Is(err, ErrHoldsMount), errors.Is(err, ErrUnchecked),
		errors.Is(err, ErrGuard), errors.Is(err, ErrNotMovable):
		return explainCheck(err)
	case errors.Is(err, ErrNoAccess):
		return explainNoAccess(err)
	case errors.Is(err, ErrCrossDevice):
		return "on another volume"
	case errors.Is(err, ErrSymlinkInPath):
		return "reached through a symbolic link"
	case errors.Is(err, ErrNoTrash):
		return "no Trash on that volume"
	case errors.Is(err, ErrAlreadyTrashed):
		return "already in the Trash"
	case errors.Is(err, ErrIncomplete):
		return "partly removed"
	case errors.Is(err, ErrNotDeclared):
		return "not something its rule covers"
	case errors.Is(err, ErrLog):
		return "the removal log could not be written"
	default:
		return explainCommand(err)
	}
}

// explainCommand is Explain for what another program removes.
func explainCommand(err error) string {
	switch {
	case errors.Is(err, ErrNoCommand):
		return "only listed: broom does not remove it"
	case errors.Is(err, ErrStillThere):
		return "still in its place, so the command after the move did not run"
	case errors.Is(err, ErrCommand):
		return err.Error()
	default:
		return explainRestore(err)
	}
}

// explainRestore is Explain for the reasons an entry is not put back.
func explainRestore(err error) string {
	switch {
	case errors.Is(err, ErrNotInTrash):
		return "no longer in the Trash"
	case errors.Is(err, ErrReplaced):
		return "another entry has its name in the Trash now"
	case errors.Is(err, ErrOccupied):
		return "something else is at the original path now"
	case errors.Is(err, ErrFolderInTrash):
		return "its folder is in the Trash too: restore that first"
	case errors.Is(err, ErrNoIdentity):
		return "the log has no creation time to recognize it by"
	case errors.Is(err, ErrNoParent):
		return explainNoParent(err)
	case errors.Is(err, ErrNotMounted):
		return "its volume is not mounted"
	case errors.Is(err, ErrRestored):
		return "restored already"
	case errors.Is(err, ErrSuperseded):
		return "trashed again by a later run"
	case errors.Is(err, ErrNotLogged):
		return "not in the removal log"
	case errors.Is(err, ErrNotTrash):
		return "not in a Trash folder broom uses"
	default:
		return err.Error()
	}
}

// FolderInTrashError names the folder that has to be put back before
// an entry that was inside it.
type FolderInTrashError struct {
	// Folder is the entry of the log that is the folder.
	Folder Trashed
}

func (e *FolderInTrashError) Error() string {
	return ErrFolderInTrash.Error() + ": " + e.Folder.Path
}

// Is makes errors.Is(err, ErrFolderInTrash) true.
func (e *FolderInTrashError) Is(target error) bool { return target == ErrFolderInTrash }

// explainNoParent tells the two ways a destination folder can be
// unusable apart: gone where the engine does not recreate it, or
// taken by something that is not a folder.
func explainNoParent(err error) string {
	if errors.Is(err, unix.ENOTDIR) {
		return "a file stands where its folder was"
	}

	return "its folder is gone, and folders are recreated only inside the home directory"
}

// explainCheck explains what the last checks found: the look through
// a folder, and a rule's guard.
func explainCheck(err error) string {
	switch {
	case errors.Is(err, ErrGuard):
		return strings.TrimPrefix(err.Error(), ErrGuard.Error()+": ")
	case errors.Is(err, context.Canceled):
		return "stopped before it was checked"
	default:
		return err.Error()
	}
}
