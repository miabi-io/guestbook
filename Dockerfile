# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS build
WORKDIR /src

# Version baked into the binary. Build each canary image with e.g.
#   docker build --build-arg VERSION=1.0.0 -t guestbook:1.0.0 .
#   docker build --build-arg VERSION=2.0.0 -t guestbook:2.0.0 .
ARG VERSION=dev

# Cache module downloads.
COPY go.mod go.sum ./
RUN go mod download

# Build a static binary (the web UI is embedded via go:embed, so no assets to copy).
COPY . .
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" -o /out/guestbook .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S -g 10001 guestbook && adduser -S -D -H -u 10001 -G guestbook guestbook \
 && mkdir -p /data/uploads && chown -R root:guestbook /data && chmod -R 775 /data
WORKDIR /app
COPY --from=build /out/guestbook /app/guestbook

VOLUME ["/data"]

# No PORT here: it would hide MIABI_PORT, the primary port Miabi routes to. The app defaults to 8080.
# /app on the PATH, so `guestbook stats` works in the console Shell.
ENV PATH="/app:${PATH}" \
    METRICS_PORT=9090 \
    DB_PATH=/data/guestbook.db \
    UPLOADS_DIR=/data/uploads
EXPOSE 8080 9090

HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=3 CMD ["/app/guestbook", "healthcheck"]

# Root by default for the console Shell demo; run as `guestbook` (10001) for the non-root example.
ENTRYPOINT ["/app/guestbook"]
