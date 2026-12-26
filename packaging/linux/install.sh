#!/bin/sh
# Installs or upgrades VNVR Server from the files of a GitHub release, for
# machines that do not use the APT repository or Docker.
#
#   sudo sh install.sh                    # the latest release
#   sudo sh install.sh vnvr-server.deb    # a package already downloaded
#
#   VERSION=0.6.1          that release instead of the latest
#   VNVR_DOWNLOAD=<url>    another place holding the release files
#
# The checksum is read from the same place as the package: it catches a broken
# download, not a tampered release.
set -eu

die() { echo "error: $*" >&2; exit 1; }

fetch() { # url file
	if command -v curl >/dev/null; then
		curl -fsSL -o "$2" "$1"
	elif command -v wget >/dev/null; then
		wget -q -O "$2" "$1"
	else
		die "install curl or wget first"
	fi
}

# Everything runs from main, so that a script cut short in a download does
# nothing.
main() {
	[ $# -le 1 ] || die "usage: sh install.sh [vnvr-server .deb file]"
	[ "$(uname -s)" = Linux ] || die "VNVR Server needs Linux"
	[ "$(id -u)" = 0 ] || die "run this as root (sudo sh install.sh)"
	command -v apt-get >/dev/null || die "this script is for Debian, Ubuntu and Armbian; elsewhere use Docker"
	arch=$(dpkg --print-architecture)
	case $arch in
	amd64 | arm64) ;;
	*) die "no package for $arch: VNVR Server needs a 64-bit Intel/AMD or ARM system" ;;
	esac
	libc=$(dpkg-query -W -f='${Version}' libc6)
	dpkg --compare-versions "$libc" ge 2.35 || die "this system is too old: use Debian 12, Ubuntu 22.04 or newer"

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	# apt reads the package as its own user.
	chmod 755 "$tmp"

	if [ $# -eq 1 ]; then
		[ -f "$1" ] || die "$1 is not a file"
		cp "$1" "$tmp/vnvr-server.deb"
		name=vnvr-server.deb
	else
		releases=https://github.com/vnvr-app/vnvr-desktop/releases
		if [ -n "${VERSION:-}" ]; then
			base=$releases/download/v$VERSION
		else
			base=$releases/latest/download
		fi
		base=${VNVR_DOWNLOAD:-$base}
		fetch "$base/SHA256SUMS-server.txt" "$tmp/sums" || die "no VNVR Server files at $base"
		name=$(awk -v end="_$arch.deb" '$2 ~ /^vnvr-server_/ && substr($2, length($2) - length(end) + 1) == end {print $2}' "$tmp/sums")
		case $name in
		'' | *[!A-Za-z0-9._+~-]*) die "no package for $arch at $base" ;;
		esac
		echo "== downloading $name"
		fetch "$base/$name" "$tmp/$name" || die "could not download $name"
		(cd "$tmp" && awk -v name="$name" '$2 == name' sums | sha256sum -c - >/dev/null) ||
			die "$name does not match its checksum; try again"
	fi
	chmod 644 "$tmp/$name"

	echo "== installing"
	apt-get update -qq
	DEBIAN_FRONTEND=noninteractive apt-get install -y "$tmp/$name"
}

main "$@"
