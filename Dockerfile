# Multi-stage production build for xijian-ai native application package.
# Non-secret defaults only; credentials and platform addresses are injected at deploy time.

FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.23-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY config/ ./config/
COPY --from=web-builder /src/internal/webembed/dist ./internal/webembed/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/xijian-ai ./cmd/xijian-ai

FROM alpine:3.22.0
RUN apk add --no-cache ca-certificates tzdata \
  && mkdir -p /var/app/config /var/app/data /var/app/log /var/app/temp /var/app/defaults \
  && chown -R 65532:65532 /var/app

WORKDIR /var/app
COPY --from=go-builder /out/xijian-ai /var/app/xijian-ai
COPY --chown=65532:65532 config/quota_policies.example.yaml /var/app/defaults/quota_policies.yaml

ENV LISTENPORT=8080 \
    XIJIAN_BASE_PATH=/xijian \
    XIJIAN_DATA_DIR=/var/app/data \
    XIJIAN_TEMP_DIR=/var/app/data/media/tmp \
    XIJIAN_QUOTA_CONFIG=/var/app/defaults/quota_policies.yaml \
    TMPDIR=/tmp \
    TZ=Asia/Shanghai

EXPOSE 8080/tcp
VOLUME ["/var/app/data"]

HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=6 \
  CMD wget -q -O /dev/null "http://127.0.0.1:${LISTENPORT}/health/ready" || exit 1

USER 65532:65532
STOPSIGNAL SIGTERM
ENTRYPOINT ["/var/app/xijian-ai"]
