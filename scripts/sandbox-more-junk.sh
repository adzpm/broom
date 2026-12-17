#!/usr/bin/env sh
# Adds to a fixture tree built by sandbox.sh what the newer rules of the
# junk cleanup look for: Safari's history and cookies, iPhone software,
# a macOS installer, ~/.cache with a tagged cache, and local AI models
# (an Ollama folder, which broom only lists, a Hugging Face model, an LM
# Studio model). Kept apart from sandbox.sh, so that the captures of
# docs/screens stay as they are.
#
# Usage: sandbox-more-junk.sh <dir>     ('task sandbox' runs it)
set -eu

ROOT="${1:?usage: sandbox-more-junk.sh <dir>}"
HOME_DIR="$ROOT/Users/sandbox"
L="$HOME_DIR/Library"

# fill <path> <kilobytes>: a file of that size, with its directories.
fill() {
	mkdir -p "$(dirname "$1")"
	dd if=/dev/urandom of="$1" bs=1024 count="$2" 2>/dev/null
}

# Safari: the history with the files SQLite keeps next to it, the
# cookies, and the bookmarks, which no rule takes.
for f in History.db History.db-wal History.db-shm History.db-lock; do
	fill "$L/Safari/$f" 200
done
fill "$L/Safari/Bookmarks.plist" 8
fill "$L/Containers/com.apple.Safari/Data/Library/Cookies/Cookies.binarycookies" 40

# Installers and firmware.
fill "$L/iTunes/iPhone Software Updates/iPhone17,1_26.1_23B85_Restore.ipsw" 6000
fill "$ROOT/Applications/Install macOS Sequoia.app/Contents/SharedSupport/SharedSupport.dmg" 9000
fill "$ROOT/Applications/Install macOS Sequoia.app/Contents/MacOS/InstallAssistant" 40
cat > "$ROOT/Applications/Install macOS Sequoia.app/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.apple.InstallAssistant.macOSSequoia</string>
</dict></plist>
PLIST

# ~/.cache: a tool that tags its cache, one that does not, the hub's
# token, which is never listed.
fill "$HOME_DIR/.cache/uv/archive-v0/wheel.whl" 1800
printf 'Signature: 8a477f597d28d172789f06886806bc55\n# This file is a cache directory tag created by uv.\n' \
	> "$HOME_DIR/.cache/uv/CACHEDIR.TAG"
fill "$HOME_DIR/.cache/pre-commit/repo/hook.py" 300
fill "$HOME_DIR/.cache/huggingface/token" 1

# Ollama, listed only: llama3.2:latest and llama3.2:3b name the same
# weights and template, mymodel:latest the same weights and a system
# prompt of its own, in the tree of older releases; gemma3:latest in the
# tree of Ollama 0.40, a link to its manifest blob.
O="$HOME_DIR/.ollama/models"
hex() { printf '%064d' 0 | tr 0 "$1"; }
blob() { fill "$O/blobs/sha256-$(hex "$1")" "$2"; }
manifest() {
	path="$O/manifests/registry.ollama.ai/library/$1"
	mkdir -p "$(dirname "$path")"
	config=$2
	shift 2
	layers=""
	for l in "$@"; do
		layers="$layers${layers:+,}{\"mediaType\":\"application/vnd.ollama.image.model\",\"digest\":\"sha256:$(hex "$l")\",\"size\":1}"
	done
	printf '{"schemaVersion":2,"config":{"digest":"sha256:%s","size":1},"layers":[%s]}\n' "$(hex "$config")" "$layers" > "$path"
}
blob a 12000
blob b 4
blob c 1
blob d 1
blob e 1
blob f 2
manifest llama3.2/latest c a b
manifest llama3.2/3b d a b
manifest mymodel/latest e a f
mkdir -p "$O/manifests-v2/ollama.com/library/gemma3"
ln -s "../../../../blobs/sha256-$(hex c)" "$O/manifests-v2/ollama.com/library/gemma3/latest"

# The Hugging Face hub: one model, its snapshot a link to its blob.
M="$HOME_DIR/.cache/huggingface/hub/models--mlx-community--Llama-3.2-1B-Instruct-4bit"
fill "$M/blobs/9a1c0d" 3000
mkdir -p "$M/snapshots/main"
ln -s ../../blobs/9a1c0d "$M/snapshots/main/model.safetensors"

# LM Studio.
fill "$HOME_DIR/.lmstudio/models/lmstudio-community/Qwen3-4B-GGUF/Qwen3-4B-Q4_K_M.gguf" 5000
