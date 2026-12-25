FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /den ./cmd/den \
    && CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /agent-tool ./cmd/agent-tool \
    && CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /fetch ./cmd/fetch \
    && CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /pack-skills ./cmd/pack-skills

# The runtime image is also the sandbox's system: bwrap mounts its /usr
# read-only into every sandbox, so the toolchain here is the model's. It is
# a base: a product builds its own image FROM this one and adds what its
# tasks need (docs: Operations, "Images"). Keep what is here.
# poppler-utils (pdftotext) is for the plugins den ships (plugins/).
FROM debian:trixie-slim AS base
RUN apt-get update && apt-get install -y --no-install-recommends \
      bubblewrap bash coreutils findutils procps ripgrep jq fzf git curl ca-certificates \
      python3 python3-pip python3-venv \
      poppler-utils \
    && rm -rf /var/lib/apt/lists/*
# Node 24, not Debian's 20: from 24, fetch and http use HTTPS_PROXY when
# NODE_USE_ENV_PROXY is set, which is how a turn with egress reaches the
# internet.
COPY --from=node:24.21.0-trixie-slim /usr/local/bin/node /usr/local/bin/node
COPY --from=node:24.21.0-trixie-slim /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
    && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx
COPY --from=build /usr/local/go /usr/local/go
COPY --from=build /den /usr/local/bin/den
# agent-tool, the command of every tool source in the sandbox (linked under
# each source's name), which reaches the tools through the broker.
COPY --from=build /agent-tool /usr/local/bin/agent-tool
# fetch, which gets a URL as the model reads it: a page as Markdown of its
# main text. It goes through the egress proxy, so it works on a turn that
# allows the internet.
COPY --from=build /fetch /usr/local/bin/fetch
# pack-skills, which a caller not written in Go packs its skills with.
COPY --from=build /pack-skills /usr/local/bin/pack-skills
# The license and notice go with every copy of the image (Apache 2.0, 4(a)
# and 4(d)): a product built FROM it carries them too.
COPY LICENSE NOTICE /usr/share/doc/den/
LABEL org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.source="https://github.com/den-agent/den"
RUN useradd --uid 10001 --create-home agent \
    && mkdir -p /var/lib/agent/workspaces /var/lib/agent/skills \
    && chown agent /var/lib/agent/workspaces /var/lib/agent/skills
USER agent
ENV WORKSPACE_CACHE=/var/lib/agent/workspaces LISTEN=:8080
EXPOSE 8080
ENTRYPOINT ["den"]

# The office variant (tag X.Y.Z-office): the base plus what makes office
# files and PDFs, for a product whose agent writes reports. python-pptx is
# not packaged in trixie, so pip adds it over the packaged dependencies.
FROM base AS office
USER root
RUN apt-get update && apt-get install -y --no-install-recommends \
      libreoffice-writer-nogui libreoffice-calc-nogui libreoffice-impress-nogui \
      fonts-noto-core \
      python3-openpyxl python3-docx python3-matplotlib python3-pandas \
      python3-lxml python3-pil python3-xlsxwriter python3-typing-extensions \
    && rm -rf /var/lib/apt/lists/* \
    && pip install --break-system-packages --no-cache-dir --no-deps python-pptx==1.0.2 \
    && lo=/usr/lib/libreoffice \
    && find /usr/share/fonts /usr/local/share/fonts $lo/share/fonts $lo/program/resource/common/fonts -type d \
         -exec sh -c 'for d; do touch -d "@$(stat -c %Y "$d")" "$d"; done' sh {} + \
    && fc-cache -f && fc-cache -f $lo/share/fonts/truetype $lo/program/resource/common/fonts \
    && sed -i 's|^UserInstallation=.*|UserInstallation=file:///tmp/libreoffice|' /usr/lib/libreoffice/program/bootstraprc
# Layers keep whole-second mtimes, so the font dirs (LibreOffice's too) drop
# their nanoseconds before fc-cache, or fontconfig finds the cache stale.
# LibreOffice's profile goes to /tmp, out of the saved workspace.
USER agent

# The plain image stays the default target.
FROM base
