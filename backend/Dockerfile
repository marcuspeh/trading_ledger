# syntax=docker/dockerfile:1
#
# Multi-stage build for the trade_tracker backend.
#   build   : golang:1.24-alpine compiles a static Linux binary. Migrations
#             (app/database/migrations/*.sql) and time/tzdata are embedded, so
#             the runtime image needs no source files.
#   runtime : alpine with ca-certificates + curl (healthcheck), non-root user.
#
# Runtime env is documented in .env.example and wired in docker-compose.yml.
# The service listens on all interfaces on TRADE_TRACKER_PORT (default 6313);
# GET /health pings MySQL (200 when ready, 503 otherwise).

FROM golang:1.24-alpine AS build

WORKDIR /src

ENV CGO_ENABLED=0 \
    GOOS=linux

# Dependencies first for layer caching.
COPY go.mod go.sum ./
RUN go mod download

COPY app ./app
COPY internal ./internal

RUN go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/trade_tracker ./app

FROM alpine:3.20

# ca-certificates for outbound HTTPS; curl is used by the HEALTHCHECK.
RUN apk add --no-cache ca-certificates curl \
    && addgroup -S app \
    && adduser -S -G app -u 10001 app

WORKDIR /app

COPY --from=build /out/trade_tracker /app/trade_tracker

USER app

EXPOSE 6313

# Health probe: GET /health pings MySQL and returns 503 when it is down.
HEALTHCHECK --interval=30s --timeout=5s --retries=3 --start-period=10s \
    CMD curl -fsS http://127.0.0.1:6313/health || exit 1

ENTRYPOINT ["/app/trade_tracker"]
