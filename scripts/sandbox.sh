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

# Project artifacts: dependency and build folders next to the files of
# their projects. A repository is made by hand (git reads it, and its
# index is empty: it tracks nothing), so that building the sandbox
# needs no git; its .gitignore says what git ignores (a folder of an
# ordinary name, such as dist or build, is offered only when git
# ignores it). Each project gets the date it last changed; what is
# next to the artifacts is dated so, the artifacts are not.
P="$HOME_DIR/Developer"
repo() {
	mkdir -p "$1/.git/objects" "$1/.git/refs/heads"
	echo "ref: refs/heads/main" >"$1/.git/HEAD"
}
# dated <date> <project> <artifact>...: the project and what is in it,
# outside its artifacts and its hidden folders, last changed then.
dated() {
	when=$1 project=$2
	shift 2
	prune=""
	for a in "$@"; do prune="$prune -path $project/$a -prune -o"; done
	# shellcheck disable=SC2086
	find "$project" -path "$project/.git" -prune -o $prune -exec touch -h -t "$when" {} +
}
repo "$P/web-shop"
printf 'node_modules/\n.next/\n/dist/\n' >"$P/web-shop/.gitignore"
fill "$P/web-shop/package.json" 2
fill "$P/web-shop/src/app.tsx" 12
fill "$P/web-shop/node_modules/react-dom/cjs/react-dom.development.js" 19000
fill "$P/web-shop/node_modules/typescript/lib/typescript.js" 16000
fill "$P/web-shop/node_modules/.bin/tsc" 4
fill "$P/web-shop/.next/cache/webpack/client-development/0.pack" 11000
fill "$P/web-shop/dist/assets/index.js" 3600
dated 202612121000 "$P/web-shop" node_modules .next dist
fill "$P/ml-notebook/pyproject.toml" 2
fill "$P/ml-notebook/src/model/train.py" 8
fill "$P/ml-notebook/src/model/__pycache__/train.cpython-312.pyc" 180
mkdir -p "$P/ml-notebook/.venv"
printf 'home = /usr/local/bin\nversion = 3.12.4\n' >"$P/ml-notebook/.venv/pyvenv.cfg"
fill "$P/ml-notebook/.venv/lib/python3.12/site-packages/numpy/core/_multiarray_umath.so" 21000
dated 202403151200 "$P/ml-notebook" .venv src/model/__pycache__
repo "$P/cli-tool"
fill "$P/cli-tool/Cargo.toml" 1
fill "$P/cli-tool/src/main.rs" 6
mkdir -p "$P/cli-tool/target"
printf 'Signature: 8a477f597d28d172789f06886806bc55\n# This file is a cache directory tag created by cargo.\n' \
	>"$P/cli-tool/target/CACHEDIR.TAG"
fill "$P/cli-tool/target/debug/deps/libclap-4f2a.rlib" 26000
fill "$P/cli-tool/target/debug/cli-tool" 9000
dated 202506101200 "$P/cli-tool" target
repo "$P/ios-app"
printf 'Pods/\n' >"$P/ios-app/.gitignore"
fill "$P/ios-app/Podfile" 1
fill "$P/ios-app/App.xcodeproj/project.pbxproj" 30
fill "$P/ios-app/Pods/Alamofire/Source/Session.swift" 9200
dated 202309011200 "$P/ios-app" Pods
repo "$P/android-app"
printf 'build/\n.gradle/\n' >"$P/android-app/.gitignore"
fill "$P/android-app/settings.gradle.kts" 1
fill "$P/android-app/app/build.gradle.kts" 2
fill "$P/android-app/app/src/main/kotlin/Main.kt" 4
fill "$P/android-app/app/build/outputs/apk/debug/app-debug.apk" 15000
fill "$P/android-app/.gradle/8.10/executionHistory/executionHistory.bin" 2800
dated 202511201200 "$P/android-app" app/build .gradle
# Not artifacts: a node_modules without its package.json, and a
# project file without its folder.
fill "$P/scratch/node_modules/left-pad/index.js" 2
fill "$P/notes/package.json" 1

# A link out of the caches: the link may go, its target must stay.
ln -s "$HOME_DIR/Documents" "$L/Caches/link-to-documents"

# Applications, and what they leave behind, for the uninstaller.
"$(dirname "$0")/sandbox-uninstall.sh" "$ROOT"

# What the list of outdated applications reads, and what stands in for
# the servers it asks.
"$(dirname "$0")/sandbox-updates.sh" "$ROOT"

# Startup items: launch agents, daemons and login items. What launchd
# "has loaded" here is in launchd.json; broom never asks the real
# launchd about a sandbox.

# job <file> <label> <xml of the other keys>: a launchd property list.
job() {
	mkdir -p "$(dirname "$1")"
	cat > "$1" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>$2</string>
$3
</dict>
</plist>
PLIST
}

