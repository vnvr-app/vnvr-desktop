# coturn với một user riêng (uid/gid 10666) cho docker-compose.shared.yml.
# coturn khởi động bằng root để đọc chứng chỉ certbot rồi chuyển sang user này
# (--proc-user). Mọi gói relay khi đó mang uid 10666, nên tường lửa của máy
# (scripts/turn-firewall.sh) chặn được đúng gói coturn gửi về IP của chính máy
# chủ mà không đụng tới chương trình nào khác.
FROM coturn/coturn:4
USER root
RUN echo 'vnvr-turn:x:10666:' >> /etc/group \
 && useradd --uid 10666 --gid 10666 --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin vnvr-turn
