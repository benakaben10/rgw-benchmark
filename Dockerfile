# rgwbench: mot binary Go tinh (CGO tat), image chi 64-bit: linux/amd64 va linux/arm64.
# Buoc build chay tren kien truc cua may build va bien dich cheo sang TARGETARCH: khong can QEMU.
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETARCH
RUN case "$TARGETARCH" in amd64|arm64) ;; *) echo "kien truc khong ho tro: $TARGETARCH" >&2; exit 1 ;; esac
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/rgwbench ./cmd/rgwbench

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/rgwbench /usr/local/bin/rgwbench
WORKDIR /work
ENTRYPOINT ["/usr/local/bin/rgwbench"]
CMD ["example"]
