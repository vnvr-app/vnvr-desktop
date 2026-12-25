#!/bin/sh
# Kiểm tra VNVR Relay SAU KHI CÀI, chạy trên chính máy chủ. Chỉ đọc.
#
#   sudo sh scripts/verify-install.sh .env.shared
#   sudo VNVR_INSECURE=1 sh scripts/verify-install.sh .env.shared   # chứng chỉ tự ký (chỉ khi thử)
#
# Kiểm tra: container chạy, coturn chạy bằng uid 10666 không capability, cổng
# nghe đúng chỗ (Relay và Redis chỉ trên 127.0.0.1), Relay trả lời /healthz
# (trực tiếp và qua nginx), Relay nhận được thống kê của coturn, tường lửa
# VNVR-TURN đã bật, log coturn không có lỗi.
# Kiểm tra từ bên ngoài (cổng có mở thật không): go run ./cmd/vnvr-turncheck.

set -u

cd "$(dirname "$0")/.." || exit 1

ENV_FILE=${1:-.env.shared}
ERRORS=0
WARNINGS=0
ok()   { printf '  ok    %s\n' "$*"; }
warn() { printf '  CHÚ Ý %s\n' "$*"; WARNINGS=$((WARNINGS + 1)); }
fail() { printf '  LỖI   %s\n' "$*"; ERRORS=$((ERRORS + 1)); }

if [ ! -f "$ENV_FILE" ]; then
	echo "Không thấy $ENV_FILE"
	exit 1
fi
val() {
	v=$(grep -E "^$1=" "$ENV_FILE" | tail -n 1 | cut -d= -f2-)
	v=${v%\"}; v=${v#\"}; v=${v%\'}; v=${v#\'}
	if [ -z "$v" ]; then v=${2:-}; fi
	printf '%s' "$v"
}
RELAY_DOMAIN=$(val RELAY_DOMAIN)
TURN_LISTEN_IP=$(val TURN_LISTEN_IP)
RELAY_PORT=$(val RELAY_PORT 8090)
STATS_PORT=$(val STATS_PORT 6390)

if grep -qE '^TURN_LISTEN_IP=' "$ENV_FILE"; then
	PROJECT=vnvr-relay
	SHARED=1
else
	PROJECT=$(basename "$PWD")
	SHARED=0
fi

if [ "$(id -u)" != 0 ]; then
	echo "Chạy bằng sudo để đọc được tiến trình và tường lửa: sudo sh $0 $ENV_FILE"
	exit 1
fi

echo "== Container (dự án $PROJECT)"
for svc in relay coturn stats; do
	c=$(docker ps -q --filter "label=com.docker.compose.project=$PROJECT" --filter "label=com.docker.compose.service=$svc")
	if [ -z "$c" ]; then
		fail "$svc không chạy"
		continue
	fi
	restarts=$(docker inspect -f '{{.RestartCount}}' "$c")
	if [ "$restarts" -gt 0 ]; then
		warn "$svc đang chạy nhưng đã khởi động lại $restarts lần (xem: docker logs $c)"
	else
		ok "$svc đang chạy"
	fi
done

COTURN=$(docker ps -q --filter "label=com.docker.compose.project=$PROJECT" --filter "label=com.docker.compose.service=coturn")
if [ -n "$COTURN" ]; then
	echo "== coturn"
	pid=$(docker inspect -f '{{.State.Pid}}' "$COTURN")
	uid=$(awk '/^Uid:/ {print $2}' "/proc/$pid/status" 2>/dev/null)
	capeff=$(awk '/^CapEff:/ {print $2}' "/proc/$pid/status" 2>/dev/null)
	if [ "$uid" = 10666 ]; then ok "chạy bằng uid 10666"; else fail "chạy bằng uid ${uid:-?}, cần 10666 (--proc-user)"; fi
	case "$capeff" in
	0000000000000000) ok "không còn capability nào" ;;
	*) fail "còn capability: $capeff" ;;
	esac
	errs=$(docker logs "$COTURN" 2>&1 | grep -c ' ERROR ' || true)
	if [ "$errs" = 0 ]; then
		ok "log coturn không có ERROR"
	else
		warn "log coturn có $errs dòng ERROR (xem: docker logs $COTURN 2>&1 | grep ERROR); 403 khi chặn IP nội bộ là bình thường"
	fi
