FROM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -mod=readonly -o /bin/record ./live && \
    CGO_ENABLED=0 go build -mod=readonly -o /bin/replay .

FROM ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    ca-certificates curl iproute2 libnl-route-3-200 libunwind8 tcpdump util-linux \
    && rm -rf /var/lib/apt/lists/*

# Extract the upstream binaries without installing a system service.
RUN set -eu; \
    base=https://packagecloud.io/fdio/release/ubuntu/pool/noble/main; \
    fetch() { \
        curl -fsSL --retry 3 "$base/$1/vpp/${2}_25.10-release_amd64.deb" -o /tmp/vpp.deb; \
        echo "$3  /tmp/vpp.deb" | sha256sum -c -; \
        dpkg-deb -x /tmp/vpp.deb /; \
    }; \
    fetch libv libvppinfra c4cdd97b54c343e2a4c77b6a9b5ba0a62a2884786eb59211565459ad8f9c78e7; \
    fetch v vpp 83cd4318bf1f4c8e2e67adc4cccd013da0405289352ece48cb4d011f19569107; \
    fetch v vpp-plugin-core 68832176a37b3e75efd1350b16fd5c79e6295c25c5c64bb19cae4e33e4b9902f; \
    rm /tmp/vpp.deb; ldconfig

WORKDIR /lab
COPY --from=build /bin/record /bin/replay ./
COPY live/setup.sh ./
ENTRYPOINT ["bash", "setup.sh"]
