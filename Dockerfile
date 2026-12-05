# The Launchway image: one static binary (server and runner), Git, and CA
# certificates. Build it with `make image`, or:
#
#   podman build --build-arg VERSION=1.2.3 --build-arg REVISION=$(git rev-parse HEAD) \
#     --build-arg CREATED=$(TZ=UTC0 git log -1 --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ) \
#     -t launchway:1.2.3 .
#
# REVISION (the full commit) is required: the build stops without it, so no image is labelled
# with an unknown revision.
#
# The final image holds the binary, Git (with its HTTPS and SSH transports)
# and CA certificates, and nothing else: no package manager and no shell.
# Git needs a shell only for settings that are shell commands, such as
# GIT_SSH_COMMAND or a credential helper starting with "!"; use GIT_SSH or
# ~/.ssh/config instead. To debug a running pod, use `kubectl debug`.

ARG NODE_IMAGE=docker.io/library/node:24.22.3-alpine3.23@sha256:3946fb783fdce8a2812136ea694bc95c698c4f4096f3fd18568dc27a8ac389dc
ARG GO_IMAGE=docker.io/library/golang:1.27.4-alpine3.23@sha256:f70850ef6ce341e8b6427f677049145d63c0b7ce002d4d7e3d464828b1b96dcd
ARG ALPINE_IMAGE=docker.io/library/alpine:3.23.8@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2

# ---- the web UI ----
FROM ${NODE_IMAGE} AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
# The UI's type check reads a few files of the documentation (the vocabulary its tests guard), so the
# documentation is beside it before the build, at the same relative place as in the repository.
COPY docs/ /src/docs/
RUN npm run build
# The documentation, rendered from docs/ into the web UI's files (the Learn area): the binary
# carries the documentation of exactly the release it is. Diagrams are drawn already (docs/.vitepress/diagrams).
WORKDIR /src
COPY docs/ docs/
COPY scripts/docs/ scripts/docs/
WORKDIR /src/docs
RUN npm ci --no-audit --no-fund
WORKDIR /src
RUN node scripts/docs/build-learn.mjs

# ---- the binary ----
FROM ${GO_IMAGE} AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY sdk/ sdk/
COPY web/embed.go web/
COPY deploy/helm/ deploy/helm/
COPY --from=web /src/web/dist/ web/dist/
ARG VERSION=dev
ARG REVISION=
ARG CREATED=
# hadolint ignore=DL4006,SC2015
RUN echo "$REVISION" | grep -Eq '^[0-9a-f]{40}([0-9a-f]{24})?$' \
    || { echo "REVISION must be the full commit (make image sets it): got '$REVISION'" >&2; exit 1; } \
    && echo "$CREATED" | grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$' \
    || { echo "CREATED must be the commit's time in UTC, such as 2026-11-20T06:12:56Z: got '$CREATED'" >&2; exit 1; }
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/launchway ./cmd/launchway \
    && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/launchway-db ./cmd/launchway-db

# ---- the runtime file system ----
# Packages are installed into an empty root, without their install scripts,
# and the programs Git does not use are removed. The package database is kept
# so that image scanners can see what is installed; /etc/os-release and /etc/alpine-release are
# kept for the same reason: without them a scanner cannot tell which distribution's advisories to
# check the packages against, and silently reports none.
#
# The packages come from the repository of the pinned Alpine release as it is on the day of the build, not from the pinned
# image, so this layer is only as fresh as the build that last ran it: a build cache keyed on this line (the pipeline keeps one
# in its registry) hands back the layer of an older day, with the packages of that day, for as long as the line and the base
# digest stay the same. libcrypto3 and libssl3 (OpenSSL) therefore name the oldest release this image may carry, so that a build
# that has the older one cached runs this step again and one that finds only an older one in the repository stops: raise
# the number when the scan reports a newer OpenSSL fix, and never lower it.
FROM ${ALPINE_IMAGE} AS rootfs
RUN apk add --root /rootfs --initdb --no-cache --no-scripts \
        --keys-dir /etc/apk/keys --repositories-file /etc/apk/repositories \
        'libcrypto3>=3.5.10-r0' 'libssl3>=3.5.10-r0' ca-certificates-bundle git openssh-client-default \
    && rm -f /rootfs/usr/bin/scp /rootfs/usr/bin/sftp /rootfs/usr/bin/ssh-add /rootfs/usr/bin/ssh-agent \
        /rootfs/usr/bin/ssh-copy-id /rootfs/usr/bin/ssh-keyscan /rootfs/usr/bin/ssh-pkcs11-helper \
        /rootfs/usr/bin/findssl.sh /rootfs/usr/bin/git-shell \
    && rm -rf /rootfs/etc/apk /rootfs/var/cache/apk \
    && cp /etc/alpine-release /etc/os-release /rootfs/etc/ \
    && mkdir -p /rootfs/tmp /rootfs/home/launchway /rootfs/var/lib/launchway /rootfs/etc/launchway \
    && chmod 1777 /rootfs/tmp \
    && printf 'root:x:0:0:root:/root:/sbin/nologin\nlaunchway:x:65532:65532:launchway:/home/launchway:/sbin/nologin\n' > /rootfs/etc/passwd \
    && printf 'root:x:0:\nlaunchway:x:65532:\n' > /rootfs/etc/group \
    && chown 65532:65532 /rootfs/home/launchway /rootfs/var/lib/launchway

FROM scratch
ARG VERSION=dev
ARG REVISION
ARG CREATED
ARG SOURCE=https://github.com/JK-Magic-Creations/launchway
LABEL org.opencontainers.image.title="Launchway" \
      org.opencontainers.image.description="A build and delivery platform: server, web UI and runner in one binary" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.source="${SOURCE}" \
      org.opencontainers.image.url="${SOURCE}" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.created="${CREATED}"
COPY --from=rootfs /rootfs/ /
COPY --from=build /out/launchway /usr/local/bin/launchway
# The database delivery helper, placed into a step's container by a Station that lists it as a tool.
COPY --from=build /out/launchway-db /usr/libexec/launchway/launchway-db
ENV HOME=/home/launchway \
    PATH=/usr/local/bin:/usr/bin:/bin
USER 65532:65532
WORKDIR /var/lib/launchway
EXPOSE 8080
ENTRYPOINT ["launchway"]
CMD ["server", "--config", "/etc/launchway/launchway.yaml"]
