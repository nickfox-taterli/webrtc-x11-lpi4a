#!/bin/bash
set -euo pipefail

log() {
    echo "start-xorg-vkms: $*"
}

modprobe vkms || true
udevadm settle || true

vkms_card=""
for _ in $(seq 1 20); do
    for card in /dev/dri/card*; do
        [ -e "$card" ] || continue
        if udevadm info --query=property --name="$card" 2>/dev/null | grep -q '^ID_PATH=platform-vkms$'; then
            vkms_card="$card"
            break
        fi
        card_name="$(basename "$card")"
        if readlink -f "/sys/class/drm/$card_name" 2>/dev/null | grep -q '/vkms/'; then
            vkms_card="$card"
            break
        fi
    done
    [ -n "$vkms_card" ] && break
    sleep 0.25
done

if [ -z "$vkms_card" ]; then
    log "failed to find VKMS DRM card"
    ls -l /dev/dri || true
    exit 1
fi

log "using $vkms_card"

mkdir -p /etc/X11/xorg.conf.d
cat >/etc/X11/xorg.conf.d/10-vkms.conf <<EOF
Section "ServerFlags"
    Option "AutoAddGPU" "false"
EndSection

Section "Device"
    Identifier "VKMS"
    Driver "modesetting"
    Option "kmsdev" "$vkms_card"
EndSection

Section "Monitor"
    Identifier "Monitor0"
EndSection

Section "Screen"
    Identifier "Screen0"
    Device "VKMS"
    Monitor "Monitor0"
    DefaultDepth 24
    SubSection "Display"
        Depth 24
        Modes "1024x768"
        Virtual 1024 768
    EndSubSection
EndSection

Section "ServerLayout"
    Identifier "VKMSLayout"
    Screen 0 "Screen0"
EndSection
EOF

if [ -e /tmp/.X0-lock ]; then
    lock_pid="$(cat /tmp/.X0-lock 2>/dev/null | tr -d ' ' || true)"
    if [ -n "$lock_pid" ] && ! kill -0 "$lock_pid" 2>/dev/null; then
        log "removing stale /tmp/.X0-lock"
        rm -f /tmp/.X0-lock
    fi
fi

exec /usr/bin/Xorg :0 -configdir /etc/X11/xorg.conf.d -noreset
