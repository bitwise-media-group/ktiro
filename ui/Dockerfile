# Copyright 2026 BitWise Media Group Ltd
# SPDX-License-Identifier: MIT

# The ktiro image, built by `patchy build` (patchy.yaml) for linux/amd64 and
# linux/arm64, from the repository root as its build context. It lives under
# ui/ rather than at the root because a root Dockerfile tells the reusable
# release workflow that GoReleaser builds container images, which it does not
# here (it builds the CLI binaries); the image is the prototype's.
#
# It is still the prototype: everything it builds lives under ui/, and the Go
# binaries take over in M6 (cmd/ktiro-server, which embeds the same page). The
# builder runs on the build host's own platform: it builds the single-file page
# (ui/build.ts), then cross-compiles ui/server.ts into one self-contained
# binary for the target (bun build --compile --target), so an arm64 image never
# builds under emulation. VERSION and COMMIT arrive as build args from
# patchy.yaml and surface at /_/version.
#
# distroless base-nossl is the whole runtime: the compiled bun binary links
# glibc alone (libc, libpthread, libdl, libm), so cc's libgcc and libstdc++
# would only add scanner surface. Runs as uid 65532 ("nonroot") under
# readOnlyRootFilesystem - the page is read and compressed into memory at
# start-up.

FROM --platform=$BUILDPLATFORM oven/bun:1.4.5-slim@sha256:b780593f3e10918cbdaec3d5a08d52224b9198069a65eb47812085c2ec007643 AS build

ARG TARGETARCH

WORKDIR /src
COPY ui/package.json ui/bun.lock ui/bunfig.toml ./
RUN bun install --frozen-lockfile --ignore-scripts

COPY ui/tsconfig.json ui/build.ts ui/index.html ui/server.ts ./
COPY ui/src/ src/
RUN bun build.ts

# x64-baseline runs on every amd64 CPU (no AVX2 requirement on older nodes).
RUN case "$TARGETARCH" in \
      amd64) target=bun-linux-x64-baseline ;; \
      arm64) target=bun-linux-arm64 ;; \
      *) echo "unsupported TARGETARCH: $TARGETARCH" >&2; exit 1 ;; \
    esac \
    && bun build server.ts --compile --minify --target="$target" --outfile /out/ktiro

FROM gcr.io/distroless/base-nossl-debian13:nonroot@sha256:a6d287ece9070d33e24682f426e24c95f3ee30ca5a5ffc0826d6be87aba0441b

ARG VERSION=dev
ARG COMMIT=unknown
ENV KTIRO_VERSION=$VERSION \
    KTIRO_COMMIT=$COMMIT \
    KTIRO_PAGE=/srv/ktiro/index.html

COPY --from=build /out/ktiro /usr/local/bin/ktiro
COPY --from=build /src/dist/index.html /srv/ktiro/index.html

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/ktiro"]
