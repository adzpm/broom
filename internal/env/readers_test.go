package env

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The readers of macOS are told by where their program is, on the
// sealed system volume, and by its name; a program of the same name
// anywhere else is not one of them.
func TestSystemReadersAreToldByTheirProgram(t *testing.T) {
	const metadata = "/System/Library/Frameworks/CoreServices.framework/Versions/A/Frameworks/" +
		"Metadata.framework/Versions/A/Support/"

	for exe, want := range map[string]bool{
		metadata + "mdworker_shared": true,
		metadata + "mdworker":        true,
		"/System/Library/Frameworks/QuickLookThumbnailing.framework/Support/com.apple.quicklook.ThumbnailsAgent":       true,
		"/System/Library/Frameworks/QuickLook.framework/Versions/A/Resources/quicklookd.app/Contents/MacOS/quicklookd": true,
		"/System/Library/PrivateFrameworks/QuickLookSupport.framework/QuickLookSatellite":                              true,

		// The previewer the user has on screen: what the user is doing.
		"/System/Library/Frameworks/Quartz.framework/Versions/A/Frameworks/QuickLookUI.framework/Versions/A/" +
			"XPCServices/QuickLookUIService.xpc/Contents/MacOS/QuickLookUIService": false,
		// Another program of macOS: not a reader.
		"/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder": false,
		// The same name, a copy elsewhere.
		"/Users/someone/bin/mdworker_shared":                 false,
		"/private/tmp/mdworker_shared":                       false,
		"/usr/local/bin/mdworker_shared":                     false,
		"/Applications/X.app/Contents/MacOS/mdworker_shared": false,
		// On the writable data volume, through its own path.
		"/System/Volumes/Data/Users/someone/mdworker_shared": false,
		// Below a firmlink to the writable data volume.
		"/System/Library/CoreServices/CoreTypes.bundle/Contents/Library/mdworker_shared": false,
		// Not a clean path, or none.
		metadata + "../Support/mdworker_shared":       false,
		"/System/Library/Frameworks//mdworker_shared": false,
		"mdworker_shared":                             false,
		"":                                            false,
	} {
		assert.Equal(t, want, IsSystemReader(exe), exe)
	}
}