# program <path>: something a job can run.
program() {
	mkdir -p "$(dirname "$1")"
	printf '#!/bin/sh\n' > "$1"
	chmod +x "$1"
}

A="$L/LaunchAgents"
APP="/Applications/Example.app/Contents"

program "$ROOT/bin/sh"
program "$ROOT$APP/MacOS/Example"
program "$ROOT$APP/MacOS/updater"
program "$ROOT$APP/MacOS/sync"
program "$ROOT$APP/Library/LoginItems/ExampleHelper.app/Contents/MacOS/ExampleHelper"
program "$ROOT/Applications/Notes Plus.app/Contents/MacOS/Notes Plus"
program "$ROOT/Library/Application Support/Vendor/telemetryd"
program "$ROOT/Library/PrivilegedHelperTools/com.example.helperd"
program "$HOME_DIR/bin/tunnel"

# Running, signed, at login and every hour.
job "$A/com.example.updater.plist" com.example.updater "	<key>Program</key>
	<string>$APP/MacOS/updater</string>
	<key>RunAtLoad</key>
	<true/>
	<key>StartInterval</key>
	<integer>3600</integer>
	<key>AssociatedBundleIdentifiers</key>
	<string>com.example.app</string>"
# Loaded, waiting.
job "$A/com.example.sync.plist" com.example.sync "	<key>ProgramArguments</key>
	<array>
		<string>$APP/MacOS/sync</string>
		<string>--quiet</string>
	</array>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>"
# Broken and still loaded: its application was removed.
job "$A/org.oldtool.helper.plist" org.oldtool.helper "	<key>Program</key>
	<string>/Applications/OldTool.app/Contents/MacOS/helper</string>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>"
# Broken, not loaded: the script it hands to the shell is gone.
job "$A/com.acme.backup.plist" com.acme.backup "	<key>ProgramArguments</key>
	<array>
		<string>/bin/sh</string>
		<string>/Users/sandbox/bin/backup.sh</string>
	</array>
	<key>StartCalendarInterval</key>
	<dict>
		<key>Hour</key>
		<integer>3</integer>
	</dict>"
# Disabled earlier with launchctl disable.
job "$A/com.vendor.telemetry.plist" com.vendor.telemetry "	<key>Program</key>
	<string>/Library/Application Support/Vendor/telemetryd</string>
	<key>RunAtLoad</key>
	<true/>"
# An unsigned script of the user's own, not loaded.
job "$A/net.homelab.tunnel.plist" net.homelab.tunnel "	<key>Program</key>
	<string>/Users/sandbox/bin/tunnel</string>
	<key>WatchPaths</key>
	<array>
		<string>/Users/sandbox/.tunnel</string>
	</array>"
# Not a property list at all.
echo "not a property list" > "$A/leftover.plist"
# A property list with nothing in it, as some updaters leave behind:
# launchd ignores it.
cat > "$A/org.updatetool.agent.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict/>
</plist>
PLIST

# An agent that lives inside its application, registered with macOS.
job "$ROOT$APP/Library/LaunchAgents/com.example.embedded.plist" com.example.embedded "	<key>BundleProgram</key>
	<string>Contents/MacOS/sync</string>"

# A copy of an agent that is installed for all users, under the same
# label: launchd keeps one service per label, and the one it has is
# the other file's. broom shows the clash and leaves the copy alone.
program "$ROOT/Library/Application Support/Example/cloud"
job "$A/copy of cloud agent.plist" com.example.cloud "	<key>Program</key>
	<string>/Library/Application Support/Example/cloud</string>"
job "$ROOT/Library/LaunchAgents/com.example.cloud.plist" com.example.cloud "	<key>Program</key>
	<string>/Library/Application Support/Example/cloud</string>
	<key>RunAtLoad</key>
	<true/>"
# A property list that has a second name somewhere else (a hard
# link): it may be another service's file, so it is not treated as
# the user's own.
program "$HOME_DIR/bin/mirror"
job "$A/net.homelab.mirror.plist" net.homelab.mirror "	<key>Program</key>
	<string>/Users/sandbox/bin/mirror</string>"
mkdir -p "$ROOT/opt/homelab"
ln "$A/net.homelab.mirror.plist" "$ROOT/opt/homelab/mirror.plist"
# A named pipe where a property list should be: listed, never read.
mkfifo "$A/zz-not-a-file.plist"
# A program signed with a certificate somebody made, named like Apple's.
program "$HOME_DIR/bin/lookalike"
job "$A/net.homelab.lookalike.plist" net.homelab.lookalike "	<key>Program</key>
	<string>/Users/sandbox/bin/lookalike</string>"

