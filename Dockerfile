# syntax=docker/dockerfile:1
# chiron as a Witems app (CHIRON_MODE=witems; design §9).
# The standalone app is a single binary (make build) and does not use this image.
#   docker build \
#     -t chiron:dev --build-arg VERSION=$(git describe --tags --always) .

# 1) Module Federation remote → internal/witems/dist
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
COPY web/vendor ./vendor
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN mkdir -p ../internal/witems/dist && npm run build:witems \
 && if ls ../internal/witems/dist/assets/*.css >/dev/null 2>&1; then echo "stray CSS chunks (see Makefile witems-web)"; exit 1; fi

# 2) Go binary (pure Go SQLite, no CGO)
FROM golang:1.26-alpine AS go
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/internal/witems/dist ./internal/witems/dist
# The Witems app mode is in -tags witems builds only (the public build refuses CHIRON_MODE=witems);
ARG GO_TAGS=witems
RUN CGO_ENABLED=0 go build -tags "${GO_TAGS}" -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/chiron ./cmd/chiron

# 3) runtime
FROM alpine:3.22
RUN apk add --no-cache tzdata ca-certificates \
 && adduser -D -H -u 10001 chiron \
 && mkdir -p /data && chown chiron /data
COPY --from=go /out/chiron /usr/local/bin/
ENV CHIRON_MODE=witems \
    CHIRON_DATA_DIR=/data \
    CHIRON_LISTEN=0.0.0.0:8080 \
    PORT=8080 \
    HOSTNAME=0.0.0.0
USER chiron
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["chiron"]
