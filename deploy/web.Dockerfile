# syntax=docker/dockerfile:1.7
# Website + Caddy: builds the Next.js static export and serves it with Caddy, which also terminates
# TLS (Let's Encrypt), redirects the apex to www and proxies /api and /healthz to farmexcd.
# Build context: repository root.  docker build -f deploy/web.Dockerfile .

FROM scratch AS proxyca

# The static export is the same on every CPU, so it is built once on the build machine's platform.
FROM --platform=$BUILDPLATFORM node:22-alpine AS build
ENV NEXT_TELEMETRY_DISABLED=1
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=bind,from=proxyca,target=/proxyca \
    --mount=type=cache,target=/root/.npm \
    if [ -f /proxyca/ca-bundle.crt ]; then export NODE_EXTRA_CA_CERTS=/proxyca/ca-bundle.crt; fi; \
    PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm ci --no-audit --no-fund --ignore-scripts
COPY web/ ./
RUN npm run build

# Validate both Caddyfiles on the build machine (no RUN in the runtime stage, so cross-arch builds
# need no CPU emulation).
FROM --platform=$BUILDPLATFORM caddy:2-alpine AS validate
COPY deploy/Caddyfile deploy/Caddyfile.behind-proxy deploy/caddy-common.caddy /etc/caddy/
RUN caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile \
 && caddy validate --config /etc/caddy/Caddyfile.behind-proxy --adapter caddyfile \
 && touch /validated

FROM caddy:2-alpine
COPY --from=validate /validated /etc/caddy/.validated
COPY deploy/Caddyfile deploy/Caddyfile.behind-proxy deploy/caddy-common.caddy /etc/caddy/
COPY --from=build /web/out /srv/www
