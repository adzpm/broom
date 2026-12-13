package startup

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
)

// macOS keeps what System Settings shows under General > Login Items
// & Extensions in the background task management store, one file per
// user:
//
//	/private/var/db/com.apple.backgroundtaskmanagement/BackgroundItems-v<N>-<user UUID>.btm
//
// Apple documents no way to list these items: SMAppService answers an
// application only about its own helpers, and sfltool dumpbtm, the
// diagnostic tool, asks for an administrator. The store itself is
// readable by every user, so broom reads it, and only reads it. Its
// format (a keyed archive of ItemRecord objects) is not documented and
// changes between releases; what cannot be understood is reported as
// not readable, never guessed.

// Type bits of a record in the store.
const (
	btmApp       = 0x2     // an application
	btmLoginItem = 0x4     // a helper application in Contents/Library/LoginItems
	btmAgent     = 0x8     // a launch agent
	btmDaemon    = 0x10    // a launch daemon
	btmLegacy    = 0x10000 // defined by a property list in a LaunchAgents or LaunchDaemons folder
)

// Disposition bits of a record.
const (
	btmEnabled = 0x1 // registered to start
	btmAllowed = 0x2 // the switch in System Settings is on
)

// Users of the store that are not people: the items of the system,
// and the items of every user.
const (
	btmSystemUser = "FFFFEEEE-DDDD-CCCC-BBBB-AAAA00000000"
	btmEveryUser  = "FFFFEEEE-DDDD-CCCC-BBBB-AAAAFFFFFFFE"
)

var (
	errNoStore     = errors.New("the background items store was not found")
	errStoreAccess = errors.New("the background items store cannot be read")
	errStoreFormat = errors.New("the background items store has a form broom does not know")
)

// btmRecord is one item of the store.
type btmRecord struct {
	Type        int64
	Disposition int64
	Identifier  string
	Name        string
	Developer   string
	TeamID      string
	// URL is where the item lives: a file URL, or a path relative to
	// the application that contains it.
	URL        string
	Executable string
	// Container is the identifier of the record the item belongs to.
	Container string
	BundleID  string
}

// enabled reports whether the item is registered to start.
func (r btmRecord) enabled() bool { return r.Disposition&btmEnabled != 0 }

// allowed reports whether its switch in System Settings is on.
func (r btmRecord) allowed() bool { return r.Disposition&btmAllowed != 0 }

// is reports whether the record has the type bit.
func (r btmRecord) is(bit int64) bool { return r.Type&bit != 0 }

// path returns the file path of a record's URL, when it is a file URL.
func (r btmRecord) path() string {
	u, err := url.Parse(r.URL)
	if err != nil || u.Scheme != "file" {
		return ""
	}

	return filepath.Clean(u.Path)
}

// btmStore is what was read from the store.
type btmStore struct {
	// Records are the items of the user, of the system and of every
	// user together.
	Records []btmRecord
	// Version is the format version in the file names.
	Version int
}

// storeFile matches the per-user files of the store.
var storeFile = regexp.MustCompile(`^BackgroundItems-v(\d+)-([0-9A-Fa-f-]{36})\.btm$`)

// btmDir is where the store lives.
func btmDir(e env.Env) string {
	return e.SysPath("private", "var", "db", "com.apple.backgroundtaskmanagement")
}

// readBTM reads the user's part of the store and the two parts that
// are everybody's, in the newest format version present.
func readBTM(dir, userUUID string) (btmStore, error) {
	entries, err := os.ReadDir(dir)

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return btmStore{}, errNoStore
	case err != nil:
		return btmStore{}, fmt.Errorf("%w: %w", errStoreAccess, underlying(err))
	}

	// The newest version that has a file for this user wins; files of
	// older versions are left behind by system upgrades.
	version := 0

	for _, entry := range entries {
		m := storeFile.FindStringSubmatch(entry.Name())
		if m == nil || !strings.EqualFold(m[2], userUUID) {
			continue
		}

		if v, err := strconv.Atoi(m[1]); err == nil && v > version {
			version = v
		}
	}

	if version == 0 {
		return btmStore{}, errNoStore
	}

	store := btmStore{Version: version}

	for _, user := range []string{userUUID, btmSystemUser, btmEveryUser} {
		name := fmt.Sprintf("BackgroundItems-v%d-%s.btm", version, strings.ToUpper(user))

		records, err := readBTMFile(filepath.Join(dir, name))
		if err != nil {
			// The user's own part is the one that matters.
			if user == userUUID {
				return btmStore{}, storeError(err)
			}

			continue
		}

		store.Records = append(store.Records, records...)
	}

	return store, nil
}

