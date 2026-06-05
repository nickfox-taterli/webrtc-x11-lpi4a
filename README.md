# WebRTC X11 Desktop Share

Go WebRTC X11 desktop sharing server for LicheePi 4A / TH1520.

Current target behavior: open `http://192.168.31.32:8080` in Chrome and see the same X11 desktop content as `x11vnc -display :0 -forever -shared -nopw`, using software H.264 first.

## Status

- X11 screen capture through CGO, with XShm and XGetImage fallback.
- Hardware H.264 encoding through GStreamer `omxh264enc` / Hantro VPU, with OpenH264 software fallback.
- WebRTC video delivery through Pion.
- WebSocket signaling and static web UI on port `8080`.
- Keyboard and mouse forwarding to X11 through the XTest extension.
- LAN-only ICE, using host candidates and no STUN/TURN.
- Browser view auto-scales the remote desktop to fit the current browser viewport.

## Architecture

```text
X11 DISPLAY=:0
  -> X11/XShm capture
  -> RGBA -> I420
  -> Hantro VPU / omxh264enc Annex-B H.264
  -> Pion WebRTC H.264 track
  -> Chrome <video>

Chrome keyboard/mouse events
  -> WebSocket input messages
  -> X11 XTest injection on DISPLAY=:0
```

Important H.264 details:

- WebRTC track uses H.264 baseline fmtp:
  `level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f`
- New sessions force the next encoded frame to IDR.
- IDR samples are prepended with SPS/PPS when needed.
- This avoids a newly connected browser receiving only P frames and staying black.

## Requirements

Target board packages:

```bash
apt-get update
apt-get install -y \
  libx11-dev libxext-dev libxtst-dev libopenh264-dev \
  libgstreamer1.0-dev libgstreamer-plugins-base1.0-dev \
  gstreamer1.0-tools gstreamer1.0-plugins-base \
  gstreamer1.0-plugins-good gstreamer1.0-plugins-bad \
  pkg-config golang-go
```

Runtime assumptions:

- X11 server is available on `DISPLAY=:0`.
- Xorg exposes the `XTEST` extension.
- GStreamer exposes `omxh264enc`, and `/usr/local/bin/vpu-setup.sh` can prepare Bellagio/OpenMAX state.
- The desktop is already usable through VNC or equivalent.
- Browser can reach the board on port `8080`.

Example X11 smoke test:

```bash
DISPLAY=:0 xterm &
DISPLAY=:0 openbox &
DISPLAY=:0 gst-launch-1.0 -v \
  ximagesrc use-damage=0 show-pointer=true \
  ! video/x-raw,framerate=15/1 \
  ! videoconvert \
  ! fakesink
```

## Build And Deploy

From the development machine:

```bash
cd /root/lpi4a/webrtc-x11
bash scripts/deploy.sh
```

The script syncs to:

```text
root@192.168.31.32:/root/code/webrtc-x11
```

and builds:

```text
/root/code/webrtc-x11-bin
```

Manual target-board build:

```bash
ssh root@192.168.31.32
cd /root/code/webrtc-x11
bash scripts/build.sh
```

## Run

On the target board:

```bash
pkill -x webrtc-x11-bin || true
DISPLAY=:0 /root/code/webrtc-x11-bin
```

Detached run:

```bash
cd /root/code
setsid -f env DISPLAY=:0 /root/code/webrtc-x11-bin \
  > /root/code/webrtc-x11.log 2>&1 < /dev/null
```

Open:

```text
http://192.168.31.32:8080
```

The page auto-connects; there is no "start sharing" button.

## Browser Input

- Press `F8` to enter or leave keyboard/mouse capture. `F8` is local only and is not forwarded to X11.
- Clicking the visible remote desktop also enters capture and requests browser Pointer Lock.
- The status label shows connection, video size, and input capture state.
- While captured, keyboard events, mouse motion, left/middle/right click, and wheel events are forwarded to X11.
- Clicks or movement in black letterbox/pillarbox areas are ignored so remote coordinates stay inside the X11 screen.
- X11 capture does not include the hardware cursor, so the web UI draws a client-side cursor overlay while input is captured.

