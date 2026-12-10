# Static, cgo-free build, matching ../anafarg's build and runtime layout.
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm@sha256:4fa7c968ba93f1635670522dbb01a2c78150443e1385746924566079f36570ea AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS TARGETARCH
ARG SOURCE_REVISION=development
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.revision=${SOURCE_REVISION}" -o /out/mikrotik-exporter ./cmd/mikrotik-exporter

FROM scratch
ARG SOURCE_REVISION=development
LABEL org.opencontainers.image.title="MikroTik exporter" \
    org.opencontainers.image.description="On-demand RouterOS to Prometheus protocol translator" \
    org.opencontainers.image.revision=$SOURCE_REVISION
COPY --from=build --chmod=0555 /out/mikrotik-exporter /mikrotik-exporter
USER 65532:65532
EXPOSE 8728
ENTRYPOINT ["/mikrotik-exporter"]
