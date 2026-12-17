FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine AS builder

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build -ldflags="-X main.version=${VERSION}" -o /out/mempfz ./cmd/mempfz

FROM alpine:3.24
RUN apk add --no-cache ca-certificates tzdata
RUN adduser -D -u 10001 mempfz
USER mempfz
WORKDIR /home/mempfz
COPY --from=builder /out/mempfz /usr/local/bin/mempfz

EXPOSE 18080
ENTRYPOINT ["mempfz"]
CMD ["cloud", "serve"]
