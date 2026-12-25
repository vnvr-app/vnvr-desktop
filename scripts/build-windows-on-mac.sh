#!/bin/sh
# Builds the Windows installer (NSIS, x64) on a Mac, without a Windows
# machine or GitHub-hosted runners. See docs/release.md.
#
#   XWIN_ACCEPT_LICENSE=1 scripts/build-windows-on-mac.sh [more "tauri build" options]
#
# Setting XWIN_ACCEPT_LICENSE says you accept Microsoft's licence for the
# Windows SDK and C runtime, which cargo-xwin downloads once:
# https://go.microsoft.com/fwlink/?LinkId=2086102
# The installer is not code-signed, and it cannot be run here: try it on a
# real Windows computer before publishing it.
# SKIP_SIDECARS=1: the core, AI and ffmpeg are already in ui/src-tauri/.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
triple=x86_64-pc-windows-msvc

if [ "${XWIN_ACCEPT_LICENSE:-}" != 1 ]; then
  echo "Set XWIN_ACCEPT_LICENSE=1 if you accept Microsoft's licence (see the top of this script)." >&2
  exit 1
fi

# Homebrew's LLVM is not on PATH by itself.
for f in llvm lld makensis nasm mingw-w64; do
  p=$(brew --prefix "$f" 2>/dev/null) && [ -d "$p/bin" ] && PATH="$p/bin:$PATH"
done
export PATH="$HOME/.cargo/bin:$HOME/.local/bin:$PATH"
missing=
for c in cargo-xwin clang-cl lld-link llvm-rc makensis nasm pkg-config x86_64-w64-mingw32-gcc; do
  command -v "$c" >/dev/null || missing="$missing $c"
done
if [ -n "$missing" ]; then
  echo "Missing:$missing" >&2
  echo "brew install llvm lld makensis nasm pkgconf mingw-w64; cargo install --locked cargo-xwin; rustup target add $triple" >&2
  exit 1
fi

# makensis runs out of memory on the installer's Unicode text without a UTF-8 locale.
export LC_ALL=en_US.UTF-8
export XWIN_ACCEPT_LICENSE XWIN_ARCH=x86_64

# Keep this Mac's folders, and with them the user's name, out of the program.
export RUSTFLAGS="${RUSTFLAGS:+$RUSTFLAGS }--remap-path-prefix=$root=/vnvr --remap-path-prefix=$HOME=/home"

if [ "${SKIP_SIDECARS:-}" != 1 ]; then
  [ -f "$root/core/third_party/bin/windows_amd64/ffmpeg.exe" ] ||
    go -C "$root/scripts/build-ffmpeg" run . -target windows_amd64
  go -C "$root/scripts/build-sidecars" run . -target windows_amd64 -release
fi

cd "$root/ui"
npx tauri build --runner cargo-xwin --target "$triple" --config src-tauri/tauri.bundle.conf.json --bundles nsis "$@"

cd "src-tauri/target/$triple/release/bundle/nsis"
ls -l "$PWD"/*-setup.exe
shasum -a 256 ./*-setup.exe
