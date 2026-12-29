#!/usr/bin/env bash
set -euo pipefail

GREEN='\033[0;32m'
BLUE='\033[0;34m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
NC='\033[0m'

REPO_URL="${MTPROXY_REPO_URL:-https://github.com/retroFWN/MTProto-ui.git}"
REPO_BRANCH="${MTPROXY_REPO_BRANCH:-main}"
INSTALL_DIR="${MTPROXY_INSTALL_DIR:-/opt/MTProto-ui}"
PANEL_PORT="${PANEL_PORT:-8080}"

echo -e "${BLUE}"
cat <<'EOF'
  __  __ _____ ____                        ____                  _
 |  \/  |_   _|  _ \ _ __ _____  ___   _  |  _ \ __ _ _ __   ___| |
 | |\/| | | | | |_) | '__/ _ \ \/ / | | | | |_) / _` | '_ \ / _ \ |
 | |  | | | | |  __/| | | (_) >  <| |_| | |  __/ (_| | | | |  __/ |
 |_|  |_| |_| |_|   |_|  \___/_/\_\\__, | |_|   \__,_|_| |_|\___|_|
                                   |___/
EOF
echo -e "${NC}"
echo "MTProxy Panel Installer v1.3.0 (Go Edition)"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"

# Check root
if [ "${EUID:-$(id -u)}" -ne 0 ]; then
    echo -e "${RED}Please run as root (sudo)${NC}"
    exit 1
fi

install_packages() {
    if command -v apt-get >/dev/null 2>&1; then
        apt-get update -qq && apt-get install -y "$@"
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y "$@"
    elif command -v yum >/dev/null 2>&1; then
        yum install -y "$@"
    elif command -v pacman >/dev/null 2>&1; then
        pacman -Sy --noconfirm "$@"
    elif command -v apk >/dev/null 2>&1; then
        apk add --no-cache "$@"
    else
        return 1
    fi
}

# Ensure curl and git are installed
MISSING_PKGS=()
command -v curl >/dev/null 2>&1 || MISSING_PKGS+=(curl)
command -v git >/dev/null 2>&1 || MISSING_PKGS+=(git)
if [ "${#MISSING_PKGS[@]}" -gt 0 ]; then
    echo -e "${YELLOW}Installing prerequisites: ${MISSING_PKGS[*]}...${NC}"
    if ! install_packages "${MISSING_PKGS[@]}"; then
        echo -e "${RED}Please install ${MISSING_PKGS[*]} manually and re-run.${NC}"
        exit 1
    fi
fi

# Install Docker if not present
if ! command -v docker >/dev/null 2>&1; then
    echo -e "${YELLOW}Installing Docker...${NC}"
    curl -fsSL https://get.docker.com | sh
    echo -e "${GREEN}Docker installed.${NC}"
fi

# Ensure Docker daemon is running
if ! docker info >/dev/null 2>&1; then
    if command -v systemctl >/dev/null 2>&1; then
        systemctl enable --now docker || true
    elif command -v service >/dev/null 2>&1; then
        service docker start || true
    fi
    if ! docker info >/dev/null 2>&1; then
        echo -e "${RED}Docker daemon is not running. Start Docker and re-run.${NC}"
        exit 1
    fi
fi

# Install Docker Compose plugin if not present
if ! docker compose version >/dev/null 2>&1; then
    echo -e "${YELLOW}Installing Docker Compose plugin...${NC}"
    if ! install_packages docker-compose-plugin || ! docker compose version >/dev/null 2>&1; then
        echo -e "${RED}Please install the Docker Compose plugin manually.${NC}"
        exit 1
    fi
fi

# Detect whether invoked from a local repository checkout vs piped (curl | bash)
LOCAL_REPO=""
if [ -n "${BASH_SOURCE[0]:-}" ] && [ -f "${BASH_SOURCE[0]}" ]; then
    CANDIDATE="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
    if [ -f "$CANDIDATE/docker-compose.yml" ] && [ -f "$CANDIDATE/Dockerfile" ] && [ -f "$CANDIDATE/main.go" ]; then
        LOCAL_REPO="$CANDIDATE"
    fi
fi

mkdir -p "$INSTALL_DIR"
INSTALL_DIR_REAL="$(cd "$INSTALL_DIR"
mkdir -p "$INSTALL_DIR/data" && pwd -P)"

if [ -n "$LOCAL_REPO" ]; then
    if [ "$LOCAL_REPO" != "$INSTALL_DIR_REAL" ]; then
        echo -e "${YELLOW}Copying project files to ${INSTALL_DIR}...${NC}"
        if command -v rsync >/dev/null 2>&1; then
            rsync -a --exclude 'data/' --exclude 'bot/.venv/' --exclude '*_test.go' --exclude 'bot/tests/' "$LOCAL_REPO/" "$INSTALL_DIR/"
        else
            tar -C "$LOCAL_REPO" --exclude='./data' --exclude='./bot/.venv' --exclude='*_test.go' --exclude='./bot/tests' -cf - . | tar -C "$INSTALL_DIR" -xf -
        fi
    fi
