# Build with docker build -t humagen-computer deploy/computer
# Every release publishes it as ghcr.io/urmzd/humagen-computer (release.yml).
FROM debian:trixie-slim

# Runs in Humagen's contained workload, with no host display, Docker socket,
# published ports or external credentials. The SDK supplies /work and /tmp.
RUN apt-get update && apt-get install -y --no-install-recommends \
    bash ca-certificates chromium curl fonts-dejavu-core fonts-liberation git \
    openbox python3 python3-pil python3-pip python3-venv python3-websocket \
    python3-xlib xterm xvfb \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g 65532 computer \
    && useradd -u 65532 -g 65532 -M -d /tmp/home -s /bin/bash computer

# The root is read-only, so pip installs under the home directory. Debian's pip
# refuses that without the setting, to protect packages nobody can change here.
ENV DISPLAY=:99 HOME=/tmp/home LANG=C.UTF-8 \
    PATH=/tmp/home/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
    PIP_BREAK_SYSTEM_PACKAGES=1
COPY --chmod=0555 desktop.py /usr/local/bin/computer-desktop
RUN ln -s computer-desktop /usr/local/bin/browser
USER 65532:65532
WORKDIR /work
