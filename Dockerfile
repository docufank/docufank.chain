# syntax=docker/dockerfile:1

# Build the native builder image, then cross-compile for the requested target.
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS builder

WORKDIR /src

ARG TARGETOS
ARG TARGETARCH

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" \
    -o /out/docufank ./cmd/docufank

# Small, non-root runtime image. No shell, compiler, source, wallet, or chain
# data is included in the final image.
FROM gcr.io/distroless/static-debian12:nonroot

LABEL org.opencontainers.image.title="docufank V2 node" \
      org.opencontainers.image.description="docufank UTXO V2 peer-to-peer node" \
      org.opencontainers.image.source="https://github.com/docufank/docufank.chain" \
      org.opencontainers.image.licenses="MIT"

WORKDIR /data

COPY --from=builder --chown=nonroot:nonroot /out/docufank /usr/local/bin/docufank

EXPOSE 18334/tcp

VOLUME ["/data"]

ENTRYPOINT ["/usr/local/bin/docufank"]
CMD ["serve-v2", "127.0.0.1:18334", "", "/data/chain-v2.json"]