fi

echo "== Cổng đang nghe"
listen() { ss -Hln --"$1" 2>/dev/null | awk '{print $4}'; }
for spec in tcp:3478 udp:3478 tcp:5349; do
	proto=${spec%%:*}; port=${spec#*:}
	addrs=$(listen "$proto" | grep -E ":$port\$" | sort -u | tr '\n' ' ')
	if [ -z "$addrs" ]; then
		fail "$proto $port không nghe"
	elif [ "$SHARED" = 1 ] && echo "$addrs" | grep -qvE "^($TURN_LISTEN_IP:$port ?)+\$"; then
		warn "$proto $port nghe trên: $addrs(mong đợi chỉ $TURN_LISTEN_IP)"
	else
		ok "$proto $port nghe trên $addrs"
	fi
done
for port in "$RELAY_PORT" "$STATS_PORT"; do
	addrs=$(listen tcp | grep -E ":$port\$" | sort -u | tr '\n' ' ')
	if [ -z "$addrs" ]; then
		[ "$SHARED" = 1 ] && fail "tcp $port không nghe"
	elif echo "$addrs" | grep -qvE '^(127\.0\.0\.1:[0-9]+ ?)+$'; then
		fail "tcp $port nghe ra ngoài 127.0.0.1: $addrs"
	else
		ok "tcp $port chỉ nghe trên 127.0.0.1"
	fi
done
if listen tcp | grep -qE ':5766$'; then
	fail "CLI quản trị coturn (5766) đang mở"
else
	ok "CLI quản trị coturn (5766) đóng"
fi

echo "== Relay"
if [ "$SHARED" = 1 ]; then
	h=$(curl -s --max-time 5 "http://127.0.0.1:$RELAY_PORT/healthz")
	if [ "$h" = ok ]; then ok "127.0.0.1:$RELAY_PORT/healthz trả ok"; else fail "127.0.0.1:$RELAY_PORT/healthz trả '${h}'"; fi
fi
if [ -n "$RELAY_DOMAIN" ]; then
	k=""
	[ "${VNVR_INSECURE:-}" = 1 ] && k="-k"
	h=$(curl -s $k --max-time 10 "https://$RELAY_DOMAIN/healthz")
	if [ "$h" = ok ]; then ok "https://$RELAY_DOMAIN/healthz trả ok"; else fail "https://$RELAY_DOMAIN/healthz trả '${h}' (nginx, chứng chỉ, DNS?)"; fi
fi
RELAY=$(docker ps -q --filter "label=com.docker.compose.project=$PROJECT" --filter "label=com.docker.compose.service=relay")
if [ -n "$RELAY" ]; then
	if docker logs "$RELAY" 2>&1 | grep -q 'TURN usage feed connected'; then
		ok "Relay nhận thống kê lưu lượng từ coturn"
	else
		fail "Relay chưa nối được Redis thống kê (xem: docker logs $RELAY)"
	fi
fi

echo "== Tường lửa VNVR-TURN"
if iptables -w -C OUTPUT -m owner --uid-owner 10666 -j VNVR-TURN 2>/dev/null; then
	ok "đã bật"
else
	fail "chưa bật: sudo sh scripts/turn-firewall.sh add"
fi
if command -v systemctl >/dev/null 2>&1; then
	if systemctl is-enabled vnvr-turn-firewall >/dev/null 2>&1; then
		ok "tự bật lại sau khởi động (vnvr-turn-firewall.service)"
	else
		warn "chưa cài vnvr-turn-firewall.service: khởi động lại máy sẽ mất quy tắc"
	fi
fi

echo
if [ "$ERRORS" -gt 0 ]; then
	echo "Có $ERRORS lỗi, $WARNINGS chú ý."
	exit 1
fi
echo "Không có lỗi ($WARNINGS chú ý). Kiểm tra từ bên ngoài: go run ./cmd/vnvr-turncheck -h"
