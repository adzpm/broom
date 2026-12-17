#!/usr/bin/env sh
# Adds a simulated Docker and a simulated Xcode with its simulators to
# a fixture tree built by sandbox.sh: something to try the Docker and
# simulator rules of the junk cleanup on. Nothing real is asked: in a
# sandbox broom talks to a stand-in daemon that reads docker.json, reads
# the simulators from the files below as it does on a Mac, and runs a
# stand-in simctl after a confirmation; both keep what was removed in
# the sandbox's removal log.
#
# Usage: sandbox-containers.sh <dir>     ('task sandbox' runs it; the
# captures of docs/screens run it only for the screens that show it)
set -eu

ROOT="${1:?usage: sandbox-containers.sh <dir>}"
HOME_DIR="$ROOT/Users/sandbox"
DEVICES="$HOME_DIR/Library/Developer/CoreSimulator/Devices"

# fill <path> <kilobytes>: a file of that size, with its directories,
# written in one piece: APFS then sets aside no more than the file
# needs, so that its size on disk is the same on every Mac and under any
# load (the captures of docs/screens show it).
fill() {
	mkdir -p "$(dirname "$1")"
	dd if=/dev/urandom of="$1" bs="$2k" count=1 2>/dev/null
}

# What the Docker daemon keeps: an image a running container uses (not
# junk), an image of two tags and one of one that nothing uses, a
# dangling image, a stopped container and its image, two volumes, and
# records of the build cache: layers of two builds, each on top of the
# one before, two cache mounts, one an image shares and one a build
# uses.
cat > "$ROOT/docker.json" <<'JSON'
{
  "images": [
    {"id": "sha256:1111111111111111111111111111111111111111111111111111111111111111",
     "tags": ["postgres:16"], "size": 438000000, "created": "2026-09-01T10:00:00Z"},
    {"id": "sha256:2222222222222222222222222222222222222222222222222222222222222222",
     "tags": ["node:20-alpine"], "size": 140000000, "created": "2026-11-02T10:00:00Z"},
    {"id": "sha256:3333333333333333333333333333333333333333333333333333333333333333",
     "tags": ["myapp:1.2", "myapp:old"], "size": 512000000, "created": "2026-10-01T10:00:00Z"},
    {"id": "sha256:4444444444444444444444444444444444444444444444444444444444444444",
     "size": 301000000, "created": "2026-12-01T10:00:00Z", "dangling": true},
    {"id": "sha256:6666666666666666666666666666666666666666666666666666666666666666",
     "tags": ["myapp:1.3"], "size": 515000000, "created": "2026-12-10T10:00:00Z"}
  ],
  "containers": [
    {"id": "aa11aa11aa11", "name": "db", "image": "sha256:1111111111111111111111111111111111111111111111111111111111111111",
     "state": "running", "size": 1200000},
    {"id": "bb22bb22bb22", "name": "test-run", "image": "sha256:6666666666666666666666666666666666666666666666666666666666666666",
     "state": "exited", "size": 24000000}
  ],
  "volumes": [
    {"name": "pgdata", "size": 1100000000, "links": 1},
    {"name": "old-cache", "size": 250000000, "links": 0}
  ],
  "build_cache": [
    {"id": "k3x9q2m7v1c8p4w6z0r5t2y8n", "type": "regular", "size": 2100000000,
     "description": "[2/4] RUN npm ci"},
    {"id": "b7f2h9d4s1l6j8g3a5e0u2o4i", "type": "regular", "size": 180000000,
     "description": "[3/4] COPY . .", "parents": ["k3x9q2m7v1c8p4w6z0r5t2y8n"]},
    {"id": "m4n8b2v6c0x3z7l1k5j9h2g6f", "type": "exec.cachemount", "size": 640000000,
     "description": "mount / from exec /bin/sh -c npm ci"},
    {"id": "q1w5e9r3t7y2u6i0o4p8a3s7d", "type": "regular", "size": 300000000, "shared": true,
     "description": "[1/4] FROM docker.io/library/node:20-alpine"},
    {"id": "z2x6c0v4b8n3m7l1k5j9h4g8f", "type": "regular", "size": 10000000, "in_use": true,
     "description": "[4/4] RUN npm run build"},
    {"id": "t5r9e3w7q1y6u0i4o8p2a5s9d", "type": "regular", "size": 96000000,
     "description": "[2/3] RUN go mod download"},
    {"id": "g8h2j6k0l4z9x3c7v1b5n8m2q", "type": "regular", "size": 41000000,
     "description": "[3/3] RUN go build ./...", "parents": ["t5r9e3w7q1y6u0i4o8p2a5s9d"]},
    {"id": "w3e7r1t5y9u2i6o0p4a8s3d7f", "type": "exec.cachemount", "size": 220000000,
     "description": "mount /root/.cache/go-build from exec /bin/sh -c go build ./..."}
  ]
}
JSON

