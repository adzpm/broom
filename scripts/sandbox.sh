#!/usr/bin/env sh
# Builds a throwaway fixture tree that looks like a Mac home directory
# full of junk, for trying broom without touching real data.
#
# Usage: sandbox.sh <dir>      then: BROOM_SANDBOX=<dir> broom
set -eu

ROOT="${1:?usage: sandbox.sh <dir>}"

if [ -e "$ROOT" ]; then
	echo "refusing to build a sandbox in an existing path: $ROOT" >&2
	exit 1
fi

HOME_DIR="$ROOT/Users/sandbox"

# fill <path> <kilobytes>: a file of that size, with its directories.
fill() {
	mkdir -p "$(dirname "$1")"
	dd if=/dev/urandom of="$1" bs=1024 count="$2" 2>/dev/null
}

L="$HOME_DIR/Library"

# System junk.
fill "$L/Caches/com.spotify.client/Data/a.file" 9000
fill "$L/Caches/com.spotify.client/Data/b.file" 3000
fill "$L/Caches/com.example.editor/index.db" 2400
fill "$L/Caches/com.apple.helpd/cache.db" 300
fill "$L/Caches/Zed/blob" 700
fill "$L/Caches/sometool/data.bin" 1300
fill "$L/Caches/pypoetry/virtualenvs/app-py3.13/bin/python" 900
fill "$L/Logs/Example App/app.log" 450
fill "$L/Logs/zoom.us/zoom.log" 120
mkdir -p "$L/Logs/broom" && echo "{\"time\":\"2026-01-01T00:00:00Z\",\"note\":\"an earlier run\"}" > "$L/Logs/broom/removals.jsonl"
fill "$L/Logs/DiagnosticReports/Example_2026-01-01.ips" 40
fill "$L/Application Support/CrashReporter/Example_ABC.plist" 4
fill "$HOME_DIR/.Trash/old-installer.dmg" 5200
fill "$HOME_DIR/.Trash/notes.txt" 8

# Browsers.
fill "$L/Caches/Google/Chrome/Default/Cache/data_1" 6100
fill "$L/Caches/Google/Chrome/Default/Code Cache/js" 1900
fill "$L/Caches/Google/Chrome/Profile 1/Cache/data_1" 800
fill "$L/Application Support/Google/Chrome/Default/History" 900
fill "$L/Application Support/Google/Chrome/Default/History-journal" 10
fill "$L/Application Support/Google/Chrome/Default/Cookies" 300
fill "$L/Application Support/Google/Chrome/Default/Sessions/Session_1" 200
fill "$L/Application Support/Google/Chrome/Default/Bookmarks" 20
fill "$L/Caches/com.apple.Safari/WebKitCache/blob" 2100
fill "$L/Caches/Firefox/Profiles/abc.default/cache2/entries/1" 1500
fill "$L/Application Support/Firefox/Profiles/abc.default/cookies.sqlite" 150
fill "$L/Application Support/Firefox/Profiles/abc.default/places.sqlite" 500

# Developer.
fill "$L/Developer/Xcode/DerivedData/MyApp-abcdef/Build/Products/app" 12000
fill "$L/Developer/Xcode/DerivedData/Other-123456/Index/store" 4000
fill "$L/Developer/Xcode/iOS DeviceSupport/17.0 (21A329)/Symbols/dyld" 7000
fill "$L/Developer/Xcode/Archives/2026-01-01/MyApp.xcarchive/Info.plist" 2500
fill "$L/Caches/Homebrew/downloads/go--1.27.bottle.tar.gz" 8000
fill "$HOME_DIR/.npm/_cacache/content-v2/sha512/aa/bb" 3300
fill "$HOME_DIR/.npm/_logs/2026-01-01-debug.log" 30
fill "$L/Caches/pip/http-v2/a/b/c" 1100
fill "$L/Caches/go-build/aa/aa-d" 5100
fill "$HOME_DIR/go/pkg/mod/github.com/example/lib@v1.0.0/lib.go" 600
chmod -R a-w "$HOME_DIR/go/pkg/mod/github.com/example/lib@v1.0.0"
fill "$HOME_DIR/.gradle/caches/modules-2/files-2.1/lib.jar" 4400
fill "$HOME_DIR/.m2/repository/org/example/lib/1.0/lib-1.0.jar" 900
fill "$L/Caches/JetBrains/GoLand2026.2/index/shard" 6600
fill "$L/Caches/JetBrains/GoLand2026.2/LocalHistory/changes.storageData" 400
fill "$L/Caches/JetBrains/GoLand2026.2/caches/content.dat" 2100
fill "$L/Caches/Google/AndroidStudio2026.2.1/index/shard" 3700
fill "$L/Caches/Google/AndroidStudio2026.2.1/caches/content.dat" 1800
fill "$L/Caches/Google/AndroidStudio2026.2.1/LocalHistory/changes.storageData" 500

# Other.
fill "$L/Application Support/MobileSync/Backup/00008030-000A51DA3C22802E/Manifest.db" 15000
fill "$L/Application Support/MobileSync/Backup/00008030-001C29E82E38802E/Manifest.db" 9000

# What a cleaner must never touch.
fill "$HOME_DIR/Documents/thesis.docx" 300
fill "$HOME_DIR/Pictures/Photos Library.photoslibrary/database/Photos.sqlite" 800
fill "$HOME_DIR/.ssh/id_ed25519" 1
fill "$L/Keychains/login.keychain-db" 60
fill "$L/Preferences/com.example.editor.plist" 4

# A link out of the caches: the link may go, its target must stay.
ln -s "$HOME_DIR/Documents" "$L/Caches/link-to-documents"

# One application "runs": its data is marked, never selected silently.
cat > "$ROOT/processes.json" <<JSON
[{"pid": 4242, "path": "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "name": "Google Chrome", "bundle_id": "com.google.Chrome"}]
JSON

echo "sandbox ready: $ROOT"
echo "try: BROOM_SANDBOX=$ROOT broom"
