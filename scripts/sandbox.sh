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

# Large and old files. Big files are written as zeros, which is quick.
# Old ones get timestamps from years ago and the record macOS keeps of
# the last opening (a fixture just written has a fresh change time, so
# without that record its age would not be known).
big() {
	mkdir -p "$(dirname "$1")"
	dd if=/dev/zero of="$1" bs=1048576 count="$2" 2>/dev/null
}
le64() { # le64 <n>: n as 8 bytes, little-endian, in hex
	n=$1 i=0 hex=""
	while [ $i -lt 8 ]; do hex="$hex$(printf '%02x' $((n % 256)))"; n=$((n / 256)); i=$((i + 1)); done
	printf '%s' "$hex"
}
old() {
	touch -a -m -t "$1" "$2"
	sec=$(date -j -f %Y%m%d%H%M "$1" +%s)
	xattr -wx 'com.apple.lastuseddate#PS' "$(le64 "$sec")$(le64 0)" "$2"
}
big "$HOME_DIR/Movies/Holiday 2019.mov" 240
old 202001151200 "$HOME_DIR/Movies/Holiday 2019.mov"
ln "$HOME_DIR/Movies/Holiday 2019.mov" "$HOME_DIR/Movies/Holiday 2019 (same file).mov"
big "$HOME_DIR/Downloads/ubuntu-24.04-desktop.iso" 150
old 202406011200 "$HOME_DIR/Downloads/ubuntu-24.04-desktop.iso"
big "$HOME_DIR/Downloads/Zoom.pkg" 110
big "$HOME_DIR/Documents/backups/photos-2022.zip" 130
old 202212311200 "$HOME_DIR/Documents/backups/photos-2022.zip"
big "$HOME_DIR/Desktop/Screen Recording.mov" 120
big "$HOME_DIR/Documents/old/report-2021.pdf" 12
old 202103011200 "$HOME_DIR/Documents/old/report-2021.pdf"
big "$HOME_DIR/Music/demo take 3.wav" 25
old 202209011200 "$HOME_DIR/Music/demo take 3.wav"
big "$HOME_DIR/Downloads/[draft] cut*.mp4" 14
old 202304011200 "$HOME_DIR/Downloads/[draft] cut*.mp4"
big "$HOME_DIR/Downloads/recent-notes.zip" 30
ln -s "$HOME_DIR/Movies/Holiday 2019.mov" "$HOME_DIR/Desktop/Holiday link.mov"
# Old files where the large file scan must not look.
for f in "Pictures/Photos Library.photoslibrary/originals/IMG_0001.heic" \
	"Applications/Tool.app/Contents/MacOS/tool" \
	"projects/app/.git/objects/pack/pack-1.pack" \
	"projects/app/node_modules/electron/dist/Electron" \
	".cache/huggingface/model.bin" \
	"Library/Caches/old-big.bin" \
	"Documents/Talk.key/Data/movie.mov" \
	"Documents/Image-Line/Downloads/LibTorch/libtorch_cpu.dylib" \
	"projects/api/venv/lib/python3.12/site-packages/grpc/cygrpc.so" \
	"Documents/Dropbox/shared.mov"; do
	big "$HOME_DIR/$f" 11
	old 201901011200 "$HOME_DIR/$f"
done

# Duplicates: identical files in several places, for the duplicate finder.
# copy <from> <to>: a byte-for-byte copy, with its directories.
copy() {
	mkdir -p "$(dirname "$2")"
	cp "$1" "$2"
}

