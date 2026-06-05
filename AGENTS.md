# AGENTS.md

## Project Goal

Provide a browser-viewable WebRTC stream of the X11 desktop on the RISC-V target board, matching `x11vnc -display :0 -forever -shared -nopw` as closely as practical.

Current priority is a reliable software H.264 path. Hardware encoding is future work.

## Environment

- Development checkout: `/root/lpi4a/webrtc-x11`
- Target board: `root@192.168.31.32`
- Target source directory: `/root/code/webrtc-x11`
- Target binary: `/root/code/webrtc-x11-bin`
- Target log: `/root/code/webrtc-x11.log`
- X11 display: `:0`
- HTTP/WebRTC page: `http://192.168.31.32:8080`
- Input capture key: `F8`

## Directory And Service Contract

This project is still under active development. Keep the current development layout:

- Local editable source stays in `/root/lpi4a/webrtc-x11`.
- Target editable source stays in `/root/code/webrtc-x11`.
- Target build output stays at `/root/code/webrtc-x11-bin`.
- Do not move the WebRTC server source or binary into `/usr`, `/opt`, or another packaged system location unless explicitly requested.
- systemd units are allowed, but they must reference the existing `/root/code/...` paths so normal rsync/build/restart development remains fast.

Current systemd units:

- `lpi4a-xorg-vkms.service`: loads VKMS, finds the `platform-vkms` DRM card, rewrites `/etc/X11/xorg.conf.d/10-vkms.conf`, and starts `Xorg :0`.
- `lpi4a-lxqt.service`: starts LXQt on `DISPLAY=:0`.
- `webrtc-x11.service`: starts `/root/code/webrtc-x11-bin` on `DISPLAY=:0`.
- `webrtc-x11.service` sets `HOME=/root` and runs `/usr/local/bin/vpu-setup.sh` before start so Bellagio/OpenMAX can find `/root/.omxregister` and `/dev/memalloc`.
- `webrtc-x11.service` discards stdout but keeps stderr in journal. Hantro's encoder library prints per-frame QP diagnostics to stdout; Go logs use stderr.

`webrtc-x11.service` must not depend on `network-online.target`. The server only needs to bind local port `8080`; waiting for `systemd-networkd-wait-online.service` can make `systemctl start webrtc-x11` appear to hang during boot. Use `network.target` only.

VKMS auto-load is configured through:

```text
/etc/modules-load.d/vkms.conf
```

## Commands

Local syntax check:

```bash
CGO_ENABLED=0 go build ./cmd/webrtc-x11
rm -f ./webrtc-x11
```

Deploy and build on target:

```bash
bash scripts/deploy.sh
```

Manual target build:

```bash
ssh root@192.168.31.32 'cd /root/code/webrtc-x11 && bash scripts/build.sh'
```

SSH to target:

```bash
ssh root@192.168.31.32
```

Run a one-off command on target:

```bash
ssh root@192.168.31.32 'systemctl status webrtc-x11.service --no-pager'
```

Deploy source from local to target:

```bash
rsync -avz \
  --exclude='*.o' \
  --exclude='*.so' \
  --exclude='/bin' \
  --exclude='/webrtc-x11' \
  --exclude='/webrtc-x11-bin' \
  --exclude='.git' \
  /root/lpi4a/webrtc-x11/ \
  root@192.168.31.32:/root/code/webrtc-x11/
```

Build and restart the systemd-managed WebRTC server:

```bash
ssh root@192.168.31.32 '
  cd /root/code/webrtc-x11 &&
  bash scripts/build.sh &&
  systemctl restart webrtc-x11.service &&
  systemctl status webrtc-x11.service --no-pager
'
```

Restart only the WebRTC service:

```bash
ssh root@192.168.31.32 'systemctl restart webrtc-x11.service'
```

If `systemctl start webrtc-x11.service` is slow or shows `Job: ... start waiting`, inspect pending jobs:

```bash
ssh root@192.168.31.32 'systemctl list-jobs --no-pager'
```

If it is waiting on `network-online.target` or `systemd-networkd-wait-online.service`, reinstall the current project units:

```bash
ssh root@192.168.31.32 'cd /root/code/webrtc-x11 && bash scripts/install-systemd-services.sh'
```

Restart the full display stack:

