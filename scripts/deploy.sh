#!/bin/bash
# Deploy script to sync code to target board and build

set -e

TARGET_HOST="root@192.168.31.32"
TARGET_DIR="/root/code"
SOURCE_DIR="/root/lpi4a/webrtc-x11"

echo "=== Deploying webrtc-x11 to target board ==="

# Create target directory if it doesn't exist
echo "Creating target directory..."
ssh $TARGET_HOST "mkdir -p $TARGET_DIR"

# Sync files (excluding build artifacts and git)
echo "Syncing files..."
rsync -avz \
    --exclude='*.o' \
    --exclude='*.so' \
    --exclude='/bin' \
    --exclude='/webrtc-x11' \
    --exclude='/webrtc-x11-bin' \
    --exclude='.git' \
    "$SOURCE_DIR/" \
    "$TARGET_HOST:$TARGET_DIR/webrtc-x11/"

echo "Files synced successfully"

# Build on target
echo "Building on target board..."
ssh $TARGET_HOST "cd $TARGET_DIR/webrtc-x11 && bash scripts/build.sh"

echo "=== Deployment complete ==="
echo ""
echo "To run the service on the target board:"
echo "  ssh $TARGET_HOST"
echo "  export DISPLAY=:0"
echo "  /root/code/webrtc-x11-bin"
