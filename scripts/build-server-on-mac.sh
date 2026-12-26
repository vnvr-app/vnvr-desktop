#!/bin/sh
# Builds every VNVR Server package for Linux (.deb and tar.gz, amd64 and arm64)
# on a Mac, without GitHub-hosted runners.
#
#   scripts/build-server-on-mac.sh           # both architectures
#   scripts/build-server-on-mac.sh amd64     # one
#
# Needs Go, Node, pnpm and a running Docker daemon (for example `colima start`):
# only ffmpeg is compiled in a container, Ubuntu 22.04 so that it runs from
# Debian 12 on. The architecture that is not the daemon's is cross-compiled.
# ffmpeg is kept in core/third_party/bin/ until its pins or build script change.
#
# VERSION, VNVR_API_URL and VNVR_RELAY_URL: as for scripts/build-server.sh.
# The packages built here have not run on Linux yet: install one before
# publishing it.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
arches=${*:-amd64 arm64}
VERSION=${VERSION:-$(sed -n 's/^ *"version": *"\([^"]*\)".*/\1/p' "$root/ui/src-tauri/tauri.conf.json" | head -1)}
export VERSION

# What an ffmpeg was built from.
inputs=$(cd "$root" && cat core/third_party/ffmpeg.lock core/third_party/dav1d.lock scripts/build-ffmpeg/*.go | shasum -a 256 | cut -c1-64)
todo=
for arch in $arches; do
	case $arch in
	amd64 | arm64) ;;
	*) echo "unknown architecture $arch (amd64 or arm64)" >&2 && exit 1 ;;
	esac
	bin=$root/core/third_party/bin/linux_$arch
	if [ -f "$bin/ffmpeg" ] && [ "$(cat "$bin/ffmpeg.inputs" 2>/dev/null)" = "$inputs" ]; then
		echo "== ffmpeg linux/$arch: already built"
	else
		todo="$todo $arch"
	fi
done

if [ -n "$todo" ]; then
	docker info >/dev/null 2>&1 || { echo "Docker is not running (for example: colima start)" >&2 && exit 1; }
	host=$(docker version --format '{{.Server.Arch}}')
	image=ubuntu:22.04
	if ! docker image inspect "$image" >/dev/null 2>&1 && ! docker pull -q "$image"; then
		# A credential helper that is configured but not installed stops even
		# a public pull: try again without the user's configuration.
		endpoint=$(docker context inspect --format '{{.Endpoints.docker.Host}}')
		empty=$(mktemp -d)
		DOCKER_CONFIG=$empty DOCKER_HOST=$endpoint docker pull -q "$image"
		rm -rf "$empty"
	fi

	tools="gcc libc6-dev make nasm pkg-config python3 meson ninja-build xz-utils ca-certificates"
	for arch in $todo; do
		[ "$arch" = "$host" ] && continue
		case $arch in
		amd64) tools="$tools gcc-x86-64-linux-gnu libc6-dev-amd64-cross" ;;
		arm64) tools="$tools gcc-aarch64-linux-gnu libc6-dev-arm64-cross" ;;
		esac
	done

	work=$(mktemp -d)
	box=vnvr-ffmpeg-$$
	trap 'docker rm -f "$box" >/dev/null 2>&1; rm -rf "$work"' EXIT
	trap 'exit 130' INT TERM
	(cd "$root/scripts/build-ffmpeg" && CGO_ENABLED=0 GOOS=linux GOARCH="$host" go build -o "$work/build-ffmpeg" .)
	docker run -d --name "$box" "$image" sleep 86400 >/dev/null
	docker exec "$box" mkdir -p /r/core/third_party
	docker cp "$work/build-ffmpeg" "$box:/r/build-ffmpeg"
	docker cp "$root/core/third_party/ffmpeg.lock" "$box:/r/core/third_party/"
	docker cp "$root/core/third_party/dav1d.lock" "$box:/r/core/third_party/"
	echo "== compilers"
	docker exec "$box" sh -c "apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends $tools >/tmp/apt.log 2>&1 || { tail -20 /tmp/apt.log; exit 1; }"
	for arch in $todo; do
		echo "== ffmpeg linux/$arch (a few minutes)"
		docker exec "$box" sh -c "/r/build-ffmpeg -root /r -target linux_$arch >/tmp/ffmpeg.log 2>&1 || { tail -30 /tmp/ffmpeg.log; exit 1; }"
		bin=$root/core/third_party/bin/linux_$arch
		mkdir -p "$bin"
		for f in ffmpeg ffmpeg.sha256 ffmpeg-LICENSE.txt ffmpeg-configure.txt; do
			docker cp "$box:/r/core/third_party/bin/linux_$arch/$f" "$bin/$f"
		done
		echo "$inputs" >"$bin/ffmpeg.inputs"
	done
fi

# The packager reads dist/server only.
unset OUT
# shellcheck disable=SC2086
REQUIRE_FFMPEG=1 "$root/scripts/build-server.sh" $arches
go -C "$root/scripts/package-server" run . -version "$VERSION" -arch "$(echo "$arches" | tr ' ' ',')"
echo "packages in $root/dist/server/packages"
