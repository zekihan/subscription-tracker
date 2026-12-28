# Build binaries with goreleaser first (make build/docker); the web UI is
# embedded in the binary, so the image needs nothing else.
FROM --platform=$BUILDPLATFORM busybox:1.38.0@sha256:850f8d5ddea5167d5818f023fbbf809d9dcffc9d3c844e597e26b27b401ab7d5 AS build
ARG TARGETOS
ARG TARGETARCH
COPY dist/subscription-tracker_${TARGETOS}_${TARGETARCH}/subscription-tracker /subscription-tracker

RUN mkdir -p /data/backups /tmp && chmod 755 /data /data/backups && chmod 1777 /tmp

FROM ghcr.io/zekihan/distroless:1.0.0-r1@sha256:af9aab3cd99d1f40bca0b21ec21fe4da082422a5bc148b152c35a45802c69a2a AS final
COPY --from=build --chown=25120:25120 /data /data
COPY --from=build --chmod=1777 /tmp /tmp
COPY --from=build /subscription-tracker /usr/local/bin/subscription-tracker
COPY LICENSE /usr/share/licenses/subscription-tracker/LICENSE
USER 25120:25120
EXPOSE 8080 9090
VOLUME ["/data"]
ENV DB_PATH=/data/subscription-tracker.db BACKUP_DIR=/data/backups LISTEN_ADDR=:8080
ENTRYPOINT ["subscription-tracker"]
LABEL org.opencontainers.image.documentation="https://github.com/zekihan/subscription-tracker#readme" \
      org.opencontainers.image.source="https://github.com/zekihan/subscription-tracker" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.title="subscription-tracker" \
      org.opencontainers.image.description="Personal subscription tracker"