# System-wide: listed, never changed.
job "$ROOT/Library/LaunchAgents/com.example.menu.plist" com.example.menu "	<key>Program</key>
	<string>$APP/MacOS/Example</string>
	<key>RunAtLoad</key>
	<true/>"
job "$ROOT/Library/LaunchDaemons/com.example.helperd.plist" com.example.helperd "	<key>Program</key>
	<string>/Library/PrivilegedHelperTools/com.example.helperd</string>
	<key>MachServices</key>
	<dict>
		<key>com.example.helperd</key>
		<true/>
	</dict>"
job "$ROOT/Library/LaunchDaemons/org.oldtool.daemon.plist" org.oldtool.daemon "	<key>Program</key>
	<string>/Library/PrivilegedHelperTools/org.oldtool.daemon</string>
	<key>RunAtLoad</key>
	<true/>"

# macOS itself: counted, not listed.
for n in 1 2 3 4 5; do
	job "$ROOT/System/Library/LaunchAgents/com.apple.agent$n.plist" "com.apple.agent$n" ""
done
for n in 1 2 3; do
	job "$ROOT/System/Library/LaunchDaemons/com.apple.daemon$n.plist" "com.apple.daemon$n" ""
done

# The background items store, as System Settings reads it: a keyed
# archive of ItemRecord objects.
# record <type> <disposition> <identifier> <name> <developer> <team> <url> <container>
record() {
	cat <<RECORD
		<dict>
			<key>\$class</key><dict><key>CF\$UID</key><integer>1</integer></dict>
			<key>type</key><integer>$1</integer>
			<key>disposition</key><integer>$2</integer>
			<key>identifier</key><string>$3</string>
			<key>name</key><string>$4</string>
			<key>developerName</key><string>$5</string>
			<key>teamIdentifier</key><string>$6</string>
			<key>url</key><string>$7</string>
			<key>container</key><string>$8</string>
		</dict>
RECORD
}

USER_UUID="5A5A5A5A-0000-4000-8000-000000000501"
BTM="$ROOT/private/var/db/com.apple.backgroundtaskmanagement"
mkdir -p "$BTM"
{
	cat <<HEAD
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>\$archiver</key><string>NSKeyedArchiver</string>
	<key>\$version</key><integer>100000</integer>
	<key>\$objects</key>
	<array>
		<string>\$null</string>
		<dict><key>\$classname</key><string>ItemRecord</string></dict>
HEAD
	# An application that opens at login, and one switched off in System Settings.
	record 2 11 2.com.example.app Example "Example Inc" EXAMPLE123 "file:///Applications/Example.app/" '$null'
	record 2 9 2.com.notesplus.app "Notes Plus" "Notes Plus GmbH" NOTES45678 "file:///Applications/Notes%20Plus.app/" '$null'
	# One whose application is gone.
	record 2 11 2.org.oldtool.app OldTool '$null' '$null' "file:///Applications/OldTool.app/" '$null'
	# A helper and an agent inside an application.
	record 4 11 4.com.example.helper ExampleHelper "Example Inc" EXAMPLE123 "Contents/Library/LoginItems/ExampleHelper.app" 2.com.example.app
	record 8 11 8.com.example.embedded "Example Agent" "Example Inc" EXAMPLE123 "Contents/Library/LaunchAgents/com.example.embedded.plist" 2.com.example.app
	# What System Settings knows about property lists: one is switched off there.
	record 65544 9 8.com.example.menu Example "Example Inc" EXAMPLE123 "file:///Library/LaunchAgents/com.example.menu.plist" "Example Inc"
	record 65544 11 8.com.example.updater Example "Example Inc" EXAMPLE123 "file:///Users/sandbox/Library/LaunchAgents/com.example.updater.plist" "Example Inc"
	# A developer entry and an application that registered nothing: not startup items.
	record 32 2 "Example Inc" "Example Inc" "Example Inc" '$null' '$null' '$null'
	record 2 2 2.com.quiet.app Quiet '$null' '$null' "file:///Applications/Quiet.app/" '$null'
	cat <<TAIL
	</array>
	<key>\$top</key><dict><key>store</key><dict><key>CF\$UID</key><integer>0</integer></dict></dict>
</dict>
</plist>
TAIL
} > "$BTM/BackgroundItems-v18-$USER_UUID.btm"

# Where launchd says its services were loaded from, as on the Mac the
# sandbox stands for.
AGENTS="/Users/sandbox/Library/LaunchAgents"

