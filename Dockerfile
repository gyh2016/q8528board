# Stage 1: Build Vue 3 + TypeScript static assets
FROM node:22-alpine AS frontend
WORKDIR /src/web

COPY web/package.json web/package-lock.json* ./
RUN if [ -f package-lock.json ]; then npm ci; else npm install; fi

COPY web/ ./
RUN npm run build

# Stage 2: Build static Go binary with embedded frontend assets
FROM golang:1.25-alpine AS backend
WORKDIR /src

ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev

COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY --from=frontend /src/web/dist ./web/dist

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/q8528board ./cmd/q8528board

# Stage 3: Minimal runtime image (~16-20 MB; smartmontools included for optional low-freq disk SMART polling)
FROM alpine:3.21
RUN apk add --no-cache tzdata smartmontools

COPY --from=backend /out/q8528board /usr/local/bin/q8528board

EXPOSE 8528

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD ["/usr/local/bin/q8528board", "--healthcheck"]

ENTRYPOINT ["/usr/local/bin/q8528board"]
