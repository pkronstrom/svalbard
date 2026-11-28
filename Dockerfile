ARG ZIMIT_VERSION=3.1.3
FROM python:3.12-alpine3.24 AS builder

RUN apk add --no-cache build-base sqlite-dev zlib-dev curl bash

# Build tippecanoe from source
ARG TIPPECANOE_VERSION=2.79.0
RUN curl -fsSL "https://github.com/felt/tippecanoe/archive/refs/tags/${TIPPECANOE_VERSION}.tar.gz" \
    | tar xz && cd tippecanoe-${TIPPECANOE_VERSION} && make -j$(nproc) && make install

# Install go-pmtiles
ARG PMTILES_VERSION=1.31.2
RUN ARCH=$(uname -m) && \
    case "$ARCH" in \
      x86_64)  SUFFIX="Linux_x86_64.tar.gz" ;; \
      aarch64) SUFFIX="Linux_arm64.tar.gz" ;; \
    esac && \
    curl -fsSL "https://github.com/protomaps/go-pmtiles/releases/download/v${PMTILES_VERSION}/go-pmtiles_${PMTILES_VERSION}_${SUFFIX}" \
    | tar xz -C /usr/local/bin pmtiles

# Install zim-tools (prebuilt static binaries from openzim)
ARG ZIM_TOOLS_VERSION=3.6.0
RUN ARCH=$(uname -m) && \
    case "$ARCH" in \
      x86_64)  SUFFIX="linux-x86_64-musl" ;; \
      aarch64) SUFFIX="linux-aarch64-musl" ;; \
    esac && \
    mkdir -p /tmp/zim-tools && \
    curl -fsSL "https://download.openzim.org/release/zim-tools/zim-tools_${SUFFIX}-${ZIM_TOOLS_VERSION}.tar.gz" \
    | tar xz -C /tmp/zim-tools --strip-components=1 && \
    cp /tmp/zim-tools/zimdump /tmp/zim-tools/zimwriterfs /tmp/zim-tools/zimcheck /usr/local/bin/ && \
    rm -r /tmp/zim-tools

# Build magic.mgc compatible with the static zimwriterfs binary (libmagic 5.44)
# Must use glibc (Ubuntu) to match the struct layout of the prebuilt binary
FROM ubuntu:24.04 AS magic-builder
RUN apt-get update -qq && apt-get install -y -qq curl build-essential autoconf automake libtool > /dev/null 2>&1
RUN curl -fsSL "https://github.com/file/file/archive/refs/tags/FILE5_44.tar.gz" \
    | tar xz && cd file-FILE5_44 \
    && autoreconf -fi && ./configure --quiet && make -j$(nproc) --quiet \
    && cp magic/magic.mgc /magic.mgc

# Build zim-dither (Go image processing tool)
FROM golang:1.27-alpine AS go-builder
RUN apk add --no-cache git
COPY build-tools/ /src/
WORKDIR /src
RUN go build -o /usr/local/bin/zim-dither ./cmd/zim-dither/ \
    && go build -o /usr/local/bin/zim-compact ./cmd/zim-compact/

FROM python:3.12-alpine3.24 AS tools-base

# Alpine ships GDAL's PNG, WebP and JPEG drivers as plugins; raster builds
# read PNG map sheets and write WebP or JPEG tiles.
RUN apk add --no-cache \
    ca-certificates \
    ffmpeg \
    gdal-tools \
    gdal-driver-png \
    gdal-driver-webp \
    gdal-driver-jpeg \
    wget \
    file

COPY --from=builder /usr/local/bin/tippecanoe /usr/local/bin/
COPY --from=builder /usr/local/bin/tile-join /usr/local/bin/
COPY --from=builder /usr/local/bin/tippecanoe-decode /usr/local/bin/
COPY --from=builder /usr/local/bin/pmtiles /usr/local/bin/
COPY --from=builder /usr/local/bin/zimdump /usr/local/bin/
COPY --from=builder /usr/local/bin/zimwriterfs /usr/local/bin/
COPY --from=builder /usr/local/bin/zimcheck /usr/local/bin/
COPY --from=magic-builder /magic.mgc /usr/share/misc/magic.mgc
ENV MAGIC=/usr/share/misc/magic.mgc
COPY --from=go-builder /usr/local/bin/zim-dither /usr/local/bin/
COPY --from=go-builder /usr/local/bin/zim-compact /usr/local/bin/

COPY --from=ghcr.io/astral-sh/uv:0.13.9 /uv /usr/local/bin/uv

RUN apk add --no-cache --virtual .build-deps gcc g++ musl-dev python3-dev \
    && pip install --no-cache-dir \
    libzim \
    nautiluszim \
    warc2zim \
    yle-dl \
    yt-dlp \
    && apk del .build-deps

# npm builds (bundling web apps) get Node in one layer over the base image, so
# ordinary builders do not pull it.
FROM tools-base AS tools-node
RUN apk add --no-cache nodejs npm
LABEL org.opencontainers.image.source="https://github.com/pkronstrom/svalbard"
LABEL org.opencontainers.image.description="Svalbard Node build appliance"

# Browser-heavy website crawling is published as a separate target so ordinary
# builders do not pull Chromium/Browsertrix layers.
FROM ghcr.io/openzim/zimit:${ZIMIT_VERSION} AS tools-browser
LABEL org.opencontainers.image.source="https://github.com/pkronstrom/svalbard"
LABEL org.opencontainers.image.description="Svalbard browser build appliance"
