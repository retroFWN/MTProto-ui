#!/bin/sh
set -e

# Pre-build telemt (Rust) proxy image if Docker is reachable and image doesn't exist yet.
if [ "${SKIP_TELEMT_BUILD:-0}" != "1" ]; then
    if ! docker info >/dev/null 2>&1; then
        echo "==> WARNING: Docker daemon not reachable; skipping telemt-local check."
    elif ! docker images -q telemt-local 2>/dev/null | grep -q .; then
        echo "==> telemt-local image not found, building from source (this may take several minutes)..."
        if docker build -t telemt-local https://github.com/telemt/telemt.git; then
            echo "==> telemt-local image built successfully."
        else
            echo "==> WARNING: Failed to build telemt-local. Rust backend will not be available."
        fi
    else
        echo "==> telemt-local image already exists, skipping build."
    fi
fi

exec ./mtproxy-panel "$@"
