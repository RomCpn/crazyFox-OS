# Environnement de construction des paquets CrazyFox (Debian 13 « trixie »).
# Go vient de trixie-backports (paquet Debian officiel) : le golang-go 1.24 de trixie n'a plus de
# correctifs de sécurité, alors que foxd et foxd-helper (root) embarquent sa bibliothèque standard.
FROM debian:trixie-slim
# Change chaque semaine (build-debs.sh) : les paquets de construction sont remis à jour.
ARG REFRESH=0
RUN echo "deb http://deb.debian.org/debian trixie-backports main" > /etc/apt/sources.list.d/backports.list \
    && apt-get update && apt-get install -y --no-install-recommends \
      build-essential debhelper devscripts fakeroot lintian \
      golang-go golang-1.27-go meson ninja-build pkg-config cmake \
      libgtk-4-dev libgtk-3-dev libwebkitgtk-6.0-dev libgtk4-layer-shell-dev libsoup-3.0-dev \
      libwayland-dev libwayland-bin libegl-dev libgles-dev \
      reprepro gnupg ca-certificates \
    && apt-get upgrade -y \
    && rm -rf /var/lib/apt/lists/*
ENV PATH=/usr/lib/go-1.27/bin:$PATH
WORKDIR /src
