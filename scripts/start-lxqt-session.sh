#!/bin/bash
set -euo pipefail

export DISPLAY="${DISPLAY:-:0}"
export HOME="${HOME:-/root}"
export USER="${USER:-root}"

for _ in $(seq 1 80); do
    if xdpyinfo >/dev/null 2>&1; then
        break
    fi
    sleep 0.25
done

if ! xdpyinfo >/dev/null 2>&1; then
    echo "start-lxqt-session: X display $DISPLAY is not ready" >&2
    exit 1
fi

mkdir -p "$HOME/.cache" "$HOME/.config" "$HOME/Desktop"

exec /usr/bin/startlxqt