cat > "$ROOT/launchd.json" <<JSON
{
  "user_uuid": "$USER_UUID",
  "gui": {
    "com.example.updater": {"pid": 4711, "path": "$AGENTS/com.example.updater.plist"},
    "com.example.editor.sync": {"pid": 4714, "path": "$AGENTS/com.example.editor.sync.plist"},
    "com.example.sync": {"last_exit": "0", "path": "$AGENTS/com.example.sync.plist"},
    "org.oldtool.helper": {"last_exit": "78", "path": "$AGENTS/org.oldtool.helper.plist"},
    "com.example.embedded": {"pid": 4712, "path": "$APP/Library/LaunchAgents/com.example.embedded.plist"},
    "com.example.cloud": {"pid": 4713, "path": "/Library/LaunchAgents/com.example.cloud.plist"}
  },
  "system": {
    "com.example.helperd": {"pid": 88, "path": "/Library/LaunchDaemons/com.example.helperd.plist"}
  },
  "disabled": ["com.vendor.telemetry"],
  "signatures": {
    "$APP/MacOS/updater": {"identifier": "com.example.updater", "team_id": "EXAMPLE123",
      "authority": "Developer ID Application: Example Inc (EXAMPLE123)"},
    "$APP/MacOS/sync": {"identifier": "com.example.sync", "team_id": "EXAMPLE123",
      "authority": "Developer ID Application: Example Inc (EXAMPLE123)"},
    "$APP/MacOS/Example": {"identifier": "com.example.app", "team_id": "EXAMPLE123",
      "authority": "Developer ID Application: Example Inc (EXAMPLE123)"},
    "/Library/Application Support/Vendor/telemetryd": {"identifier": "telemetryd", "adhoc": true},
    "/Library/PrivilegedHelperTools/com.example.helperd": {"identifier": "com.example.helperd",
      "team_id": "EXAMPLE123", "authority": "Developer ID Application: Example Inc (EXAMPLE123)"},
    "/bin/sh": {"identifier": "com.apple.sh", "authority": "Software Signing"},
    "/Users/sandbox/bin/lookalike": {"identifier": "updater", "authority": "Software Signing",
      "chain": ["Software Signing"]}
  }
}
JSON

# What the tools of macOS would print about a volume here: Foundation's
# capacities (total, available, available for important use: 1.8 GB
# purgeable) and the snapshots diskutil lists, on the data volume and
# on the system volume (/, the sealed system), what tmutil says Time
# Machine is doing (not backing up) and which disks it backs up to
# (none, as 'tmutil destinationinfo -X' says on a Mac without one). broom never asks the real
# machine about a volume from a sandbox, and removes a snapshot there
# from this list only: the removal log of the sandbox says which went.
cat > "$ROOT/volume.json" <<'JSON'
{
  "capacities": "494384795648 163000000000 164800000000",
  "snapshots": "<?xml version=\"1.0\" encoding=\"UTF-8\"?><plist version=\"1.0\"><dict><key>Snapshots</key><array><dict><key>Purgeable</key><true/><key>SnapshotName</key><string>com.apple.TimeMachine.2026-12-14-100512.local</string><key>SnapshotUUID</key><string>5B0F8C2E-1D2A-4C1B-9E55-0A1B2C3D4E01</string></dict><dict><key>Purgeable</key><true/><key>SnapshotName</key><string>com.apple.TimeMachine.2026-12-14-110508.local</string><key>SnapshotUUID</key><string>5B0F8C2E-1D2A-4C1B-9E55-0A1B2C3D4E02</string></dict><dict><key>Purgeable</key><false/><key>SnapshotName</key><string>com.example.backup.nightly</string><key>SnapshotUUID</key><string>5B0F8C2E-1D2A-4C1B-9E55-0A1B2C3D4E03</string></dict></array></dict></plist>",
  "system_snapshots": "<?xml version=\"1.0\" encoding=\"UTF-8\"?><plist version=\"1.0\"><dict><key>Snapshots</key><array><dict><key>Purgeable</key><false/><key>SnapshotName</key><string>com.apple.os.update-5EAEB3CC027918533FF72C50AB959F1FB19B7F17D4D1B9C09329E5C04E193F54</string><key>SnapshotUUID</key><string>5B0F8C2E-1D2A-4C1B-9E55-0A1B2C3D4E04</string></dict></array></dict></plist>",
  "backup_status": "<?xml version=\"1.0\" encoding=\"UTF-8\"?><plist version=\"1.0\"><dict><key>ClientID</key><string>com.apple.backupd</string><key>Percent</key><real>-1</real><key>Running</key><false/></dict></plist>",
  "destinations": "<?xml version=\"1.0\" encoding=\"UTF-8\"?><plist version=\"1.0\"><dict></dict></plist>"
}
JSON

# One application "runs": its data is marked, never selected silently.
cat > "$ROOT/processes.json" <<JSON
[{"pid": 4242, "path": "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "name": "Google Chrome", "bundle_id": "com.google.Chrome"}]
JSON

echo "sandbox ready: $ROOT"
echo "try: BROOM_SANDBOX=$ROOT broom"
