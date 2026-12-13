package safedelete

import (
	"errors"
	"fmt"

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
	// ErrAlreadyTrashed: the entry is in the Trash already.
	ErrAlreadyTrashed = errors.New("path is already in the Trash")
	// ErrNoAccess: the system denied the operation (file permissions or
	// macOS privacy protection).
	ErrNoAccess = errors.New("no access")
	// ErrIncomplete: a directory could not be emptied completely.
	ErrIncomplete = errors.New("some entries inside could not be removed")
	// ErrTestGuard: a test binary tried to act outside the temporary directory.
	ErrTestGuard = errors.New("test binary refused to act outside the temporary directory")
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
	case errors.Is(err, ErrNoAccess):
		return "no access"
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
		return err.Error()
	}
}
