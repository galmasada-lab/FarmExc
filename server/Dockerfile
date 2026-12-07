# syntax=docker/dockerfile:1.7
# farmexcd: the exchange server (matching engine, gateway, ledger client). Build context: repository root.
#   docker build -f server/Dockerfile .
# Cross-compiles on the build machine for the target platform, so one command builds arm64 and amd64:
#   docker buildx build --platform linux/arm64,linux/amd64 -f server/Dockerfile .

# Empty unless a build supplies an extra CA bundle (only the local rehearsal behind a TLS proxy does).
FROM scratch AS proxyca

FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS build
ARG TARGETOS=linux
ARG TARGETARCH
WORKDIR /src
COPY engine/ engine/
COPY server/go.mod server/go.sum server/
RUN --mount=type=bind,from=proxyca,target=/proxyca \
    --mount=type=cache,target=/go/pkg/mod \
    if [ -f /proxyca/ca-bundle.crt ]; then export SSL_CERT_FILE=/proxyca/ca-bundle.crt; fi; \
    cd server && go mod download && go mod verify
COPY server/ server/
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    cd server && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -tags timetzdata -trimpath -ldflags="-s -w" -o /out/farmexcd ./cmd/farmexcd \
 && mkdir -p /out/journal

# The runtime stage has no RUN step, so arm64 images build on an amd64 machine (and the reverse)
# without CPU emulation. busybox wget in alpine serves the health check.
FROM alpine:3.22
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build --chown=10001:10001 /out/journal /data/journal
COPY --from=build /out/farmexcd /usr/local/bin/farmexcd
USER 10001:10001
ENV FARMEXC_MODE=simulation FARMEXC_LISTEN=:8080 FARMEXC_DATA=/data/journal
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["farmexcd"]
