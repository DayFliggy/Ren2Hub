FROM oven/bun:1.4.0@sha256:5ff609364c049b54eb0ff560ec96319729a972078ef2c755d758f0c6ef89c2d6 AS frontend-dependencies

WORKDIR /build/frontend
COPY frontend/package.json frontend/bun.lock ./
RUN bun --version > /build/bun-version && bun install --frozen-lockfile

FROM node:24-bookworm-slim@sha256:3638d9a6fe4030bd716be989438248074489337ba3275657f93595428be4fc03 AS frontend-builder

WORKDIR /build/frontend
COPY --from=frontend-dependencies /build/frontend/node_modules ./node_modules
COPY --from=frontend-dependencies /build/bun-version /build/bun-version
COPY ./frontend ./
COPY ./pkg/billingexpr/holiday-cn.json /build/pkg/billingexpr/holiday-cn.json
COPY ./scripts/prepare-frontend-embed.mjs /build/scripts/prepare-frontend-embed.mjs
COPY ./VERSION /build/VERSION
RUN node --version > /build/node-version \
    && node ./node_modules/vue-tsc/bin/vue-tsc.js -b \
    && VITE_API_MODE=http node ./node_modules/vite/bin/vite.js build \
    && node /build/scripts/prepare-frontend-embed.mjs

FROM golang:1.26.12-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS builder2
ENV GO111MODULE=on CGO_ENABLED=0 GOWORK=off

ARG APP_VERSION
ARG TARGETOS
ARG TARGETARCH
ENV GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64}
ENV GOEXPERIMENT=greenteagc

WORKDIR /build

ADD go.mod go.sum ./
# relaykit, tokenkit and pluginkit are local submodules referenced via replace;
# their go.mod files must be present for go mod download to resolve the main
# module graph.
ADD relaykit/go.mod ./relaykit/go.mod
ADD tokenkit/go.mod ./tokenkit/go.mod
ADD pluginkit/go.mod ./pluginkit/go.mod
RUN go mod download

COPY . .
COPY --from=frontend-builder /build/frontend/embed-dist ./frontend/embed-dist
COPY --from=frontend-builder /build/bun-version /build/node-version ./
RUN go test -timeout 60s -run '^TestProductionEmbeddedAssetGraph$' .
RUN version="${APP_VERSION:-$(cat VERSION)}" \
    && test -n "$version" \
    && go build -pgo="$(go list -m -f '{{.Dir}}' github.com/MoeForge/moejs)/default.pgo" -ldflags "-s -w -X 'github.com/QuantumNous/new-api/common.Version=$version'" -o new-api \
    && go version -m new-api | head -n 1 | cut -d' ' -f2 > go-version \
    && grep -Eq '^go[0-9]+\.[0-9]+' go-version \
    && printf '{"go":"%s","bun":"%s","node":"%s"}\n' "$(cat go-version)" "$(cat bun-version)" "$(cat node-version)" > build-tools.json

FROM debian:bookworm-slim@sha256:f06537653ac770703bc45b4b113475bd402f451e85223f0f2837acbf89ab020a

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata libasan8 wget \
    && rm -rf /var/lib/apt/lists/* \
    && update-ca-certificates

COPY --from=builder2 /build/new-api /
# The Go toolchain that built the binary, recorded for release verification:
# read it with
# docker run --rm --entrypoint cat <image> /etc/ren2hub/go-version
COPY --from=builder2 /build/go-version /etc/ren2hub/go-version
COPY --from=builder2 /build/build-tools.json /etc/ren2hub/build-tools.json
COPY LICENSE NOTICE THIRD-PARTY-LICENSES.md /licenses/
EXPOSE 3000
WORKDIR /data
ENTRYPOINT ["/new-api"]