PHONE=9B4E6D12-7A3C-4F05-8E91-2C5A7B0D3E64
TABLET=E1A57C3B-9D24-4E6F-B813-0F7C2A5D9B46
OLD=3E7A1C90-52B4-4D1F-9A0C-6B2D8E4F1A07
IOS18=com.apple.CoreSimulator.SimRuntime.iOS-18-4
IOS17=com.apple.CoreSimulator.SimRuntime.iOS-17-5
IOS16=com.apple.CoreSimulator.SimRuntime.iOS-16-4

# device <udid> <kilobytes> <name> <runtime> <more plist>: the folder of
# a simulator device, with its device.plist as CoreSimulator writes it
# (state 1 is shut down, 3 booted).
device() {
	fill "$DEVICES/$1/data/Containers/Data/Application/blob" "$2"
	cat > "$DEVICES/$1/device.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>UDID</key><string>$1</string>
<key>deviceType</key><string>com.apple.CoreSimulator.SimDeviceType.iPhone-16-Pro</string>
<key>isDeleted</key><false/>
<key>name</key><string>$3</string>
<key>runtime</key><string>$4</string>
$5
</dict></plist>
PLIST
}

# A shut down phone, a booted tablet, and a phone whose runtime is gone.
device "$PHONE" 3400 "iPhone 16 Pro" "$IOS18" \
	'<key>state</key><integer>1</integer><key>lastBootedAt</key><date>2026-12-10T09:00:00Z</date>'
device "$TABLET" 2100 "iPad Air" "$IOS18" '<key>state</key><integer>3</integer>'
device "$OLD" 900 "iPhone 14" "$IOS16" \
	'<key>state</key><integer>1</integer><key>lastUsedAt</key><date>2025-03-02T09:00:00Z</date>'
printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict/></plist>\n' > "$DEVICES/device_set.plist"

# Two runtimes, disk images in /Library as Xcode installs them: one the
# devices use, one no device uses. broom reads which there are from
# images.plist and the size of each from its file, as on a Mac, where
# one is gigabytes.
CORESIM="$ROOT/Library/Developer/CoreSimulator"
fill "$CORESIM/Cryptex/Images/22E238.dmg" 512
fill "$CORESIM/Cryptex/Images/21F79.dmg" 384
mkdir -p "$CORESIM/Images"
image() {
	printf '<dict><key>uuid</key><string>%s</string>' "$1"
	printf '<key>path</key><dict><key>relative</key><string>file:///Library/Developer/CoreSimulator/Cryptex/Images/%s.dmg</string></dict>' "$3"
	printf '<key>runtimeInfo</key><dict><key>bundleIdentifier</key><string>%s</string><key>build</key><string>%s</string></dict></dict>\n' "$2" "$3"
}
{
	printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>images</key><array>\n'
	image 4D8B2E6F-1C7A-4935-A0B4-5E9F3C1D7A82 "$IOS18" 22E238
	image 6F3D9B85-2E71-4A0C-B547-1A8E6C4D2F39 "$IOS17" 21F79
	printf '</array></dict></plist>\n'
} > "$CORESIM/Images/images.plist"

# Xcode is installed and its first launch is done.
echo '{}' > "$ROOT/simctl.json"
