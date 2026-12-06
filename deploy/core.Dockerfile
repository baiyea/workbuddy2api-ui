FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
RUN apk add --no-cache git python3
WORKDIR /source
COPY upstream.lock ./
COPY upstream ./upstream
COPY extensions ./extensions
COPY patches ./patches
COPY scripts/overlay.py scripts/daily_deps.py ./scripts/
RUN python3 scripts/overlay.py prepare --output /build/core \
    && python3 scripts/daily_deps.py /build/core
WORKDIR /build/core
RUN go mod download
ARG TARGETOS
ARG TARGETARCH
RUN set -eu; \
    commit="$(python3 -c 'import json; print(json.load(open("/source/upstream.lock"))["commit"])')"; \
    identity="$(python3 /source/scripts/overlay.py identity)"; \
    go -C third_party/relaykit test ./...; \
    go -C third_party/relaykit vet ./...; \
    go test ./...; \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.upstreamCommit=$commit -X main.patchIdentity=$identity" -o /out/wb2api ./cmd/server; \
    for command in signin login credit trial activity; do CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o "/out/$command" "./cmd/$command"; done

FROM alpine:3.20
RUN test "$(apk --print-arch)" = x86_64 \
    && apk add --no-cache bash ca-certificates python3 su-exec tzdata wget \
    && adduser -D -u 10001 app \
    && mkdir -p /app/auths /app/data /app/scripts /run/wb2a \
    && chown -R app:app /app /run/wb2a
WORKDIR /app
ENV WB2A_CORE=true WB2A_LISTEN=:7863 WB2A_AUTH_DIR=/app/auths WB2A_STATE_FILE=/app/data/state.json
COPY deploy/default-config.json /app/config.json
COPY --chmod=755 deploy/core-entrypoint.sh /usr/local/bin/wb2api-entrypoint.sh
COPY LICENSE /app/LICENSE
COPY --from=build /build/core/third_party/relaykit/LICENSE /build/core/third_party/relaykit/NOTICE /build/core/third_party/relaykit/THIRD-PARTY-LICENSES.md /build/core/third_party/relaykit/SOURCE.json /app/licenses/relaykit/
COPY --from=build /out/wb2api /app/wb2api
COPY --from=build /out/signin /app/signin_bin
COPY --from=build /out/login /app/login
COPY --from=build /out/credit /app/credit
COPY --from=build /out/trial /app/trial_bin
COPY --from=build /out/activity /app/activity_bin
COPY --from=build /build/core/checkin.sh /build/core/login.sh /build/core/signin.sh /build/core/credit.sh /build/core/trial.sh /app/
COPY --from=build /build/core/scripts/daily.py /build/core/scripts/daily_http.py /build/core/scripts/global_region.py /app/scripts/
COPY --from=build /build/core/third_party/workbuddy_daily/ /app/third_party/workbuddy_daily/
RUN python3 -I -S -B -c 'import sys; sys.path[:0]=["third_party/workbuddy_daily/deps","scripts"]; import requests, websocket, daily, daily_http'
RUN sed -i 's/\r$//' /app/*.sh /app/scripts/*.py && chmod 755 /app/*.sh /app/scripts/*.py
USER root
EXPOSE 7863
ENTRYPOINT ["/usr/local/bin/wb2api-entrypoint.sh"]
CMD ["/app/wb2api", "-config", "/app/config.json"]
