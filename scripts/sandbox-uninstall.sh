#!/usr/bin/env sh
# Adds applications, and what applications leave behind, to a fixture
# tree built by sandbox.sh: something to try the uninstaller on.
#
# Usage: sandbox-uninstall.sh <dir>     (sandbox.sh calls it)
set -eu

ROOT="${1:?usage: sandbox-uninstall.sh <dir>}"
HOME_DIR="$ROOT/Users/sandbox"
L="$HOME_DIR/Library"
APPS="$ROOT/Applications"

# fill <path> <kilobytes>: a file of that size, with its directories.
fill() {
	mkdir -p "$(dirname "$1")"
	dd if=/dev/urandom of="$1" bs=1024 count="$2" 2>/dev/null
}

# bundle <path> <bundle id> <name> <version> <kilobytes>: an application.
bundle() {
	mkdir -p "$1/Contents/MacOS"
	cat > "$1/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key><string>$2</string>
	<key>CFBundleName</key><string>$3</string>
	<key>CFBundleShortVersionString</key><string>$4</string>
</dict>
</plist>
PLIST
	fill "$1/Contents/MacOS/$3" "$5"
}

# agent <path> <label> <program>: a launch agent.
agent() {
	mkdir -p "$(dirname "$1")"
	cat > "$1" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>$2</string>
	<key>ProgramArguments</key><array><string>$3</string></array>
</dict>
</plist>
PLIST
}

# An ordinary application with leftovers of every kind. Its caches and
# preferences come from sandbox.sh.
E="$APPS/Example Editor.app"
bundle "$E" com.example.editor "Example Editor" 4.2.1 21000
bundle "$E/Contents/Frameworks/Example Editor Helper.app" com.example.editor.helper "Example Editor Helper" 4.2.1 300
bundle "$E/Contents/Frameworks/Updater.app" org.sparkle-project.Updater Updater 2.0 100
fill "$L/Application Support/Example Editor/workspace.db" 3200
fill "$L/Application Support/com.example.editor.helper/state" 40
fill "$L/Caches/com.example.editor.ShipIt/update.zip" 5100
fill "$L/Preferences/ByHost/com.example.editor.0A1B2C3D-0000-4000-8000-00000000C0DE.plist" 4
fill "$L/Containers/com.example.editor/Data/Documents/draft.txt" 600
fill "$L/Group Containers/EXAMPLE123.com.example.shared/store.db" 900
fill "$L/Group Containers/EXAMPLE123.com.example.suite/store.db" 700
fill "$L/Saved Application State/com.example.editor.savedState/windows.plist" 12
fill "$L/HTTPStorages/com.example.editor/httpstorages.sqlite" 80
fill "$L/HTTPStorages/com.example.editor.binarycookies" 4
fill "$L/WebKit/com.example.editor/WebsiteData/data" 250
fill "$L/Logs/Example Editor/editor.log" 90
fill "$L/Cookies/com.example.editor.binarycookies" 4
fill "$L/Application Scripts/com.example.editor/script.scpt" 4
agent "$L/LaunchAgents/com.example.editor.updater.plist" com.example.editor.updater \
	"/Applications/Example Editor.app/Contents/MacOS/Example Editor"
agent "$L/LaunchAgents/com.example.editor.sync.plist" com.example.editor.sync \
	"/Applications/Example Editor.app/Contents/MacOS/Example Editor"
# What only an administrator may remove: listed, never touched.
agent "$ROOT/Library/LaunchDaemons/com.example.editor.daemon.plist" com.example.editor.daemon /usr/local/bin/editord
fill "$ROOT/Library/Application Support/Example Editor/license.dat" 16

# A second application of the same developer shares one group.
bundle "$APPS/Example Viewer.app" com.example.viewer "Example Viewer" 1.0 4000

# From the App Store, in a folder inside Applications.
bundle "$APPS/Utilities/Notes Plus.app" com.vendor.notesplus "Notes Plus" 2.0 6000
fill "$APPS/Utilities/Notes Plus.app/Contents/_MASReceipt/receipt" 4
fill "$L/Containers/com.vendor.notesplus/Data/Library/notes.db" 1500

# Running (see processes.json): refused until it is quit.
bundle "$APPS/Google Chrome.app" com.google.Chrome "Google Chrome" 131.0 9000

# In the user's own Applications folder, with data named after it.
bundle "$HOME_DIR/Applications/Zed.app" dev.zed.Zed Zed 0.165 8000
fill "$L/Application Support/Zed/db/0-stable/db.sqlite" 2100

# One the user has no right to move, as if root owned it.
bundle "$APPS/Locked Tool.app" com.vendor.lockedtool "Locked Tool" 3.1 2000
fill "$L/Preferences/com.vendor.lockedtool.plist" 4
chmod a-w "$APPS/Locked Tool.app"

# What ships with macOS: the system volume, and a link into it.
bundle "$ROOT/System/Applications/Calculator.app" com.apple.calculator Calculator 11.0 500
bundle "$ROOT/System/Applications/Safari.app" com.apple.Safari Safari 18.0 500
ln -s ../System/Applications/Safari.app "$APPS/Safari.app"

# Leftovers of applications that are gone, and four that only look so:
# a component of macOS, an application installed elsewhere, one whose
# developer still has something installed, and the data of a command
# line tool.
fill "$L/Application Support/com.gone.painter/canvas.db" 4800
fill "$L/Caches/com.gone.painter/thumbs" 1900
fill "$L/Preferences/com.gone.painter.plist" 4
fill "$L/Saved Application State/org.oldtool.Player.savedState/windows.plist" 8
fill "$L/Preferences/com.apple.finder.plist" 4
fill "$L/Preferences/net.portable.tool.plist" 4
fill "$L/Preferences/com.example.retired.plist" 4
fill "$L/HTTPStorages/dev.clitools.fetcher/httpstorages.sqlite" 40

