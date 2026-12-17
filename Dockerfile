# syntax=docker/dockerfile:1.7
FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go tool templ generate -path ./internal/cloud/dashboard
ARG VERSION=0.1.0
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/mempfz ./cmd/mempfz

FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates wget \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 65532 --user-group --home-dir /home/nonroot --create-home nonroot
COPY --from=build /out/mempfz /usr/local/bin/mempfz
COPY LICENSE NOTICE /usr/share/doc/mempfz/
COPY install/install.sh install/install.ps1 /usr/share/mempfz/install/
ENV MEMPFZ_CLOUD_HOST=0.0.0.0 \
    MEMPFZ_PORT=18080
EXPOSE 18080
USER nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD wget -qO- "http://127.0.0.1:${MEMPFZ_PORT}/health" >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/mempfz"]
CMD ["cloud", "serve"]
