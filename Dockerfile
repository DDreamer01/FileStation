# Stage 1: Build embedded Preact/TypeScript web UI
FROM node:22-alpine AS web-build
WORKDIR /web
COPY web/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# Stage 2: Build static single Go binary (CGO_ENABLED=0)
FROM golang:1.27-alpine AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-build /internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/filestation ./cmd/filestation

# Stage 3: Minimal non-root runtime image (ffmpeg optional for video thumbnails)
FROM alpine:3.21
RUN apk add --no-cache ca-certificates ffmpeg \
 && addgroup -S filestation && adduser -S -G filestation -u 10001 filestation \
 && mkdir -p /data /state && chown -R filestation:filestation /data /state

COPY --from=go-build /out/filestation /usr/local/bin/filestation

USER filestation
EXPOSE 8080
VOLUME ["/data", "/state"]
ENV FS_LISTEN=":8080" FS_DIR="/data" FS_STATE_DIR="/state"
ENTRYPOINT ["/usr/local/bin/filestation"]
CMD ["serve"]
