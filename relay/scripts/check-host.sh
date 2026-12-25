#!/bin/sh
# Kiểm tra máy chủ trước khi cài VNVR Relay bằng docker-compose.shared.yml.
# CHỈ ĐỌC: không sửa, không cài, không mở cổng gì trên máy.
#
#   sh scripts/check-host.sh .env.shared
#   sudo sh scripts/check-host.sh .env.shared   # để đọc được thư mục chứng chỉ
#
# Thoát mã 1 nếu có lỗi phải sửa trước khi cài.

set -u

ENV_FILE=${1:-.env.shared}
ERRORS=0
WARNINGS=0

ok()   { printf '  ok    %s\n' "$*"; }
warn() { printf '  CHÚ Ý %s\n' "$*"; WARNINGS=$((WARNINGS + 1)); }
fail() { printf '  LỖI   %s\n' "$*"; ERRORS=$((ERRORS + 1)); }

if [ ! -f "$ENV_FILE" ]; then
	echo "Không thấy $ENV_FILE. Tạo bằng: cp .env.shared.example .env.shared"
	exit 1
fi

# Đọc KEY=VALUE mà không chạy file (.env không phải script)
val() {
	v=$(grep -E "^$1=" "$ENV_FILE" | tail -n 1 | cut -d= -f2-)
	v=${v%\"}; v=${v#\"}; v=${v%\'}; v=${v#\'}
	if [ -z "$v" ]; then v=${2:-}; fi
	printf '%s' "$v"
}

RELAY_DOMAIN=$(val RELAY_DOMAIN)
TURN_DOMAIN=$(val TURN_DOMAIN)
PUBLIC_IP=$(val PUBLIC_IP)
TURN_LISTEN_IP=$(val TURN_LISTEN_IP)
TURN_SECRET=$(val TURN_SECRET)
RELAY_PORT=$(val RELAY_PORT 8090)
STATS_PORT=$(val STATS_PORT 6390)
CERT_ROOT=$(val CERT_ROOT /etc/letsencrypt)
TURN_TOTAL_QUOTA=$(val TURN_TOTAL_QUOTA 120)
TURN_MAX_BPS=$(val TURN_MAX_BPS 625000)
TURN_BPS_CAPACITY=$(val TURN_BPS_CAPACITY 75000000)

echo "== Cấu hình ($ENV_FILE)"
for k in RELAY_DOMAIN TURN_DOMAIN PUBLIC_IP TURN_LISTEN_IP TURN_SECRET; do
	eval "v=\$$k"
	case "$v" in
	'' | *example.com | 203.0.113.*) fail "$k chưa điền" ;;
	*)
		if [ "$k" = TURN_SECRET ]; then ok "$k đã điền"; else ok "$k = $v"; fi
		;;
	esac
