#!/bin/sh
# Gỡ sạch VNVR Relay khỏi máy chủ. Chỉ xóa những gì bản cài VNVR tạo ra;
# không đụng tới web, Redis hay dịch vụ khác.
#
#   sudo sh scripts/uninstall.sh --dry-run          # xem sẽ xóa gì, không xóa
#   sudo sh scripts/uninstall.sh                     # bản dùng chung (mặc định)
#   sudo sh scripts/uninstall.sh --dedicated         # bản máy chủ riêng
#
# Tùy chọn:
#   --env FILE        file .env của bản cài (mặc định .env.shared hoặc .env)
#   --delete-certs    xóa luôn chứng chỉ Let's Encrypt của RELAY_DOMAIN, TURN_DOMAIN
#   --purge-images    xóa luôn image tải về (coturn, redis, caddy) nếu không
#                     container nào khác dùng
#   --yes             không hỏi lại
#
# Những gì bị xóa:
#   - container, mạng, volume (gồm thống kê lưu lượng TURN) và image tự build
#   - quy tắc tường lửa VNVR-TURN, unit vnvr-turn-firewall, /usr/local/sbin/vnvr-turn-firewall
#   - hook gia hạn chứng chỉ vnvr-coturn.sh
#   - file nginx vnvr-relay.conf (kiểm tra nginx -t trước khi reload; lỗi thì trả lại)
#   - luật ufw đã mở cho TURN (nếu dùng ufw)

set -u

cd "$(dirname "$0")/.." || exit 1

MODE=shared
ENV_FILE=""
DRY=0
YES=0
DELETE_CERTS=0
PURGE_IMAGES=0
while [ $# -gt 0 ]; do
	case "$1" in
	--dedicated) MODE=dedicated ;;
	--shared) MODE=shared ;;
	--env) ENV_FILE=$2; shift ;;
	--dry-run) DRY=1 ;;
	--yes | -y) YES=1 ;;
	--delete-certs) DELETE_CERTS=1 ;;
	--purge-images) PURGE_IMAGES=1 ;;
	*) echo "Không hiểu tùy chọn: $1"; exit 2 ;;
	esac
	shift
done

if [ "$MODE" = shared ]; then
	COMPOSE=docker-compose.shared.yml
	PROJECT=vnvr-relay
	[ -n "$ENV_FILE" ] || ENV_FILE=.env.shared
else
	COMPOSE=docker-compose.yml
	PROJECT=$(basename "$PWD")
	[ -n "$ENV_FILE" ] || ENV_FILE=.env
fi

if [ "$DRY" = 0 ] && [ "$(id -u)" != 0 ]; then
	echo "Cần quyền root: sudo sh $0 $*"
	exit 1
fi

val() {
	[ -f "$ENV_FILE" ] || return 0
	v=$(grep -E "^$1=" "$ENV_FILE" | tail -n 1 | cut -d= -f2-)
	v=${v%\"}; v=${v#\"}; v=${v%\'}; v=${v#\'}
	printf '%s' "$v"
}
RELAY_DOMAIN=$(val RELAY_DOMAIN)
TURN_DOMAIN=$(val TURN_DOMAIN)

DONE=0
SKIPPED=0
FAILED=0

# run MÔ_TẢ LỆNH...: chạy (hoặc chỉ in với --dry-run)
run() {
	what=$1; shift
	if [ "$DRY" = 1 ]; then
		printf '  sẽ   %s\n        $ %s\n' "$what" "$*"
		return 0
	fi
	if "$@" >/dev/null 2>&1; then
		printf '  xong %s\n' "$what"
		DONE=$((DONE + 1))
	else
		printf '  LỖI  %s ($ %s)\n' "$what" "$*"
		FAILED=$((FAILED + 1))
	fi
}
skip() { printf '  bỏ   %s\n' "$*"; SKIPPED=$((SKIPPED + 1)); }

echo "Gỡ VNVR Relay ($MODE, dự án Docker \"$PROJECT\", file $COMPOSE, env $ENV_FILE)"
[ -f "$ENV_FILE" ] || echo "  (không thấy $ENV_FILE: bỏ qua phần cần tên miền)"
echo "Thống kê lưu lượng TURN trong volume sẽ mất."
[ "$DELETE_CERTS" = 1 ] && echo "Chứng chỉ của $RELAY_DOMAIN và $TURN_DOMAIN sẽ bị xóa."
if [ "$DRY" = 0 ] && [ "$YES" = 0 ]; then
	printf 'Tiếp tục? [y/N] '
	read -r ans
	case "$ans" in y | Y | yes | có) ;; *) echo "Đã hủy."; exit 1 ;; esac
fi

