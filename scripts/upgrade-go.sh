#!/usr/bin/env bash
# Upgrade the system Go install at /usr/local/go to match go.mod (1.26.12).
# Run manually when you see:
#   compile: version "go1.24.5" does not match go tool version "go1.26.12"
#
# Requires: curl, sudo. Does not run automatically from Makefile.

set -euo pipefail

VERSION="1.26.12"
ARCH="linux-amd64"
TARBALL="go${VERSION}.${ARCH}.tar.gz"
URL="https://go.dev/dl/${TARBALL}"
TMP="/tmp/${TARBALL}"

echo "Downloading Go ${VERSION}..."
curl -fsSL "$URL" -o "$TMP"

echo "Installing to /usr/local/go (requires sudo)..."
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf "$TMP"

echo "Done: $(/usr/local/go/bin/go version)"
echo "Ensure /usr/local/go/bin is on your PATH and unset GOROOT if it was set to an old path."
