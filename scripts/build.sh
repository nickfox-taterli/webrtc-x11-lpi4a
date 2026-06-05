#!/bin/bash
# Build script to be run on the target board (RISC-V 64)

set -e

echo "=== Building webrtc-x11 on target board ==="

# Ensure we're in the right directory
cd /root/code/webrtc-x11

# Install dependencies if not already installed
if ! dpkg -s libx11-dev libxext-dev libxtst-dev libopenh264-dev libgstreamer1.0-dev libgstreamer-plugins-base1.0-dev gstreamer1.0-tools gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-plugins-bad pkg-config >/dev/null 2>&1; then
    echo "Installing X11, OpenH264, and GStreamer development libraries..."
    sudo apt-get update
    sudo apt-get install -y \
        libx11-dev \
        libxext-dev \
        libxtst-dev \
        libopenh264-dev \
        libgstreamer1.0-dev \
        libgstreamer-plugins-base1.0-dev \
        gstreamer1.0-tools \
        gstreamer1.0-plugins-base \
        gstreamer1.0-plugins-good \
        gstreamer1.0-plugins-bad \
        pkg-config
fi

# Download Go dependencies
echo "Downloading Go modules..."
go mod tidy

# Build
echo "Building..."
go build -o /root/code/webrtc-x11-bin ./cmd/webrtc-x11

echo "Build complete: /root/code/webrtc-x11-bin"
