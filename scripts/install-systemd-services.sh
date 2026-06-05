#!/bin/bash
set -euo pipefail

cd /root/code/webrtc-x11

chmod 0755 scripts/start-xorg-vkms.sh scripts/start-lxqt-session.sh

install -m 0644 systemd/lpi4a-xorg-vkms.service /etc/systemd/system/lpi4a-xorg-vkms.service
install -m 0644 systemd/lpi4a-lxqt.service /etc/systemd/system/lpi4a-lxqt.service
install -m 0644 systemd/webrtc-x11.service /etc/systemd/system/webrtc-x11.service

echo vkms >/etc/modules-load.d/vkms.conf

systemctl daemon-reload
systemctl enable lpi4a-xorg-vkms.service lpi4a-lxqt.service webrtc-x11.service

echo "Installed and enabled:"
echo "  lpi4a-xorg-vkms.service"
echo "  lpi4a-lxqt.service"
echo "  webrtc-x11.service"