```bash
ssh root@192.168.31.32 '
  systemctl restart lpi4a-xorg-vkms.service
  sleep 2
  systemctl restart lpi4a-lxqt.service
  sleep 2
  systemctl restart webrtc-x11.service
'
```

Manual foreground restart, only when debugging outside systemd:

```bash
ssh root@192.168.31.32 '
  systemctl stop webrtc-x11.service
  pids=$(pgrep -x webrtc-x11-bin || true)
  if [ -n "$pids" ]; then kill $pids; sleep 1; fi
  cd /root/code
  DISPLAY=:0 /root/code/webrtc-x11-bin
'
```

Inspect target state:

```bash
ssh root@192.168.31.32 '
  systemctl is-active lpi4a-xorg-vkms.service lpi4a-lxqt.service webrtc-x11.service
  pgrep -af "Xorg|lxqt|webrtc-x11-bin"
  ss -ltnp "( sport = :8080 )"
'
```

View logs:

```bash
ssh root@192.168.31.32 'journalctl -u webrtc-x11.service -f'
```

View all display/WebRTC logs:

```bash
ssh root@192.168.31.32 'journalctl -u lpi4a-xorg-vkms.service -u lpi4a-lxqt.service -u webrtc-x11.service -n 200 --no-pager'
```

## Implementation Notes

- Keep H.264 as the active codec unless explicitly asked otherwise.
- Browser keyboard/mouse forwarding uses WebSocket message type `input` and X11 XTest injection. Do not add WebRTC DataChannel for input unless explicitly requested.
- Default encoding path is hardware H.264 through GStreamer `omxh264enc` / Hantro VPU. Set `WEBRTC_X11_ENCODER=openh264` only when deliberately forcing software fallback.
- `F8` toggles local input capture and must not be forwarded to the target X11 desktop.
- The frontend must preserve remote-video aspect ratio and ignore input events in black letterbox/pillarbox areas.
- X11 framebuffer capture does not include the cursor. Keep the visible cursor as a frontend overlay mapped from remote X11 coordinates unless switching to an XFixes cursor-compositing capture path.
- Target builds require `libxtst-dev` in addition to X11/OpenH264 dependencies.
- OpenH264 on the target exposes a C vtable API. Use calls like `(*enc)->EncodeFrame(enc, ...)`, not C++ method syntax.
- Pion must register a `MediaEngine` with default codecs when creating a custom API with `SettingEngine`.
- H.264 WebRTC fmtp must remain browser-compatible:
  `level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f`
- New sessions need a keyframe before useful decoding. The current code forces IDR when any peer has not received its first frame.
- IDR samples should include SPS/PPS. Otherwise Chrome can connect but show black.
- X11 conversion must use `XImage.bytes_per_line` and color masks; do not assume rows are tightly packed or always BGRA.
- XShm setup must call `shmat`, set `shmInfo.shmaddr`, then `XShmAttach`. Do not treat the return value of `XShmAttach` as a memory address.
- Gorilla WebSocket allows one concurrent writer per connection. All server writes must go through `internal/http.Server.Send` or `Broadcast`, which serialize writes per connection.
- Stop old `webrtc-x11-bin` processes before manual foreground starts, otherwise the new process cannot bind `:8080`.

## Known Good Log Pattern

```text
Connected to display :0: 1024x768
H.264 software encoder initialized
Sent offer for session ...
Received answer for session ...
Peer connection state for session ...: connecting
Wrote first H.264 sample to session ...: 3000+ bytes, 1024x768
Peer connection state for session ...: connected
```

If the first sample is tiny, such as `14 bytes`, fix keyframe timing before investigating capture.

## Frontend Behavior

`web/index.html` is intentionally minimal and VNC-like:

- Auto-connect on load.
- Video auto-scales to fit the browser viewport while preserving aspect ratio.
- `F8` toggles keyboard/mouse capture; status text must show whether input is captured.
- Captured input is sent through the existing WebSocket as `input` messages.
- Captured mode shows a synthetic cursor overlay because the video frame itself does not contain the X11 cursor.
- Top-left origin, black page background.
- Small fixed status label only.

Avoid reverting to a centered 16:9 card UI unless the product goal changes.

## Hardware Encoding Notes

Do not guess the TH1520 hardware encoding API from this repository. Use:

```text
/root/th1520/AGENTS.md
```

The existing `encoder.VideoEncoder` interface is the intended seam for adding a hardware-backed encoder later.
