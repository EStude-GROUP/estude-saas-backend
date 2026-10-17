FROM golang:1.25-bookworm AS build
WORKDIR /src
ENV GOMEMLIMIT=256MiB GOMAXPROCS=2
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/worker ./cmd/worker \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/dispatcher ./cmd/dispatcher \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/control ./cmd/control \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/provisioner ./cmd/provisioner \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/scheduler ./cmd/scheduler \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/estude ./cmd/estude
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata poppler-utils util-linux \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid 10001 --create-home estude
WORKDIR /app
COPY --from=build /out/ /app/
USER 10001
EXPOSE 8090
CMD ["/app/api"]