// storeError says why the user's part of the store was not read: it
// is not what broom knows a store to be, or it could not be opened.
func storeError(err error) error {
	for _, form := range []error{
		errStoreFormat, plist.ErrMalformed, plist.ErrLimit, plist.ErrTooLarge, plist.ErrNotRegular, plist.ErrSymlink,
	} {
		if errors.Is(err, form) {
			return errStoreFormat
		}
	}

	return fmt.Errorf("%w: %w", errStoreAccess, underlying(err))
}

// readBTMFile decodes one file of the store: a keyed archive, whose
// objects sit in one list and refer to each other by index.
func readBTMFile(path string) ([]btmRecord, error) {
	// Only a regular file is opened, and only so much of it is read:
	// the store is the system's, but the reader does not rely on that.
	doc, err := plist.ReadDict(path, storeLimits)
	if err != nil {
		return nil, err
	}

	objects, ok := doc["$objects"].([]any)
	if !ok || str(doc["$archiver"]) != "NSKeyedArchiver" {
		return nil, errStoreFormat
	}

	archive := keyedArchive(objects)

	var (
		records []btmRecord
		classes int
	)

	for _, object := range objects {
		dict, ok := object.(map[string]any)
		if !ok || archive.className(dict) != "ItemRecord" {
			continue
		}

		classes++

		rec := btmRecord{
			Type:        num(archive.value(dict["type"])),
			Disposition: num(archive.value(dict["disposition"])),
			Identifier:  archive.text(dict["identifier"]),
			Name:        archive.text(dict["name"]),
			Developer:   archive.text(dict["developerName"]),
			TeamID:      archive.text(dict["teamIdentifier"]),
			URL:         archive.url(dict["url"]),
			Executable:  archive.text(dict["executablePath"]),
			Container:   archive.text(dict["container"]),
			BundleID:    archive.text(dict["bundleIdentifier"]),
		}

		// A record without a type says nothing broom can use.
		if rec.Type != 0 {
			records = append(records, rec)
		}
	}

	// A store without a single record of the known class is a store
	// in another form, not an empty one: every Mac has some items.
	if classes == 0 {
		return nil, errStoreFormat
	}

	return records, nil
}

// maxStoreText bounds one text of a record: a name, an identifier,
// a location.
const maxStoreText = 2048

// keyedArchive is the object list of an NSKeyedArchiver archive.
type keyedArchive []any

// value follows a reference into the object list.
func (a keyedArchive) value(v any) any {
	uid, ok := v.(plist.UID)
	if !ok {
		return v
	}

	if uid >= plist.UID(len(a)) {
		return nil
	}

	return a[uid]
}

// text reads a string, directly or through a reference. The archive
// writes "$null" for a value that is not there.
func (a keyedArchive) text(v any) string {
	s := str(a.value(v))
	if s == "$null" {
		return ""
	}

	// Cut before it is copied: a store could refer to one long text
	// from every field of every record.
	return printable(clip(s, maxStoreText))
}

// url reads a location: a string, or an archived NSURL.
func (a keyedArchive) url(v any) string {
	switch value := a.value(v).(type) {
	case string:
		if value == "$null" {
			return ""
		}

		return clip(value, maxStoreText)
	case map[string]any:
		return a.text(value["NS.relative"])
	default:
		return ""
	}
}

// className is the class of an archived object.
func (a keyedArchive) className(object map[string]any) string {
	class, _ := a.value(object["$class"]).(map[string]any)

	return str(class["$classname"])
}

// underlying drops the path from a file error: the message says
// which store, and a long path only pushes the reason off the screen.
func underlying(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}

	return err
}
