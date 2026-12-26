# VNVR Server image. The build context is the output of scripts/build-server.sh:
#   scripts/build-server.sh
#   docker buildx build --platform linux/amd64,linux/arm64 -f packaging/docker/Dockerfile dist/server
FROM debian:bookworm-slim
ARG TARGETARCH
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata curl \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 --user-group --home-dir /data --no-create-home vnvr \
 && install -d -o vnvr -g vnvr -m 0700 /data \
 && install -d -o vnvr -g vnvr -m 0750 /recordings
COPY linux_${TARGETARCH}/ /opt/vnvr/
USER vnvr
VOLUME ["/data", "/recordings"]
EXPOSE 8480
ENTRYPOINT ["/opt/vnvr/vnvr-core", "--data-dir", "/data", "--media-dir", "/recordings", "--go2rtc", "/opt/vnvr/go2rtc"]
CMD ["--web", ":8480"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD curl -fsk https://127.0.0.1:8480/health || exit 1