else
    if [ -d "$INSTALL_DIR/.git" ]; then
        echo -e "${YELLOW}Updating existing installation in ${INSTALL_DIR}...${NC}"
        git -C "$INSTALL_DIR" pull --ff-only origin "$REPO_BRANCH" || \
            echo -e "${YELLOW}Warning: git pull --ff-only skipped (local modifications present). Using existing files.${NC}"
    elif [ -z "$(ls -A "$INSTALL_DIR" 2>/dev/null)" ]; then
        echo -e "${YELLOW}Cloning MTProxy Panel into ${INSTALL_DIR}...${NC}"
        git clone --branch "$REPO_BRANCH" "$REPO_URL" "$INSTALL_DIR"
    else
        echo -e "${YELLOW}Syncing MTProxy Panel into ${INSTALL_DIR} (preserving data/)...${NC}"
        TMP_CLONE="$(mktemp -d)"
        trap 'rm -rf "$TMP_CLONE"' EXIT
        git clone --branch "$REPO_BRANCH" "$REPO_URL" "$TMP_CLONE"
        if command -v rsync >/dev/null 2>&1; then
            rsync -a --exclude 'data/' "$TMP_CLONE/" "$INSTALL_DIR/"
        else
            tar -C "$TMP_CLONE" --exclude='./data' -cf - . | tar -C "$INSTALL_DIR" -xf -
        fi
        rm -rf "$TMP_CLONE"
        trap - EXIT
    fi
fi

cd "$INSTALL_DIR"
mkdir -p "$INSTALL_DIR/data"

# Stop old panel container if exists (e.g. from previous install location)
if docker ps -a --format '{{.Names}}' | grep -qx 'mtproxy-panel'; then
    echo -e "${YELLOW}Stopping old mtproxy-panel container...${NC}"
    docker stop mtproxy-panel >/dev/null 2>&1 || true
    docker rm mtproxy-panel >/dev/null 2>&1 || true
fi

# Pre-build telemt (Rust) proxy image unless skipped
if [ "${SKIP_TELEMT_BUILD:-0}" != "1" ]; then
    echo -e "${YELLOW}Building telemt (Rust) proxy image...${NC}"
    if ! docker images -q telemt-local 2>/dev/null | grep -q .; then
        if docker build -t telemt-local https://github.com/telemt/telemt.git; then
            echo -e "${GREEN}telemt image built successfully.${NC}"
        else
            echo -e "${RED}Failed to build telemt image. Rust backend will not be available.${NC}"
        fi
    else
        echo -e "${GREEN}telemt image already exists, skipping build.${NC}"
    fi
else
    echo -e "${YELLOW}Skipping telemt-local build (SKIP_TELEMT_BUILD=1).${NC}"
fi

# Build and start via Docker Compose
echo -e "${YELLOW}Building and starting panel...${NC}"
if ! PANEL_PORT="$PANEL_PORT" SKIP_TELEMT_BUILD="${SKIP_TELEMT_BUILD:-0}" docker compose up -d --build --wait; then
    echo -e "${RED}Docker Compose failed! Check logs: docker compose logs${NC}"
    exit 1
fi

SERVER_IP="$(curl -fsS --max-time 5 https://ifconfig.me/ip 2>/dev/null || curl -fsS --max-time 5 https://api.ipify.org 2>/dev/null || hostname -I 2>/dev/null | awk '{print $1}' || true)"
SERVER_IP="${SERVER_IP:-YOUR_SERVER_IP}"

echo ""
echo -e "${GREEN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
echo -e "${GREEN}  MTProxy Panel installed successfully!${NC}"
echo -e "${GREEN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
echo ""
echo -e "  Panel URL:  ${BLUE}http://${SERVER_IP}:${PANEL_PORT}${NC}"
echo -e "  Username:   ${YELLOW}admin${NC}"
echo -e "  Password:   ${YELLOW}admin${NC}"
echo ""
echo -e "  ${RED}Change the default password after your first login!${NC}"
echo ""
echo "  Environment variables (docker-compose.yml):"
echo "    PANEL_PORT=8080         - Panel port"
echo "    PANEL_DOMAIN=           - Domain for auto-SSL"
echo "    PROXY_BACKEND=official  - Engine: official (C) or telemt (Rust)"
echo ""
echo "  Commands:"
echo "    cd $INSTALL_DIR && docker compose logs -f    - view logs"
echo "    cd $INSTALL_DIR && docker compose restart    - restart"
echo "    cd $INSTALL_DIR && docker compose down       - stop"
echo ""
echo "  Update:"
echo "    cd $INSTALL_DIR && git pull && docker compose up -d --build --wait"
echo ""
