# syntax=docker/dockerfile:1
FROM golang:1.25-bookworm AS build
WORKDIR /src
ENV GOMEMLIMIT=256MiB GOMAXPROCS=2
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    mkdir -p /out \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/ ./cmd/...
FROM debian:bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata poppler-utils util-linux \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid 10001 --create-home estude
WORKDIR /app
USER 10001
EXPOSE 8090
CMD ["/app/api"]

# CI compiles on the runner to persist Go's package cache between revisions.
# The named context is supplied only when explicitly building --target ci.
FROM runtime AS ci
COPY --from=binaries / /app/

# Plain docker build / Compose continues to compile from source.
FROM runtime AS final
COPY --from=build /out/ /app/