done
if [ ${#TURN_SECRET} -lt 32 ]; then
	fail "TURN_SECRET quá ngắn (cần ≥ 32 ký tự): openssl rand -hex 32"
fi
case "$TURN_SECRET" in
*[!0-9A-Za-z]*) fail "TURN_SECRET chỉ nên gồm chữ và số (openssl rand -hex 32)" ;;
esac

echo "== Docker"
if command -v docker >/dev/null 2>&1; then
	ok "docker: $(docker --version 2>/dev/null)"
	if docker compose version >/dev/null 2>&1; then
		ok "docker compose: $(docker compose version --short 2>/dev/null)"
	else
		fail "thiếu Docker Compose v2 (docker compose)"
	fi
else
	fail "chưa cài Docker"
fi

# Container của chính Relay (nếu đã cài) được phép giữ cổng của nó
OURS=""
if command -v docker >/dev/null 2>&1; then
	OURS=$(docker ps -q --filter label=com.docker.compose.project=vnvr-relay 2>/dev/null)
fi

echo "== Cổng"
if ! command -v ss >/dev/null 2>&1; then
	warn "không có lệnh ss (iproute2): bỏ qua kiểm tra cổng"
else
	# $1 = tcp|udp, $2 = cổng hoặc khoảng a-b, $3 = mô tả, $4 = soft: chỉ chú ý
	port_free() {
		used=$(ss -Hln --"$1" 2>/dev/null | awk -v r="$2" '
			BEGIN { n = split(r, a, "-"); lo = a[1]; hi = (n > 1) ? a[2] : a[1] }
			{ p = $4; sub(/.*:/, "", p); if (p + 0 >= lo + 0 && p + 0 <= hi + 0) print $4 }' | sort -u | tr '\n' ' ')
		if [ -z "$used" ]; then
			ok "$1 $2 trống ($3)"
		elif [ "${4:-}" = soft ]; then
			warn "$1 $2 có cổng đang dùng: $used. Thường là cổng tạm của kết nối đi ra (Linux cấp cổng tạm 32768–60999); coturn tự bỏ qua cổng bận. Nếu là dịch vụ cố định, đổi cổng dịch vụ đó"
		elif [ -n "$OURS" ]; then
			warn "$1 $2 đang dùng: $used. Có thể là Relay đã cài (vnvr-relay đang chạy); nếu không, đổi cổng"
		else
			fail "$1 $2 đang bị dịch vụ khác dùng: $used ($3)"
		fi
	}
	port_free tcp 3478 "TURN"
	port_free udp 3478 "STUN/TURN"
	port_free tcp 5349 "TURN qua TLS"
	port_free udp 49152-49999 "dải relay TURN" soft
	port_free tcp "$RELAY_PORT" "Relay, chỉ 127.0.0.1; đổi RELAY_PORT nếu trùng"
	port_free tcp "$STATS_PORT" "Redis thống kê, chỉ 127.0.0.1; đổi STATS_PORT nếu trùng"
fi

echo "== Mạng"
if command -v ip >/dev/null 2>&1; then
	if ip -4 -o addr show 2>/dev/null | awk '{print $4}' | cut -d/ -f1 | grep -qx "$TURN_LISTEN_IP"; then
		ok "TURN_LISTEN_IP $TURN_LISTEN_IP có trên card mạng"
	else
		fail "TURN_LISTEN_IP $TURN_LISTEN_IP không có trên card mạng nào (xem: ip -4 addr)"
	fi
else
	warn "không có lệnh ip: bỏ qua kiểm tra TURN_LISTEN_IP"
fi
if [ "$PUBLIC_IP" != "$TURN_LISTEN_IP" ]; then
	warn "PUBLIC_IP khác TURN_LISTEN_IP: máy đứng sau NAT, cần nhà cung cấp chuyển đủ các cổng UDP/TCP ở trên về máy"
fi
for d in "$RELAY_DOMAIN" "$TURN_DOMAIN"; do
	if command -v getent >/dev/null 2>&1; then
		if getent ahostsv4 "$d" 2>/dev/null | awk '{print $1}' | grep -qx "$PUBLIC_IP"; then
			ok "$d trỏ về $PUBLIC_IP"
		else
			fail "$d chưa trỏ về $PUBLIC_IP (bản ghi A)"
		fi
	fi
done

echo "== Chứng chỉ"
for f in "$CERT_ROOT/live/$TURN_DOMAIN/fullchain.pem" "$CERT_ROOT/live/$TURN_DOMAIN/privkey.pem"; do
	if [ -e "$f" ]; then
		ok "$f"
	elif [ "$(id -u)" != 0 ]; then
		warn "không đọc được $f (chạy lại bằng sudo để kiểm tra)"
	else
		fail "thiếu $f: sudo certbot certonly --nginx -d $TURN_DOMAIN"
	fi
done
if [ "$(id -u)" = 0 ] && [ ! -e "$CERT_ROOT/archive/$TURN_DOMAIN" ]; then
	fail "thiếu $CERT_ROOT/archive/$TURN_DOMAIN (live/ trỏ vào đây)"
fi

echo "== Tường lửa chặn TURN gõ vào dịch vụ khác trên máy"
if command -v getent >/dev/null 2>&1 && getent passwd 10666 >/dev/null; then
	warn "máy đã có user uid 10666 ($(getent passwd 10666 | cut -d: -f1)): coturn dùng uid này; gói UDP của user đó tới chính máy sẽ bị chặn"
else
	ok "uid 10666 (coturn) chưa ai dùng"
fi
if [ "$(id -u)" != 0 ]; then
	warn "chạy bằng sudo để kiểm tra quy tắc VNVR-TURN"
elif ! command -v iptables >/dev/null 2>&1; then
	fail "không có iptables: không chặn được TURN gõ vào dịch vụ khác trên máy"
elif iptables -w -C OUTPUT -m owner --uid-owner 10666 -j VNVR-TURN 2>/dev/null; then
	ok "quy tắc VNVR-TURN đã bật"
else
	warn "chưa bật quy tắc VNVR-TURN: bật trước khi chạy Relay, sudo sh scripts/turn-firewall.sh add (và cài deploy/vnvr-turn-firewall.service)"
fi

echo "== Trần tài nguyên"
peak=$((TURN_TOTAL_QUOTA * TURN_MAX_BPS))
viewers=$((TURN_TOTAL_QUOTA / 6))
ok "TURN: $TURN_TOTAL_QUOTA allocation ≈ $viewers người xem cùng lúc, cao điểm ≈ $((viewers * TURN_MAX_BPS * 8 / 1000000)) Mbps"
if [ "$TURN_TOTAL_QUOTA" -lt 60 ]; then
	warn "TURN_TOTAL_QUOTA dưới 60: vài người đổi mạng Wi-Fi/4G là hết chỗ, người xem sau không kết nối được"
fi
if [ "$TURN_BPS_CAPACITY" = 0 ]; then
	warn "TURN_BPS_CAPACITY=0: không có trần tổng của coturn"
elif [ "$TURN_BPS_CAPACITY" -gt "$peak" ]; then
	warn "TURN_BPS_CAPACITY ($TURN_BPS_CAPACITY) lớn hơn TURN_TOTAL_QUOTA × TURN_MAX_BPS ($peak)"
elif [ "$TURN_BPS_CAPACITY" -lt "$peak" ]; then
	warn "TURN_BPS_CAPACITY ($TURN_BPS_CAPACITY) nhỏ hơn TURN_TOTAL_QUOTA × TURN_MAX_BPS ($peak): TURN hết chỗ trước khi đủ số allocation"
fi

echo "== TURN của Cloudflare (không bắt buộc)"
CF_ID=$(val CF_TURN_KEY_ID)
CF_SECRET=$(val CF_TURN_KEY_SECRET)
CF_ACCOUNT=$(val CF_ACCOUNT_ID)
CF_TOKEN=$(val CF_ANALYTICS_TOKEN)
CF_CAP=$(val CF_TURN_BYTES_PER_MONTH 0)
if [ -z "$CF_ID$CF_SECRET" ]; then
	ok "không dùng: video đi vòng qua coturn trên máy này"
elif [ -z "$CF_ID" ] || [ -z "$CF_SECRET" ]; then
	fail "CF_TURN_KEY_ID và CF_TURN_KEY_SECRET phải điền cả hai"
elif [ -z "$CF_ACCOUNT" ] && [ -z "$CF_TOKEN" ]; then
	if [ "$CF_CAP" = 0 ]; then
		warn "chưa điền CF_ACCOUNT_ID, CF_ANALYTICS_TOKEN: không đếm được lưu lượng, không có trần chi phí"
	else
		fail "CF_TURN_BYTES_PER_MONTH cần CF_ACCOUNT_ID và CF_ANALYTICS_TOKEN để đếm"
	fi
elif [ -z "$CF_ACCOUNT" ] || [ -z "$CF_TOKEN" ]; then
	fail "CF_ACCOUNT_ID và CF_ANALYTICS_TOKEN phải điền cả hai"
else
	ok "đã điền đủ, trần tháng $CF_CAP"
fi

echo "== Tường lửa (tự mở nếu chưa có; script không sửa gì)"
echo "  sudo ufw allow 3478/udp && sudo ufw allow 3478/tcp && sudo ufw allow 5349/tcp && sudo ufw allow 49152:49999/udp"
echo "  KHÔNG mở $RELAY_PORT hay $STATS_PORT: hai cổng này chỉ dành cho 127.0.0.1."

echo
if [ "$ERRORS" -gt 0 ]; then
	echo "Có $ERRORS lỗi, $WARNINGS chú ý. Sửa lỗi trước khi cài."
	exit 1
fi
echo "Không có lỗi ($WARNINGS chú ý). Cài: docker compose -f docker-compose.shared.yml --env-file $ENV_FILE up -d --build"
