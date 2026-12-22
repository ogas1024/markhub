# syntax=docker/dockerfile:1

FROM node:26-alpine AS web-builder
WORKDIR /src/web
RUN npm install -g pnpm@12.30.1
COPY openapi/openapi.json /src/openapi/openapi.json
COPY shared/ /src/shared/
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

FROM golang:1.27-alpine AS go-builder
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web-builder /src/web/dist/ ./internal/transport/httpapi/webdist/
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/markhub ./cmd/markhub

FROM alpine:3.25
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 markhub \
    && mkdir -p /data \
    && chown markhub:markhub /data
COPY --from=go-builder /out/markhub /usr/local/bin/markhub
USER markhub
WORKDIR /data
EXPOSE 8080
ENV MARKHUB_DATA_DIR=/data \
    MARKHUB_LISTEN=:8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/markhub"]
CMD ["serve"]
