#!/bin/sh
# Creates a Debian 12 LXC container on a Proxmox host and installs VNVR Server
# in it. Run on the Proxmox host as root:
#
#   sh create-lxc.sh vnvr-server_<version>_amd64.deb
#
# The argument is the package as a file or an https address. Settings:
#   CTID=120 NAME=vnvr CORES=2 MEMORY=2048 DISK=32 BRIDGE=vmbr0
#   IP=dhcp (or 192.168.1.50/24 with GATEWAY=192.168.1.1)
#   STORAGE=local-lvm TEMPLATE_STORAGE=local
#   RECORDINGS=/mnt/disk/vnvr   a folder of the host that receives recordings
set -eu

die() { echo "error: $*" >&2; exit 1; }

[ $# -eq 1 ] || die "usage: sh create-lxc.sh <vnvr-server .deb file or https address>"
package=$1
[ "$(id -u)" = 0 ] || die "run this as root on the Proxmox host"
command -v pct >/dev/null || die "pct not found: this is not a Proxmox host"

NAME=${NAME:-vnvr}
CORES=${CORES:-2}
MEMORY=${MEMORY:-2048}
DISK=${DISK:-32}
BRIDGE=${BRIDGE:-vmbr0}
IP=${IP:-dhcp}
STORAGE=${STORAGE:-local-lvm}
TEMPLATE_STORAGE=${TEMPLATE_STORAGE:-local}
CTID=${CTID:-$(pvesh get /cluster/nextid)}
RECORDINGS=${RECORDINGS:-}
if pct status "$CTID" >/dev/null 2>&1; then die "container $CTID exists already"; fi
[ -z "$RECORDINGS" ] || [ -d "$RECORDINGS" ] || die "$RECORDINGS is not a folder"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
case $package in
https://*)
	echo "== downloading the package"
	wget -q -O "$tmp/vnvr-server.deb" "$package"
	package=$tmp/vnvr-server.deb
	;;
*) [ -f "$package" ] || die "$package is not a file" ;;
esac

echo "== Debian template"
pveam update >/dev/null
template=$(pveam available --section system | awk '$2 ~ /^debian-12-standard/ {print $2}' | sort -V | tail -1)
[ -n "$template" ] || die "no Debian 12 template offered"
pveam list "$TEMPLATE_STORAGE" | grep -q "$template" || pveam download "$TEMPLATE_STORAGE" "$template"

net="name=eth0,bridge=$BRIDGE,ip=$IP"
[ -z "${GATEWAY:-}" ] || net="$net,gw=$GATEWAY"

echo "== container $CTID"
pct create "$CTID" "$TEMPLATE_STORAGE:vztmpl/$template" \
	--hostname "$NAME" --cores "$CORES" --memory "$MEMORY" --swap 512 \
	--rootfs "$STORAGE:$DISK" --net0 "$net" \
	--unprivileged 1 --features nesting=1 --onboot 1 --timezone host
[ -z "$RECORDINGS" ] || pct set "$CTID" --mp0 "$RECORDINGS,mp=/srv/vnvr"
pct start "$CTID"

echo "== waiting for the network"
n=0
until pct exec "$CTID" -- getent hosts deb.debian.org >/dev/null 2>&1; do
	n=$((n + 1))
	[ $n -lt 60 ] || die "the container has no network; check BRIDGE, IP and GATEWAY, then: pct destroy $CTID"
	sleep 2
done

echo "== installing VNVR Server"
pct push "$CTID" "$package" /root/vnvr-server.deb
pct exec "$CTID" -- sh -c 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq /root/vnvr-server.deb'
pct exec "$CTID" -- rm /root/vnvr-server.deb

if [ -n "$RECORDINGS" ]; then
	# In an unprivileged container user N is user 100000+N on the host.
	uid=$(pct exec "$CTID" -- id -u vnvr)
	gid=$(pct exec "$CTID" -- id -g vnvr)
	chown "$((100000 + uid)):$((100000 + gid))" "$RECORDINGS"
	pct exec "$CTID" -- systemctl restart vnvr
fi

n=0
until code=$(pct exec "$CTID" -- cat /var/lib/vnvr/web/setup-code 2>/dev/null); do
	n=$((n + 1))
	[ $n -lt 30 ] || die "VNVR did not start; see: pct exec $CTID -- journalctl -u vnvr"
	sleep 1
done
address=$(pct exec "$CTID" -- hostname -I | awk '{print $1}')
echo
echo "VNVR Server:  https://$address:8480"
echo "Setup code:   $code"
echo "The browser warns about the certificate the first time: the server signs its own."
