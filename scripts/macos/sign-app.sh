#!/bin/zsh
# Signs a locally built VNVR.app with the Apple Development certificate, so
# the Keychain remembers "Always Allow" across builds (docs/release.md).
set -e
app="$1"; id=$(security find-identity -v -p codesigning | sed -n 's/.*\([0-9A-F]\{40\}\) "Apple Development: .*/\1/p' | head -1)
[ -n "$id" ] || { echo "no Apple Development certificate"; exit 1; }
keep=(--force --sign "$id" --preserve-metadata=entitlements,flags,runtime)
for f in "$app"/Contents/Frameworks/*.dylib; do codesign $keep "$f"; done
for n in ffmpeg go2rtc; do codesign $keep "$app/Contents/MacOS/$n"; done
codesign $keep --identifier app.vnvr.ai "$app/Contents/MacOS/vnvr-ai"
codesign $keep --identifier app.vnvr.core "$app/Contents/MacOS/vnvr-core"
codesign $keep "$app"
codesign --verify --deep --strict "$app"