echo "== Docker"
if command -v docker >/dev/null 2>&1; then
	if [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT")" ] ||
		[ -n "$(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT")" ]; then
		if [ -f "$ENV_FILE" ]; then
			run "dừng và xóa container, mạng, volume của $PROJECT" \
				docker compose -p "$PROJECT" -f "$COMPOSE" --env-file "$ENV_FILE" down -v --remove-orphans
		else
			run "dừng và xóa container, mạng, volume của $PROJECT" \
				sh -c "docker ps -aq --filter label=com.docker.compose.project=$PROJECT | xargs -r docker rm -f;
					docker volume ls -q --filter label=com.docker.compose.project=$PROJECT | xargs -r docker volume rm;
					docker network ls -q --filter label=com.docker.compose.project=$PROJECT | xargs -r docker network rm"
		fi
	else
		skip "không còn container hay volume nào của $PROJECT"
	fi
	for img in vnvr-relay:local vnvr-coturn:local; do
		if docker image inspect "$img" >/dev/null 2>&1; then
			run "xóa image $img" docker rmi "$img"
		fi
	done
	if [ "$PURGE_IMAGES" = 1 ]; then
		for img in coturn/coturn:4 redis:7-alpine caddy:2; do
			if docker image inspect "$img" >/dev/null 2>&1; then
				if [ -n "$(docker ps -aq --filter "ancestor=$img")" ]; then
					skip "image $img còn container khác dùng"
				else
					run "xóa image $img" docker rmi "$img"
				fi
			fi
		done
	fi
else
	skip "không có docker"
fi

echo "== Tường lửa chặn TURN"
if command -v systemctl >/dev/null 2>&1 && [ -f /etc/systemd/system/vnvr-turn-firewall.service ]; then
	run "tắt unit vnvr-turn-firewall" systemctl disable --now vnvr-turn-firewall
	run "xóa unit vnvr-turn-firewall" rm -f /etc/systemd/system/vnvr-turn-firewall.service
	run "systemd daemon-reload" systemctl daemon-reload
else
	skip "không có unit vnvr-turn-firewall"
fi
for t in iptables ip6tables; do
	command -v "$t" >/dev/null 2>&1 || continue
	if $t -w -S VNVR-TURN >/dev/null 2>&1 || $t -w -C OUTPUT -m owner --uid-owner 10666 -j VNVR-TURN 2>/dev/null; then
		run "gỡ chuỗi $t VNVR-TURN" sh scripts/turn-firewall.sh remove
		break
	fi
done
if [ -f /usr/local/sbin/vnvr-turn-firewall ]; then
	run "xóa /usr/local/sbin/vnvr-turn-firewall" rm -f /usr/local/sbin/vnvr-turn-firewall
fi

echo "== Chứng chỉ"
if [ -f /etc/letsencrypt/renewal-hooks/deploy/vnvr-coturn.sh ]; then
	run "xóa hook gia hạn vnvr-coturn.sh" rm -f /etc/letsencrypt/renewal-hooks/deploy/vnvr-coturn.sh
else
	skip "không có hook vnvr-coturn.sh"
fi
if [ "$DELETE_CERTS" = 1 ]; then
	if command -v certbot >/dev/null 2>&1; then
		for d in $RELAY_DOMAIN $TURN_DOMAIN; do
			if [ -d "/etc/letsencrypt/live/$d" ]; then
				run "xóa chứng chỉ $d" certbot delete --non-interactive --cert-name "$d"
			fi
		done
	else
		skip "không có certbot"
	fi
else
	skip "giữ chứng chỉ (thêm --delete-certs để xóa)"
fi

echo "== nginx"
NGINX_FILES=""
for f in /etc/nginx/sites-enabled/vnvr-relay.conf /etc/nginx/sites-available/vnvr-relay.conf /etc/nginx/conf.d/vnvr-relay.conf; do
	if [ -e "$f" ] || [ -L "$f" ]; then NGINX_FILES="$NGINX_FILES $f"; fi
done
if [ -z "$NGINX_FILES" ]; then
	skip "không có file nginx vnvr-relay.conf"
elif [ "$DRY" = 1 ]; then
	for f in $NGINX_FILES; do run "xóa $f" rm -f "$f"; done
	run "kiểm tra và reload nginx" sh -c "nginx -t && systemctl reload nginx"
else
	backup=$(mktemp -d)
	for f in $NGINX_FILES; do
		mkdir -p "$backup$(dirname "$f")"
		cp -P "$f" "$backup$f"
		rm -f "$f"
	done
	if nginx -t >/dev/null 2>&1; then
		run "xóa$NGINX_FILES và reload nginx" sh -c "systemctl reload nginx || nginx -s reload"
		rm -rf "$backup"
	else
		cp -RP "$backup/etc/nginx/." /etc/nginx/
		rm -rf "$backup"
		printf '  LỖI  nginx -t lỗi sau khi xóa; đã trả lại file, nginx không đổi. Xem: nginx -t\n'
		FAILED=$((FAILED + 1))
	fi
fi

echo "== Cổng đã mở (ufw)"
if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q '^Status: active'; then
	for rule in 3478/udp 3478/tcp 5349/tcp 49152:49999/udp; do
		if ufw status 2>/dev/null | grep -qE "^${rule}[[:space:]]"; then
			run "đóng $rule" ufw --force delete allow "$rule"
		fi
	done
	if [ "$MODE" = dedicated ]; then
		skip "giữ 80/tcp, 443/tcp (có thể dịch vụ khác cần)"
	fi
else
	skip "không dùng ufw: tự đóng 3478/udp, 3478/tcp, 5349/tcp, 49152-49999/udp nếu đã mở ở chỗ khác"
fi

echo
if [ "$DRY" = 1 ]; then
	echo "Chạy thử: chưa xóa gì."
	exit 0
fi
echo "Xong: $DONE việc, bỏ qua $SKIPPED, lỗi $FAILED."
echo "Mã nguồn (thư mục này) và file $ENV_FILE vẫn giữ; xóa tay nếu không cần."
[ "$FAILED" = 0 ]
