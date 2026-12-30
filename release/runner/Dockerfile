# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm AS build

ARG TARGETOS
ARG TARGETARCH
ARG RUNNER_VERSION=dev

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/runner ./cmd/runner
COPY pkg ./pkg
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
  -ldflags="-s -w -X main.Version=${RUNNER_VERSION}" \
  -o /runner ./cmd/runner

FROM scratch AS artifact
COPY --from=build /runner /runner

FROM gcr.io/distroless/static-debian12:nonroot AS runtime
COPY --from=build /runner /usr/local/bin/runner
ENTRYPOINT ["/usr/local/bin/runner"]

# Debian has MariaDB, not MySQL. The two differ, for example in the login of
# MySQL 8, so the runner takes the server from the official image.
FROM mysql:8.4 AS mysql

# cursorsandbox on linux/arm64 needs glibc 2.39. Bookworm ships 2.36.
# Trixie ships 2.41. Playwright 1.63 supports Debian 13.
FROM node:22-trixie-slim AS local

ARG CLAUDE_CODE_VERSION=2.1.341
ARG OPENCODE_VERSION=1.18.31
ARG CODEX_VERSION=0.177.1
ARG PLAYWRIGHT_VERSION=1.63.0

ENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright

RUN apt-get update \
  && apt-get install -y --no-install-recommends \
    bash \
    ca-certificates \
    curl \
    git \
    jq \
    openssl \
    python3 \
  && mkdir -p -m 755 /etc/apt/keyrings \
  && curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg \
    -o /etc/apt/keyrings/githubcli-archive-keyring.gpg \
  && chmod go+r /etc/apt/keyrings/githubcli-archive-keyring.gpg \
  && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" \
    > /etc/apt/sources.list.d/github-cli.list \
  && apt-get update \
  && apt-get install -y --no-install-recommends gh \
  && npm install -g \
    "@anthropic-ai/claude-code@${CLAUDE_CODE_VERSION}" \
    "opencode-ai@${OPENCODE_VERSION}" \
    "@openai/codex@${CODEX_VERSION}" \
    "playwright@${PLAYWRIGHT_VERSION}" \
  && playwright install --with-deps chromium \
  && chmod -R a+rX /ms-playwright \
  && npm cache clean --force \
  && rm -rf /var/lib/apt/lists/*

# ffmpeg, ffprobe, whisper-cli, the baked Whisper model, and the pinned
# yt-dlp binary. libgomp1 stays because whisper-cli links it. g++ and make
# stay because some npm and Python packages compile during the install.
COPY release/runner/packer/aws/scripts/install-media-tools.sh release/runner/packer/aws/scripts/install-yt-dlp.sh /tmp/
RUN apt-get update \
  && apt-get install -y --no-install-recommends cmake g++ make ffmpeg libgomp1 \
  && chmod +x /tmp/install-media-tools.sh /tmp/install-yt-dlp.sh \
  && /tmp/install-media-tools.sh \
  && /tmp/install-yt-dlp.sh \
  && rm /tmp/install-media-tools.sh /tmp/install-yt-dlp.sh \
  && apt-get purge -y cmake \
  && apt-get autoremove -y --purge \
  && command -v ffmpeg \
  && command -v ffprobe \
  && command -v whisper-cli \
  && command -v yt-dlp \
  && whisper-cli --help >/dev/null \
  && yt-dlp --version \
  && test -s /usr/local/share/whisper/ggml-tiny.bin \
  && rm -rf /var/lib/apt/lists/*

ENV WHISPER_MODEL=/usr/local/share/whisper/ggml-tiny.bin

# Databases for the checks of a task. Agents start them with test-service.
# Debian names the libaio library libaio.so.1t64, and mysqld needs libaio.so.1.
COPY --from=mysql /usr/sbin/mysqld /usr/sbin/mysqld
COPY --from=mysql /usr/bin/mysql /usr/bin/mysqladmin /usr/bin/mysqldump /usr/bin/
COPY --from=mysql /usr/lib64/mysql/private /usr/lib64/mysql/private
COPY --from=mysql /usr/lib64/mysql/plugin /usr/lib64/mysql/plugin
COPY --from=mysql /usr/share/mysql-8.4 /usr/share/mysql-8.4
COPY release/runner/scripts/test-service.sh /usr/local/bin/test-service
RUN apt-get update \
  && apt-get install -y --no-install-recommends postgresql-common \
  && echo "create_main_cluster = false" >> /etc/postgresql-common/createcluster.conf \
  && apt-get install -y --no-install-recommends libaio1t64 libncurses6 postgresql redis-server \
  && ln -s libaio.so.1t64 "$(dpkg -L libaio1t64 | sed -n 's|/libaio.so.1t64$|/libaio.so.1|p')" \
  && mysqld --version \
  && rm -rf /var/lib/apt/lists/*

# Share the API login lockfile, but include the native execution dependencies.
COPY release/cursor-login/package.json release/cursor-login/package-lock.json /opt/cursor-sdk/
RUN npm ci --prefix /opt/cursor-sdk --omit=dev --include=optional --ignore-scripts --no-audit --no-fund \
    --cache /tmp/cursor-npm-cache \
  && rm -rf /tmp/cursor-npm-cache
COPY scripts/check-cursor-sdk.cjs /usr/local/bin/check-cursor-sdk

COPY --from=build /runner /usr/local/bin/runner

ARG RUNNER_VERSION=dev
ARG SOURCE_REVISION=unknown
LABEL org.opencontainers.image.source="https://github.com/superplanehq/superplane" \
  org.opencontainers.image.revision="${SOURCE_REVISION}" \
  org.opencontainers.image.version="${RUNNER_VERSION}"

ENV HOME=/home/node
WORKDIR /home/node
USER node

RUN --network=none check-cursor-sdk

ENTRYPOINT ["/usr/local/bin/runner"]
