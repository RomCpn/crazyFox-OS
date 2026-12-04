# Conteneur qui fait tourner la VM de test CrazyFox (QEMU + KVM), écran via noVNC.
FROM debian:trixie-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
      qemu-system-x86 qemu-utils genisoimage novnc websockify \
      curl ca-certificates socat netpbm \
    && rm -rf /var/lib/apt/lists/*

COPY entrypoint.sh user-data /opt/crazyfox-vm/
RUN chmod +x /opt/crazyfox-vm/entrypoint.sh

# 6080 : écran (noVNC), 2222 : SSH vers la VM
EXPOSE 6080 2222
ENTRYPOINT ["/opt/crazyfox-vm/entrypoint.sh"]
