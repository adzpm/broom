#!/usr/bin/env sh
# Adds what the list of outdated applications reads to a fixture tree
# built by sandbox.sh (after sandbox-uninstall.sh, whose applications
# it uses): Homebrew's records and its cask data, Sparkle feeds named in
# Info.plist, and in updates.json the answers that stand in for the
# servers. A sandbox never goes online.
#
# Usage: sandbox-updates.sh <dir>     (sandbox.sh calls it)
set -eu

ROOT="${1:?usage: sandbox-updates.sh <dir>}"
HOME_DIR="$ROOT/Users/sandbox"
APPS="$ROOT/Applications"
BREW="$ROOT/opt/homebrew"

# Homebrew on Apple silicon with two casks, as Homebrew 7 keeps them: an
# installed caskfile, and in the receipt what uninstalling does. The
# uninstaller's sandbox may have made the same records already.
# cask <token> <version> <app> <uninstall_artifacts>
cask() {
	R="$BREW/Caskroom/$1"
	[ -d "$R" ] && return 0
	mkdir -p "$R/.metadata/$2/20261201120000.000/Casks" "$R/$2"
	echo '{}' > "$R/.metadata/$2/20261201120000.000/Casks/$1.json"
	printf '{"homebrew_version":"7.0.20","loaded_from_api":true,"uninstall_flight_blocks":false,"uninstall_artifacts":%s}\n' \
		"$4" > "$R/.metadata/INSTALL_RECEIPT.json"
	printf '{"default":{"appdir":"/Applications"},"env":{},"explicit":{}}\n' > "$R/.metadata/config.json"
	ln -s "/Applications/$3" "$R/$2/$3"
}
cask example-viewer 1.0 "Example Viewer.app" '[{"app":["Example Viewer.app"]},{"zap":[{"trash":"~/Library/Preferences/com.example.viewer.plist"}]}]'
cask zed 0.165 Zed.app '[{"uninstall":[{"quit":"dev.zed.Zed"}]},{"app":["Zed.app",{"target":"~/Applications/Zed.app"}]},{"binary":["/Applications/Zed.app/Contents/MacOS/cli",{"target":"zed"}]}]'

# Homebrew's cask data, in its public form, fetched three days before
# the clock of the captures. The cache is where brew.env says, out of
# the way of the junk cleanup's rule for Homebrew's cache.
mkdir -p "$BREW/etc/homebrew" "$BREW/var/cache/api"
echo 'HOMEBREW_CACHE=/opt/homebrew/var/cache' > "$BREW/etc/homebrew/brew.env"
cat > "$BREW/var/cache/api/cask.jws.json" <<'JSON'
{"payload":"[{\"token\":\"example-viewer\",\"version\":\"1.2\"},{\"token\":\"zed\",\"version\":\"0.170\",\"auto_updates\":true},{\"token\":\"sketchbook\",\"version\":\"2.5\"}]","signature":"sandbox"}
JSON
touch -t 202612111200 "$BREW/var/cache/api/cask.jws.json"

# set <Info.plist> <key> <string>: a key the application's Info.plist
# gains.
set_key() {
	plutil -replace "$2" -string "$3" "$1"
}

# Example Editor updates itself with Sparkle; Example Viewer is a cask
# that names a feed as well; Zed names a feed without HTTPS; Chrome has
# Google's updater.
set_key "$APPS/Example Editor.app/Contents/Info.plist" CFBundleVersion 4210
set_key "$APPS/Example Editor.app/Contents/Info.plist" SUFeedURL https://updates.example.com/editor/appcast.xml
set_key "$APPS/Example Viewer.app/Contents/Info.plist" CFBundleVersion 100
set_key "$APPS/Example Viewer.app/Contents/Info.plist" SUFeedURL https://downloads.example.com/viewer/appcast.xml
set_key "$HOME_DIR/Applications/Zed.app/Contents/Info.plist" SUFeedURL http://zed.example.dev/appcast.xml
set_key "$APPS/Google Chrome.app/Contents/Info.plist" KSProductID com.google.Chrome

# What the servers would answer. The newest release of the editor is not
# the first item, one needs a newer macOS, and one is on a beta channel.
mkdir -p "$ROOT/updates"
cat > "$ROOT/updates/editor-appcast.xml" <<'XML'
<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0" xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle">
  <channel>
    <title>Example Editor</title>
    <item>
      <title>4.2.1</title>
      <sparkle:version>4210</sparkle:version>
      <sparkle:shortVersionString>4.2.1</sparkle:shortVersionString>
      <enclosure url="https://updates.example.com/editor/4.2.1.zip" length="1" type="application/octet-stream"/>
    </item>
    <item>
      <title>5.0</title>
      <sparkle:version>5000</sparkle:version>
      <sparkle:shortVersionString>5.0</sparkle:shortVersionString>
      <sparkle:minimumSystemVersion>16.0</sparkle:minimumSystemVersion>
      <enclosure url="https://updates.example.com/editor/5.0.zip" length="1" type="application/octet-stream"/>
    </item>
    <item>
      <title>4.3.0</title>
      <sparkle:version>4300</sparkle:version>
      <sparkle:shortVersionString>4.3.0</sparkle:shortVersionString>
      <sparkle:releaseNotesLink>https://updates.example.com/editor/4.3.0.html</sparkle:releaseNotesLink>
      <enclosure url="https://updates.example.com/editor/4.3.0.zip" length="1" type="application/octet-stream"/>
    </item>
    <item>
      <title>4.4 beta 1</title>
      <sparkle:channel>beta</sparkle:channel>
      <sparkle:version>4401</sparkle:version>
      <sparkle:shortVersionString>4.4b1</sparkle:shortVersionString>
      <enclosure url="https://updates.example.com/editor/4.4b1.zip" length="1" type="application/octet-stream"/>
    </item>
  </channel>
</rss>
XML
cat > "$ROOT/updates/viewer-appcast.xml" <<'XML'
<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0" xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle">
  <channel>
    <item>
      <title>1.3</title>
      <enclosure url="https://downloads.example.com/viewer/1.3.dmg" sparkle:version="130" sparkle:shortVersionString="1.3" length="1" type="application/octet-stream"/>
    </item>
  </channel>
</rss>
XML
cat > "$ROOT/updates/notesplus-lookup.json" <<'JSON'
{"resultCount":1,"results":[{"kind":"mac-software","bundleId":"com.vendor.notesplus","version":"2.1","minimumOsVersion":"13.0","trackId":1234567890,"trackName":"Notes Plus"}]}
JSON
cat > "$ROOT/updates.json" <<'JSON'
{
  "machine": {"macos": "15.4", "arch": "arm64"},
  "country": "us",
  "answers": {
    "https://updates.example.com/editor/appcast.xml": {"file": "updates/editor-appcast.xml"},
    "https://downloads.example.com/viewer/appcast.xml": {"file": "updates/viewer-appcast.xml"},
    "https://itunes.apple.com/lookup?bundleId=com.vendor.notesplus&country=us&entity=macSoftware": {"file": "updates/notesplus-lookup.json"}
  }
}
JSON
