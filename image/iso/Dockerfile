# Construction de l'ISO CrazyFox (live-build, Debian 13 « trixie »).
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
      live-build debootstrap squashfs-tools xorriso isolinux syslinux-common syslinux-efi \
      grub-pc-bin grub-efi-amd64-bin grub-efi-amd64-signed shim-signed mtools dosfstools \
      ca-certificates wget cpio gzip zstd \
    && rm -rf /var/lib/apt/lists/*
# sync (appelé par debootstrap) peut bloquer longtemps sous WSL2 : inutile dans un conteneur jetable.
RUN dpkg-divert --local --rename --add /usr/bin/sync && ln -s /usr/bin/true /usr/bin/sync
WORKDIR /build