fill "$HOME_DIR/Movies/trip-2024.mov" 24000
copy "$HOME_DIR/Movies/trip-2024.mov" "$HOME_DIR/Downloads/trip-2024 (1).mov"
copy "$HOME_DIR/Movies/trip-2024.mov" "$HOME_DIR/Desktop/old stuff/trip-2024 copy.mov"
fill "$HOME_DIR/Pictures/2023/IMG_0412.heic" 3100
copy "$HOME_DIR/Pictures/2023/IMG_0412.heic" "$HOME_DIR/Pictures/unsorted/IMG_0412.heic"
copy "$HOME_DIR/Pictures/2023/IMG_0412.heic" "$HOME_DIR/Documents/scans/IMG_0412.heic"
copy "$HOME_DIR/Pictures/2023/IMG_0412.heic" "$HOME_DIR/Downloads/IMG_0412.heic"
fill "$HOME_DIR/Documents/taxes/2025-return.pdf" 1800
copy "$HOME_DIR/Documents/taxes/2025-return.pdf" "$HOME_DIR/Downloads/2025-return.pdf"
fill "$HOME_DIR/Music/album/01 intro.flac" 5200
copy "$HOME_DIR/Music/album/01 intro.flac" "$HOME_DIR/Music/album (backup)/01 intro.flac"
# The original is the oldest: it is the copy that stays by default.
touch -t 202401151200 "$HOME_DIR/Movies/trip-2024.mov" "$HOME_DIR/Pictures/2023/IMG_0412.heic" \
	"$HOME_DIR/Documents/taxes/2025-return.pdf" "$HOME_DIR/Music/album/01 intro.flac"
# A copy with a Finder comment of its own: marked, never selected for the user.
copy "$HOME_DIR/Pictures/2023/IMG_0412.heic" "$HOME_DIR/Pictures/favorites/IMG_0412.heic"
if command -v xattr >/dev/null 2>&1; then
	xattr -w com.apple.metadata:kMDItemFinderComment "the one I printed" "$HOME_DIR/Pictures/favorites/IMG_0412.heic"
fi
# Two names of one file are not duplicates of each other.
ln "$HOME_DIR/Music/album/01 intro.flac" "$HOME_DIR/Music/01 intro (hard link).flac"
# Same size, other content: not a duplicate.
fill "$HOME_DIR/Movies/other-trip.mov" 24000
# Identical files a duplicate finder must not offer: inside a bundle, a
# library package, the working tree of a repository (two checkouts of
# one), a tool cache, a hidden folder, the Library, or behind a link.
copy "$HOME_DIR/Movies/trip-2024.mov" "$HOME_DIR/Applications/Player.app/Contents/Resources/demo.mov"
copy "$HOME_DIR/Pictures/2023/IMG_0412.heic" "$HOME_DIR/Pictures/Photos Library.photoslibrary/originals/A/IMG_0412.heic"
copy "$HOME_DIR/Documents/taxes/2025-return.pdf" "$HOME_DIR/Code/site/.git/objects/pack/pack-1.pack"
copy "$HOME_DIR/Documents/taxes/2025-return.pdf" "$HOME_DIR/Code/site/node_modules/lib/blob.bin"
copy "$HOME_DIR/Music/album/01 intro.flac" "$HOME_DIR/Code/site/assets/intro.flac"
copy "$HOME_DIR/Music/album/01 intro.flac" "$HOME_DIR/Code/site-feature/assets/intro.flac"
echo "gitdir: ../site/.git/worktrees/site-feature" > "$HOME_DIR/Code/site-feature/.git"
copy "$HOME_DIR/Documents/taxes/2025-return.pdf" "$HOME_DIR/.cache/tool/blob.bin"
copy "$HOME_DIR/Movies/trip-2024.mov" "$L/Application Support/Player/demo.mov"
ln -s "$HOME_DIR/Movies" "$HOME_DIR/Desktop/link-to-movies"

# A link out of the caches: the link may go, its target must stay.
ln -s "$HOME_DIR/Documents" "$L/Caches/link-to-documents"

# Applications, and what they leave behind, for the uninstaller.
"$(dirname "$0")/sandbox-uninstall.sh" "$ROOT"

# One application "runs": its data is marked, never selected silently.
cat > "$ROOT/processes.json" <<JSON
[{"pid": 4242, "path": "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "name": "Google Chrome", "bundle_id": "com.google.Chrome"}]
JSON

echo "sandbox ready: $ROOT"
echo "try: BROOM_SANDBOX=$ROOT broom"
