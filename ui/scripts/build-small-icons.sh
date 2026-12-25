#!/usr/bin/env bash
# Regenerate the small app icons (16–50 px) from design/logo/vnvr-icon-small.svg.
# resvg (via `tauri icon`) renders at 16x, then scripts/icon-downsample.py applies an exact
# box filter in premultiplied space. This avoids the faint seam that direct small-size
# rendering leaves where the two wings of the V meet. Needs Python 3 with Pillow and numpy.
# Updates: 32x32.png, Square30x30Logo.png, Square44x44Logo.png, StoreLogo.png, and the
# 16/24/32/48 layers of icon.ico and the 16/32 layers of icon.icns.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
sizes=(16 24 30 32 44 48 50)
args=(); for p in "${sizes[@]}"; do args+=(-p $((p * 16))); done
pnpm tauri icon design/logo/vnvr-icon-small.svg -o "$tmp/hi" "${args[@]}" >/dev/null 2>&1
for p in "${sizes[@]}"; do
  python3 -I scripts/icon-downsample.py "$tmp/hi/$((p * 16))x$((p * 16)).png" "$p" "$tmp/${p}x${p}.png"
done
icons=src-tauri/icons
cp "$tmp/32x32.png" "$icons/32x32.png"
cp "$tmp/30x30.png" "$icons/Square30x30Logo.png"
cp "$tmp/44x44.png" "$icons/Square44x44Logo.png"
cp "$tmp/50x50.png" "$icons/StoreLogo.png"
python3 -I scripts/icon-containers.py "$tmp" "$icons"
