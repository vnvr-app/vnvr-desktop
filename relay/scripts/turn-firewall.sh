#!/bin/sh
# Chặn coturn (docker-compose.shared.yml) dùng TURN để gửi gói tới dịch vụ UDP
# khác trên chính máy chủ.
#
# Vì sao cần: coturn tự miễn chặn IP của chính nó (để hai phía cùng đi qua TURN
# vẫn nối được), nên --denied-peer-ip không chặn được IP công khai của máy. Đã
# thử: client TURN gửi được gói tới một dịch vụ UDP nghe trên IP công khai, và
# gói hiện ra như đến từ chính máy chủ.
#
# Cách chặn: coturn chạy bằng uid 10666 (deploy/coturn/Dockerfile, --proc-user).
# Script thêm chuỗi VNVR-TURN vào OUTPUT: gói UDP của uid 10666 tới bất kỳ địa
# chỉ nào của máy này (addrtype LOCAL) bị bỏ, trừ dải cổng relay (TURN-TURN trên
# cùng máy). Chỉ khớp uid 10666: không chương trình nào khác bị ảnh hưởng.
#
#   sudo sh scripts/turn-firewall.sh add      # thêm (chạy lại nhiều lần không sao)
#   sudo sh scripts/turn-firewall.sh status
#   sudo sh scripts/turn-firewall.sh remove   # gỡ sạch
#
# Quy tắc iptables mất khi khởi động lại máy: cài deploy/vnvr-turn-firewall.service
# (README) để tự thêm lại lúc khởi động.

set -eu

TURN_UID=10666
MIN_PORT=49152
MAX_PORT=49999
CHAIN=VNVR-TURN

if [ "$(id -u)" != 0 ]; then
	echo "Cần quyền root: sudo sh $0 ${1:-status}"
	exit 1
fi

tools=""
command -v iptables >/dev/null 2>&1 && tools="iptables"
command -v ip6tables >/dev/null 2>&1 && tools="$tools ip6tables"
if [ -z "$tools" ]; then
	echo "Không có iptables trên máy này."
	exit 1
fi

add() {
	t=$1
	$t -w -N "$CHAIN" 2>/dev/null || true
	$t -w -F "$CHAIN"
	$t -w -A "$CHAIN" -p udp -m addrtype --dst-type LOCAL -m udp ! --dport "$MIN_PORT:$MAX_PORT" -j DROP
	if ! $t -w -C OUTPUT -m owner --uid-owner "$TURN_UID" -j "$CHAIN" 2>/dev/null; then
		$t -w -I OUTPUT 1 -m owner --uid-owner "$TURN_UID" -j "$CHAIN"
	fi
}

remove() {
	t=$1
	while $t -w -C OUTPUT -m owner --uid-owner "$TURN_UID" -j "$CHAIN" 2>/dev/null; do
		$t -w -D OUTPUT -m owner --uid-owner "$TURN_UID" -j "$CHAIN"
	done
	$t -w -F "$CHAIN" 2>/dev/null || true
	$t -w -X "$CHAIN" 2>/dev/null || true
}

status() {
	t=$1
	if $t -w -C OUTPUT -m owner --uid-owner "$TURN_UID" -j "$CHAIN" 2>/dev/null; then
		echo "$t: đã bật"
		$t -w -S "$CHAIN"
		return 0
	fi
	echo "$t: CHƯA bật"
	return 1
}

case "${1:-status}" in
add)
	for t in $tools; do add "$t"; done
	if command -v getent >/dev/null 2>&1 && getent passwd "$TURN_UID" >/dev/null; then
		echo "CHÚ Ý: máy đã có user uid $TURN_UID ($(getent passwd "$TURN_UID" | cut -d: -f1)); gói UDP của user đó tới chính máy cũng bị chặn."
	fi
	for t in $tools; do status "$t"; done
	;;
remove)
	for t in $tools; do remove "$t"; done
	echo "Đã gỡ."
	;;
status)
	rc=0
	for t in $tools; do status "$t" || rc=1; done
	exit "$rc"
	;;
*)
	echo "Dùng: sudo sh $0 add|status|remove"
	exit 2
	;;
esac
