<div align="center">

<img src="image/logo.png" alt="MTProxy Panel" width="520">

<br>

**Modern web panel for managing Telegram MTProto proxy servers**

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED?logo=docker&logoColor=white)](https://www.docker.com/)
[![License](https://img.shields.io/badge/License-MIT-22C55E.svg)](LICENSE)
[![Telegram](https://img.shields.io/badge/Telegram-Bot-26A5E4?logo=telegram&logoColor=white)](#-telegram-bot)
[![i18n](https://img.shields.io/badge/UI-EN%20%7C%20RU%20%7C%20ZH-6366F1)](#features)

**English** | [Русский](README.md)

---

<img src="image/proxies_en.png" alt="MTProxy Panel — Proxies & Clients" width="880">

</div>

## Features

| | Feature | Description |
|---|---|---|
| :chart_with_upwards_trend: | **Dashboard** | Real-time CPU, RAM, disk, network, and uptime monitoring |
| :shield: | **Multi-proxy** | Multiple isolated proxy instances on different ports, AD Tag (`@MTProxybot`) support, and container log viewer |
| :busts_in_silhouette: | **Multi-client** | Per-user secrets, expiry dates (both engines), and per-client traffic limits (`telemt`) with auto-disable |
| :gear: | **Dual Engine** | Official (C) or `telemt` (Rust) — selectable per proxy |
| :bar_chart: | **Live Stats** | Online status, active connections, unique IPs, and per-user traffic for `telemt` (Rust) |
| :lock: | **Fake TLS** | Traffic disguised as HTTPS (`ee` secrets with domain masking & TLS emulation in `telemt`) |
| :globe_with_meridians: | **SSL / HTTPS** | Automatic Let's Encrypt certificates or custom PEM certificate upload right from the UI |
| :robot: | **Telegram Bot** | Built-in `aiogram v3` bot with inline keyboards and auto-start on panel boot |
| :link: | **One-click Links** | Auto-generated `tg://proxy` connection links |
| :closed_lock_with_key: | **Security** | JWT (HttpOnly cookies), bcrypt hashing, CSRF protection, and login rate limiting |
| :speech_balloon: | **Multi-language** | Web UI localized in English, Russian, and Chinese (EN / RU / ZH) |
| :whale: | **Docker + Go** | Each proxy runs in its own container; single zero-CGO Go binary backed by SQLite |

## Screenshots

<details open>
<summary><b>Dashboard</b></summary>
<br>
<img src="image/dashboard_en.png" alt="Dashboard" width="880">
</details>

<details>
<summary><b>Proxies & Clients (Rust Live Stats + Official C)</b></summary>
<br>
<img src="image/proxies_en.png" alt="Proxies & Clients" width="880">
</details>

<details>
<summary><b>Settings (Engines, SSL, Telegram Bot)</b></summary>
<br>
<img src="image/settings_en.png" alt="Settings" width="880">
</details>

## Quick Start

### Option 1: Docker Compose (recommended)

#### 1. Install Docker

```bash
curl -fsSL https://get.docker.com | sh
systemctl enable --now docker
```

#### 2. Deploy the panel

```bash
git clone https://github.com/retroFWN/MTProto-ui.git
cd MTProto-ui
docker compose up -d --build --wait
```

> :information_source: On first startup, the `telemt-local` (Rust proxy) image is automatically built from source — this may take a few minutes. The `--wait` flag waits until the panel passes its `/healthz` check. To skip building the Rust image, add `- SKIP_TELEMT_BUILD=1` under `environment:` in `docker-compose.yml`.

### Option 2: One-click install

```bash
curl -fsSL https://raw.githubusercontent.com/retroFWN/MTProto-ui/main/scripts/install.sh | sudo bash
```

The script installs `curl`, `git`, Docker, and the Compose plugin (if needed), clones the project into `/opt/MTProto-ui`, builds `telemt-local`, and starts the panel (re-running updates the repo while preserving `data/`). To skip building the Rust image, pass `SKIP_TELEMT_BUILD=1`:

```bash
curl -fsSL https://raw.githubusercontent.com/retroFWN/MTProto-ui/main/scripts/install.sh | sudo SKIP_TELEMT_BUILD=1 bash
```

### Open the panel

```text
http://YOUR_SERVER_IP:8080
```

| Field | Default |
|---|---|
| **Login** | `admin` |
| **Password** | `admin` |

> :warning: **Change the default password right after your first login!**

## Proxy Engines

| Capability | Official (C) | telemt (Rust) |
|---|:---:|:---:|
| **Docker image** | `telegrammessenger/proxy` | `telemt-local` (built from source) |
| **Secrets / Fake TLS** | 32-hex (no Fake TLS) | Fake TLS v2 (`ee` + domain + emulation) |
| **Multi-secret & AD Tag** | :white_check_mark: | :white_check_mark: |
| **Per-user stats, online & quotas** | :x: (proxy-level traffic only) | :white_check_mark: |
| **Management API** | :x: | :white_check_mark: |
| **Dynamic secrets (zero-restart)** | :x: | :white_check_mark: |
| **Prometheus metrics** | :x: | :white_check_mark: |
| **Anti-replay protection** | :x: | :white_check_mark: |

> :information_source: For `telemt`, proxy ports must be `<= 45535` — the Management API uses `port + 10000` and Prometheus metrics use `port + 20000`.

## :robot: Telegram Bot

1. Create a bot via [@BotFather](https://t.me/BotFather) and copy the token.
2. In panel **Settings → Telegram Bot**, paste the token and your Telegram ID (comma-separated for multiple admins).
3. Click **Save**, then **Start Bot**. When enabled, the bot starts automatically on panel restart.

| Command | Description |
|---|---|
| `/start` | Language selection (RU / EN / ZH) on first run and main management menu |
| `/lang` | Switch bot interface language (RU / EN / ZH) |
| `/help` | Open main menu |

Using the inline keyboard you can view proxy status, start/stop/restart proxies, list and create clients (with traffic limits & expiry), reset traffic, toggle enabled state, and delete clients.

## Configuration

Environment variables (`docker-compose.yml`):

| Variable | Default | Description |
|---|---|---|
| `PANEL_PORT` | `8080` | Panel HTTP port |
| `PANEL_HOST` | `0.0.0.0` | Listen address |
| `PANEL_DOMAIN` | — | Domain for automatic Let's Encrypt SSL |
| `PANEL_DEFAULT_USER` | `admin` | Initial admin username |
| `PANEL_DEFAULT_PASS` | `admin` | Initial admin password |
| `SECRET_KEY` | auto (`data/.secret_key`) | JWT signing & bot auth secret |
| `TOKEN_EXPIRY_MINUTES` | `360` | JWT session lifetime (minutes) |
| `PROXY_BACKEND` | `official` | Default engine (`official` or `telemt`) |
| `STATS_INTERVAL` | `10` | Traffic stats collection interval (seconds) |
| `DOCKER_HOST_IP` | `127.0.0.1` | Docker host IP (`host.docker.internal` in Compose) |
| `DATA_HOST_PATH` | — | Host path to `./data` (for Docker-in-Docker volume mounts) |
| `TRUSTED_PROXIES` | — | Comma-separated trusted reverse proxy IPs/CIDRs |
| `SKIP_TELEMT_BUILD` | `0` | Set to `1` to skip auto-building `telemt-local` on startup |

### SSL / HTTPS

Two HTTPS modes are supported (expose ports `80` and `443` in `docker-compose.yml`):

1. **Let's Encrypt (automatic)** — set `PANEL_DOMAIN` in `docker-compose.yml` or in **Settings**:
   ```yaml
   # docker-compose.yml
   environment:
     - PANEL_DOMAIN=panel.example.com
   ports:
     - "80:80"
     - "443:443"
   ```
2. **Custom certificate** — upload your certificate (`.pem` / `.crt`) and private key (`.pem` / `.key`) in **Settings → SSL Certificate** and restart the panel.

## Test Mode

Quick standalone test without running the web panel — spins up one Official (C) and one `telemt` (Rust) container, prints ready-to-use `tg://` links, and cleans up on `Ctrl+C`:

```bash
docker compose run --rm --entrypoint "" panel ./mtproxy-panel --test --test-ip YOUR_SERVER_IP
```

| Flag | Default | Description |
|---|---|---|
| `--test` | — | Enable test mode |
| `--test-ip` | `TEST_SERVER_IP` or `YOUR_SERVER_IP` | Server IP for `tg://` links |
| `--test-domain` | `google.com` | Fake TLS domain |
| `--test-port-c` | `10443` | Port for Official (C) |
| `--test-port-rust` | `10444` | Port for `telemt` (Rust) |

## Update

```bash
cd /opt/MTProto-ui   # or your installation directory
git pull
docker compose up -d --build --wait
```

## Tech Stack

<table>
<tr><td><b>Backend</b></td><td>Go 1.27, Gin, GORM, SQLite (pure Go)</td></tr>
<tr><td><b>Frontend</b></td><td>HTML, CSS, Vanilla JS (EN / RU / ZH)</td></tr>
<tr><td><b>Security</b></td><td>JWT (HS256), bcrypt, CSRF, rate limiting</td></tr>
<tr><td><b>Telegram Bot</b></td><td>Python, aiogram v3</td></tr>
<tr><td><b>SSL</b></td><td>Let's Encrypt (autocert) / Custom PEM</td></tr>
<tr><td><b>Proxy</b></td><td>Docker containers (Official C / telemt Rust)</td></tr>
</table>

## Credits

- [3x-ui](https://github.com/MHSanaei/3x-ui) — panel design inspiration
- [telegrammessenger/proxy](https://github.com/TelegramMessenger/MTProxy) — official MTProto proxy (C)
- [telemt](https://github.com/telemt/telemt) — Rust MTProto proxy engine

## License

[MIT](LICENSE)