# Homebrew on Apple silicon, with three casks: Example Viewer, which is
# nothing but its application; Zed, which also links a command and its
# completions, so that its record is left to Homebrew; and Sketchbook,
# whose application is gone while Homebrew still lists it. A record is
# what Homebrew 7 keeps: an installed caskfile, and in the receipt what
# uninstalling does.
# cask <token> <version> <app> <uninstall_artifacts>
cask() {
	R="$ROOT/opt/homebrew/Caskroom/$1"
	mkdir -p "$R/.metadata/$2/20261201120000.000/Casks" "$R/$2"
	echo '{}' > "$R/.metadata/$2/20261201120000.000/Casks/$1.json"
	printf '{"homebrew_version":"7.0.20","loaded_from_api":true,"uninstall_flight_blocks":false,"uninstall_artifacts":%s}\n' \
		"$4" > "$R/.metadata/INSTALL_RECEIPT.json"
	printf '{"default":{"appdir":"/Applications"},"env":{},"explicit":{}}\n' > "$R/.metadata/config.json"
	ln -s "/Applications/$3" "$R/$2/$3"
}
cask example-viewer 1.0 "Example Viewer.app" '[{"app":["Example Viewer.app"]},{"zap":[{"trash":"~/Library/Preferences/com.example.viewer.plist"}]}]'
cask zed 0.165 Zed.app '[{"uninstall":[{"quit":"dev.zed.Zed"}]},{"app":["Zed.app",{"target":"~/Applications/Zed.app"}]},{"binary":["/Applications/Zed.app/Contents/MacOS/cli",{"target":"zed"}]}]'
cask sketchbook 2.4 Sketchbook.app '[{"app":["Sketchbook.app"]}]'

# Locked Tool came in an installer package, with a helper and a support
# folder in /Library that only an administrator may change, and the
# vendor's own uninstaller there. Its receipt is in the installer
# database (see packages below).
fill "$ROOT/Library/Application Support/Locked Tool/helper.db" 300
mkdir -p "$ROOT/Library/Application Support/Locked Tool/Uninstall Locked Tool.app/Contents/MacOS"
fill "$ROOT/Library/Application Support/Locked Tool/Uninstall Locked Tool.app/Contents/MacOS/uninstall" 40
chmod a-w "$ROOT/Library/Application Support/Locked Tool"
fill "$ROOT/Library/Audio/Plug-Ins/VST3/Locked Tool.vst3/Contents/MacOS/Locked Tool" 900
chmod -R a-w "$ROOT/Library/Audio/Plug-Ins/VST3/Locked Tool.vst3"
fill "$ROOT/private/var/db/receipts/com.vendor.lockedtool.pkg.plist" 4
fill "$ROOT/private/var/db/receipts/com.vendor.lockedtool.pkg.bom" 12

# What codesign, Spotlight and mdls would say here. What launchd has
# loaded is in launchd.json (scripts/sandbox.sh writes it), for the
# uninstaller as for the startup items: com.example.editor.sync runs.
cat > "$ROOT/uninstall.json" <<JSON
{
  "signatures": {
    "Applications/Example Editor.app": {
      "team": "EXAMPLE123", "groups": ["EXAMPLE123.com.example.shared", "EXAMPLE123.com.example.suite"]
    },
    "Applications/Example Viewer.app": {"team": "EXAMPLE123", "groups": ["EXAMPLE123.com.example.suite"]}
  },
  "last_used": {
    "Applications/Example Editor.app": "2026-11-30T09:15:00Z",
    "Applications/Google Chrome.app": "2026-12-12T18:40:00Z",
    "Applications/Utilities/Notes Plus.app": "2025-03-02T11:00:00Z",
    "Users/sandbox/Applications/Zed.app": "2026-12-01T08:00:00Z"
  },
  "elsewhere": ["net.portable.tool"],
  "commands": ["fetcher"],
  "packages": [
    {"id": "com.apple.pkg.CLTools_Executables", "version": "16.0", "location": "/", "files": ["Library/Developer"]},
    {"id": "com.vendor.lockedtool.pkg", "version": "3.1", "location": "/", "files": [
      "Applications", "Applications/Locked Tool.app", "Applications/Locked Tool.app/Contents",
      "Applications/Locked Tool.app/Contents/Info.plist", "Applications/Locked Tool.app/Contents/MacOS",
      "Library", "Library/Application Support", "Library/Application Support/Locked Tool",
      "Library/Application Support/Locked Tool/helper.db",
      "Library/Application Support/Locked Tool/Uninstall Locked Tool.app",
      "Library/Application Support/Locked Tool/Uninstall Locked Tool.app/Contents",
      "Library/Application Support/Locked Tool/Uninstall Locked Tool.app/Contents/MacOS",
      "Library/Application Support/Locked Tool/Uninstall Locked Tool.app/Contents/MacOS/uninstall",
      "Library/LaunchDaemons", "Library/LaunchDaemons/com.vendor.lockedtool.helper.plist",
      "Library/Audio", "Library/Audio/Plug-Ins", "Library/Audio/Plug-Ins/VST3",
      "Library/Audio/Plug-Ins/VST3/Locked Tool.vst3", "Library/Audio/Plug-Ins/VST3/Locked Tool.vst3/Contents",
      "Library/Audio/Plug-Ins/VST3/Locked Tool.vst3/Contents/MacOS",
      "Library/Audio/Plug-Ins/VST3/Locked Tool.vst3/Contents/MacOS/Locked Tool",
      "Library/Extensions/LockedTool.kext"
    ]}
  ]
}
JSON
