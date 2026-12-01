# syntax=docker/dockerfile:1
FROM golang:1.25-alpine AS build
# Override for networks where proxy.golang.org is slow, e.g.
# --build-arg GOPROXY=https://goproxy.cn,direct
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src

# Cache module downloads in their own layer.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# Pure-Go build (modernc sqlite, no CGO). The version is a const in
# cmd/adb-link/main.go, so -X ldflags would be a no-op.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" -o /out/adb-link ./cmd/adb-link

FROM alpine:3.22
# Override when dl-cdn.alpinelinux.org is unreachable or slow, e.g.
# --build-arg APK_MIRROR=https://mirrors.aliyun.com/alpine
ARG APK_MIRROR=https://dl-cdn.alpinelinux.org/alpine
RUN sed -i "s#https://dl-cdn.alpinelinux.org/alpine#${APK_MIRROR}#" /etc/apk/repositories && \
    apk add --no-cache ca-certificates tzdata && \
    mkdir -p /app/conf /app/logs
WORKDIR /app
COPY --from=build /out/adb-link /app/adb-link

ENV ADB_LINK_CONFIG_DIR=/app/conf \
    ADB_LINK_LOG_DIR=/app/logs \
    ADB_LINK_API_HOST=0.0.0.0 \
    ADB_LINK_API_PORT=8000 \
    TZ=Asia/Shanghai

# Runs as root: the bind-mounted conf/ and logs/ dirs are written by the
# process (audit/error logs, dynamic registration), and a non-root uid would
# require host-side chown/uid mapping for little gain on a single-tenant host.
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8000/api/health || exit 1

EXPOSE 8000
ENTRYPOINT ["/app/adb-link", "run-all"]
