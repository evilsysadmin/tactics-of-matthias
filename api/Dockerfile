# Tactics API, root build context; runtime content is server-only.
# OCI A1 uses linux/arm64; build on native runner without emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.24 AS build
ARG TARGETOS
ARG TARGETARCH
ARG TACTICS_SOURCE_SHA
ENV GOTOOLCHAIN=local
WORKDIR /src
RUN test "$(go env GOVERSION)" = "go1.27.5" && \
    printf '%s' "$TACTICS_SOURCE_SHA" | grep -Eq '^[0-9a-f]{40}$'
RUN apk add --no-cache ca-certificates
COPY api/go.mod api/go.sum ./
RUN go mod download && go mod verify
COPY api/internal/ ./internal/
COPY api/cmd/ ./cmd/
RUN set -eu; \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath \
      -ldflags="-s -w -X main.buildSHA=$TACTICS_SOURCE_SHA" -o /out/tactics-api ./cmd/tactics-api; \
    test "$(go version /out/tactics-api)" = "/out/tactics-api: go1.27.5"; \
    go version -m /out/tactics-api | grep -Fqx "$(printf '\tbuild\tGOOS=%s' "$TARGETOS")"; \
    go version -m /out/tactics-api | grep -Fqx "$(printf '\tbuild\tGOARCH=%s' "$TARGETARCH")"

FROM scratch
ARG TACTICS_SOURCE_SHA
LABEL org.opencontainers.image.source="https://github.com/evilsysadmin/tactics-of-matthias" \
      org.opencontainers.image.revision="$TACTICS_SOURCE_SHA"
ENV ENVIRONMENT=staging TACTICS_BUILD_SHA=$TACTICS_SOURCE_SHA \
    TACTICS_CONTENT_ROOT=/app/content/archivo-sellado
COPY --from=build /out/tactics-api /app/tactics-api
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --chmod=0444 content/expeditions/archivo-sellado/campaign-start.json \
  content/expeditions/archivo-sellado/archivo-sellado.json \
  content/expeditions/archivo-sellado/archivo-sellado.combat.json /app/content/archivo-sellado/
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/tactics-api"]
