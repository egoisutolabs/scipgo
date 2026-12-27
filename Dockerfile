# Development image for building, testing, and running scipgo.
# Versions match .github/workflows/ci.yml: Ubuntu 22.04, Go 1.25, SCIP 10.1.1.
#
# The official SCIP Ubuntu package is linux/amd64. On Apple Silicon or other
# arm64 hosts, build and run with --platform=linux/amd64.
#
#   docker build -t scipgo .
#   docker run --rm scipgo
#
# Override the default command to run an example or open a shell; see
# docs/installation.md.

FROM ubuntu:22.04

ARG SCIP_VERSION=10.1.1
ARG GO_VERSION=1.25.14
# SHA-256 of go1.25.14.linux-amd64.tar.gz from https://go.dev/dl/
ARG GO_SHA256=a21ae5633a269bcd7e90cf767e48225633795e99d831742cbf3397064fee7712

ENV DEBIAN_FRONTEND=noninteractive \
    CGO_ENABLED=1 \
    GOTOOLCHAIN=local \
    PATH=/usr/local/go/bin:$PATH \
    # The jammy package installs headers in /usr/include and libscip in /lib.
    # Default cgo flags already search those paths; PKG_CONFIG_PATH covers the
    # standard pkg-config directories on this image.
    PKG_CONFIG_PATH=/usr/lib/pkgconfig:/usr/lib/x86_64-linux-gnu/pkgconfig:/usr/share/pkgconfig

# OS toolchain, SCIP 10.1.1, and Go first so later source edits reuse this layer.
RUN apt-get update && apt-get install -y --no-install-recommends \
        build-essential \
        ca-certificates \
        make \
        pkg-config \
        wget \
    && wget -q "https://github.com/scipopt/scip/releases/download/v${SCIP_VERSION}/scipoptsuite_${SCIP_VERSION}-1+jammy_amd64.deb" \
    && apt-get install -y "./scipoptsuite_${SCIP_VERSION}-1+jammy_amd64.deb" \
    && rm -f "./scipoptsuite_${SCIP_VERSION}-1+jammy_amd64.deb" \
    && ldconfig \
    && wget -q "https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz" \
    && echo "${GO_SHA256}  go${GO_VERSION}.linux-amd64.tar.gz" | sha256sum -c - \
    && tar -C /usr/local -xzf "go${GO_VERSION}.linux-amd64.tar.gz" \
    && rm -f "go${GO_VERSION}.linux-amd64.tar.gz" \
    && rm -rf /var/lib/apt/lists/* \
    && go version \
    && test -f /usr/include/scip/scip.h \
    && ldconfig -p | grep -q libscip

WORKDIR /src

# Module download is cached until go.mod changes. This module has no third-party
# dependencies, so there is no go.sum.
COPY go.mod ./
RUN go mod download

COPY . .

# Same gate as CI on Linux: gofmt, go vet, go test, and a build of every example.
CMD ["make", "verify"]
