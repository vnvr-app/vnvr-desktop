#!/bin/sh
# Builds the VNVR Server for Linux: vnvr-core with the web interface inside,
# vnvr-ai, go2rtc, ffmpeg and the licence notices, one folder per architecture.
#
# ffmpeg is the LGPL build of scripts/build-ffmpeg (-target linux_<arch>, on
# Linux). Without it the server is built without it and says so;
# REQUIRE_FFMPEG=1 (release builds) stops instead. ONNX Runtime and the models
# are downloaded by the server when AI is first turned on.
#
#   scripts/build-server.sh                  # amd64 and arm64 into dist/server
#   scripts/build-server.sh amd64            # one architecture
#
# VERSION overrides the version (default: ui/src-tauri/tauri.conf.json).
# VNVR_API_URL and VNVR_RELAY_URL are set only for official builds: without
# them the server never talks to VNVR.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
arches=${*:-amd64 arm64}
version=${VERSION:-$(sed -n 's/^ *"version": *"\([^"]*\)".*/\1/p' "$root/ui/src-tauri/tauri.conf.json" | head -1)}
out=${OUT:-$root/dist/server}

echo "== web interface"
(cd "$root/ui" && pnpm install --frozen-lockfile && pnpm exec vite build)
rm -rf "$root/core/internal/web/dist"
cp -R "$root/ui/dist" "$root/core/internal/web/dist"

pkg=github.com/vnvr-app/vnvr-desktop/core/internal
ldflags="-s -w -X main.version=$version"
[ -z "${VNVR_API_URL:-}" ] || ldflags="$ldflags -X $pkg/cloud.APIURL=$VNVR_API_URL"
[ -z "${VNVR_RELAY_URL:-}" ] || ldflags="$ldflags -X $pkg/hub.DefaultCloudRelay=$VNVR_RELAY_URL"

for arch in $arches; do
	echo "== linux/$arch $version"
	dir=$out/linux_$arch
	rm -rf "$dir"
	mkdir -p "$dir/licenses"
	(cd "$root/core" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -tags webui -ldflags "$ldflags" -o "$dir/vnvr-core" ./cmd/vnvr-core)
	(cd "$root/core" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$dir/vnvr-ai" ./cmd/vnvr-ai)
	bin=$root/core/third_party/bin/linux_$arch
	if [ -f "$bin/ffmpeg" ]; then
		cp "$bin/ffmpeg" "$dir/ffmpeg"
		chmod +x "$dir/ffmpeg"
		cp "$bin/ffmpeg-LICENSE.txt" "$bin/ffmpeg-configure.txt" "$dir/licenses/"
	elif [ "${REQUIRE_FFMPEG:-}" = 1 ]; then
		echo "no ffmpeg for linux_$arch: scripts/build-ffmpeg -target linux_$arch" >&2
		exit 1
	else
		echo "warning: linux_$arch is built without ffmpeg (no AI video, no stills from RTSP cameras)"
	fi
	go -C "$root/scripts/fetch-go2rtc" run . -target "linux_$arch"
	cp "$root/core/third_party/bin/linux_$arch/go2rtc" "$dir/go2rtc"
	cp "$root/LICENSE" "$root/NOTICE" "$root/THIRD_PARTY_NOTICES.md" "$dir/licenses/"
done
echo "built in $out"
