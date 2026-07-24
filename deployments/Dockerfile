# syntax=docker/dockerfile:1

# --- build stage -----------------------------------------------------------
# The core has zero third-party dependencies, so the build needs nothing but
# the Go toolchain and the source. CGO is disabled for a fully static binary.
FROM golang:1.23-alpine AS build

WORKDIR /src
COPY . .

ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown

ENV CGO_ENABLED=0
RUN go build -trimpath \
    -ldflags "-s -w \
      -X github.com/unisghimire/contextos/internal/telemetry.Version=${VERSION} \
      -X github.com/unisghimire/contextos/internal/telemetry.Commit=${COMMIT} \
      -X github.com/unisghimire/contextos/internal/telemetry.BuildDate=${DATE}" \
    -o /out/contextos ./cmd/contextos

# --- runtime stage ---------------------------------------------------------
# A scratch image with just the static binary: a few MB, no OS, no attack
# surface. ContextOS makes no network calls and needs no runtime dependencies.
FROM scratch

COPY --from=build /out/contextos /contextos

# Index a repository mounted at /repo by default.
WORKDIR /repo
ENTRYPOINT ["/contextos"]
CMD ["--help"]