## Systemd Autostart

Install and enable VKMS/Xorg, LXQt, and WebRTC services:

```bash
ssh root@192.168.31.32 'cd /root/code/webrtc-x11 && bash scripts/install-systemd-services.sh'
```

Start or restart the WebRTC server:

```bash
ssh root@192.168.31.32 'systemctl restart webrtc-x11.service'
```

Check the stack:

```bash
ssh root@192.168.31.32 '
  systemctl status lpi4a-xorg-vkms.service lpi4a-lxqt.service webrtc-x11.service --no-pager
  systemctl list-jobs --no-pager
'
```

`webrtc-x11.service` intentionally uses `network.target`, not `network-online.target`. It only binds local port `8080`; waiting for `systemd-networkd-wait-online.service` can make service startup look stuck during boot.

## Verification

Check service:

```bash
ssh root@192.168.31.32 'pgrep -af webrtc-x11-bin; ss -ltnp "( sport = :8080 )"'
```

Check logs:

```bash
ssh root@192.168.31.32 'tail -120 /root/code/webrtc-x11.log'
```

Healthy connection log shape:

```text
Sent offer for session ...
Received answer for session ...
Peer connection state for session ...: connecting
Wrote first H.264 sample to session ...: 3000+ bytes, 1024x768
Peer connection state for session ...: connected
```

If the first H.264 sample is very small, for example `14 bytes`, the browser probably received a P frame before an IDR frame and may stay black. The current code forces IDR for sessions that have not received their first frame.

## Project Structure

```text
webrtc-x11/
├── cmd/webrtc-x11/       # main application
├── internal/
│   ├── capture/          # X11/XShm capture and RGBA conversion
│   ├── encoder/          # OpenH264 software encoder abstraction
│   ├── http/             # HTTP and WebSocket server
│   ├── input/            # X11 XTest keyboard/mouse injection
│   └── webrtc/           # Pion peer connection and video track
├── web/                  # browser viewer
└── scripts/              # build and deploy scripts
```

## Configuration

Defaults are currently hard-coded:

- Listen address: `0.0.0.0:8080`
- X11 display: `:0`
- Frame rate: `15 FPS`
- Bitrate: `500 kbps`
- Resolution: native X11 display size
- Codec: H.264 software encoding through OpenH264
- Default encoder: hardware H.264 through `omxh264enc`
- Software fallback: set `WEBRTC_X11_ENCODER=openh264`

## Troubleshooting

### `failed to open display: :0`

Confirm X11 is running and accessible:

```bash
DISPLAY=:0 xdpyinfo
```

### HTTP port already in use

```bash
ssh root@192.168.31.32 'ss -ltnp "( sport = :8080 )"; pgrep -af webrtc-x11'
```

Stop old process:

```bash
ssh root@192.168.31.32 'pkill -x webrtc-x11-bin || true'
```

If a manual foreground start stops at startup or fails to serve the page, first check whether an old process is still listening on `8080`.

### WebRTC connected but black

Check the first-frame log. It should be several KB and the peer state should become `connected`.

Also verify that VNC or `ximagesrc` sees the real desktop. If VNC sees content but WebRTC does not, suspect H.264 keyframe/SPS/PPS or browser SDP negotiation first, not X11.

### Browser view differs from VNC

The web UI scales the decoded video to fit the browser viewport while preserving aspect ratio. Browser zoom and OS scaling can still make it look different from RealVNC.

### Keyboard or mouse input does not work

Confirm XTest is available:

```bash
ssh root@192.168.31.32 'DISPLAY=:0 xdpyinfo | grep XTEST'
```

Confirm the server initialized input injection:

```bash
ssh root@192.168.31.32 'journalctl -u webrtc-x11.service -n 80 --no-pager | grep input'
```

The browser must be in input capture mode. Press `F8` or click the visible remote desktop area and check the status label for `输入: 已捕获 F8退出`.

## Hardware Encoding

Software H.264 is the current working path. Hardware encoding can be added behind the existing `encoder.VideoEncoder` interface later.

TH1520 hardware encoding notes are outside this project at:

```text
/root/th1520/AGENTS.md
```
