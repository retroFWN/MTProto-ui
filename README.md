<div align="center">

<img src="image/logo.png" alt="MTProxy Panel" width="520">

<br>

**Веб-панель для управления MTProto прокси-серверами Telegram**

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED?logo=docker&logoColor=white)](https://www.docker.com/)
[![License](https://img.shields.io/badge/License-MIT-22C55E.svg)](LICENSE)
[![Telegram](https://img.shields.io/badge/Telegram-Bot-26A5E4?logo=telegram&logoColor=white)](#-telegram-bot)
[![i18n](https://img.shields.io/badge/UI-EN%20%7C%20RU%20%7C%20ZH-6366F1)](#возможности)

[English](README_EN.md) | **Русский**

---

<img src="image/proxies_ru.png" alt="MTProxy Panel — Прокси и клиенты" width="880">

</div>

## Возможности

| | Функция | Описание |
|---|---|---|
| :chart_with_upwards_trend: | **Панель управления** | Мониторинг CPU, RAM, диска, сети и аптайма в реальном времени |
| :shield: | **Мульти-прокси** | Несколько изолированных прокси-инстансов на разных портах, поддержка AD Tag (`@MTProxybot`) и просмотр логов |
| :busts_in_silhouette: | **Мульти-клиент** | Индивидуальные секреты, срок действия (для обоих движков) и лимиты трафика на клиента (`telemt`) с автоотключением |
| :gear: | **Два движка** | Official (C) или `telemt` (Rust) — выбор для каждого прокси отдельно |
| :bar_chart: | **Live-статистика** | Онлайн-статус, активные соединения, уникальные IP и per-user трафик для `telemt` (Rust) |
| :lock: | **Fake TLS** | Маскировка трафика под HTTPS (`ee`-секреты с доменом и TLS-эмуляцией в `telemt`) |
| :globe_with_meridians: | **SSL / HTTPS** | Автоматические сертификаты Let's Encrypt или загрузка собственного PEM-сертификата через UI |
| :robot: | **Telegram Bot** | Встроенный бот (`aiogram v3`) с inline-меню и автозапуском при старте панели |
| :link: | **Ссылки в 1 клик** | Автогенерация `tg://proxy` ссылок для мгновенного подключения |
| :closed_lock_with_key: | **Безопасность** | JWT (HttpOnly cookies), bcrypt, CSRF-защита и rate limiting на вход |
| :speech_balloon: | **Мультиязычность** | Интерфейс на русском, английском и китайском языках (EN / RU / ZH) |
| :whale: | **Docker + Go** | Каждый прокси в отдельном контейнере; панель — один бинарник без CGO на SQLite |

## Скриншоты

<details open>
<summary><b>Панель управления (Dashboard)</b></summary>
<br>
<img src="image/dashboard_ru.png" alt="Панель управления" width="880">
</details>

<details>
<summary><b>Прокси и клиенты (Live-статистика Rust + Official C)</b></summary>
<br>
<img src="image/proxies_ru.png" alt="Прокси и клиенты" width="880">
</details>

<details>
<summary><b>Настройки (движки, SSL, Telegram Bot)</b></summary>
<br>
<img src="image/settings_ru.png" alt="Настройки" width="880">
</details>

## Быстрый старт

### Вариант 1: Docker Compose (рекомендуется)

#### 1. Установите Docker

```bash
curl -fsSL https://get.docker.com | sh
systemctl enable --now docker
```

#### 2. Запустите панель

```bash
git clone https://github.com/retroFWN/MTProto-ui.git
cd MTProto-ui
docker compose up -d --build --wait
```

> :information_source: При первом запуске автоматически соберётся образ `telemt-local` (Rust-прокси) из исходников — это может занять несколько минут. Команда `--wait` дождётся полной готовности панели (`/healthz`). Чтобы пропустить сборку Rust-образа, добавьте `- SKIP_TELEMT_BUILD=1` в `environment` в `docker-compose.yml`.

### Вариант 2: Установка в 1 клик

```bash
curl -fsSL https://raw.githubusercontent.com/retroFWN/MTProto-ui/main/scripts/install.sh | sudo bash
```

Скрипт установит `curl`, `git`, Docker и Compose-плагин (если отсутствуют), склонирует проект в `/opt/MTProto-ui`, соберёт `telemt-local` и запустит панель (при повторном запуске обновит код, сохранив `data/`). Чтобы пропустить сборку Rust-образа, передайте `SKIP_TELEMT_BUILD=1`:

```bash
curl -fsSL https://raw.githubusercontent.com/retroFWN/MTProto-ui/main/scripts/install.sh | sudo SKIP_TELEMT_BUILD=1 bash
```

### Открыть панель

```text
http://IP_СЕРВЕРА:8080
```

| Параметр | Значение по умолчанию |
|---|---|
| **Логин** | `admin` |
| **Пароль** | `admin` |

> :warning: **Обязательно смените пароль после первого входа!**

## Прокси-движки

| Возможность | Official (C) | telemt (Rust) |
|---|:---:|:---:|
| **Docker-образ** | `telegrammessenger/proxy` | `telemt-local` (собирается из исходников) |
| **Секреты / Fake TLS** | 32-hex (без Fake TLS) | Fake TLS v2 (`ee` + домен + эмуляция) |
| **Мульти-секрет и AD Tag** | :white_check_mark: | :white_check_mark: |
| **Per-user статистика, онлайн и лимиты** | :x: (только общий трафик прокси) | :white_check_mark: |
| **Management API** | :x: | :white_check_mark: |
| **Динамические секреты (без рестарта)** | :x: | :white_check_mark: |
| **Prometheus метрики** | :x: | :white_check_mark: |
| **Anti-replay защита** | :x: | :white_check_mark: |

> :information_source: Для `telemt` порт прокси должен быть `<= 45535` — Management API использует `port + 10000`, а Prometheus метрики `port + 20000`.

## :robot: Telegram Bot

1. Создайте бота через [@BotFather](https://t.me/BotFather) и получите токен.
2. В разделе **Настройки → Telegram Бот** вставьте токен и ваш Telegram ID (можно несколько через запятую).
3. Нажмите **Сохранить**, затем **Запустить бота**. При перезапуске панели активный бот поднимется автоматически.

| Команда | Описание |
|---|---|
| `/start` | Выбор языка (RU / EN / ZH) при первом запуске и главное меню управления |
| `/lang` | Сменить язык интерфейса бота (RU / EN / ZH) |
| `/help` | Открыть главное меню |

Через интерактивное меню доступны: просмотр статуса прокси, запуск/остановка/перезапуск, просмотр и добавление клиентов (с лимитом трафика и сроком действия), сброс трафика, включение/отключение и удаление клиентов.

## Настройка

Основные переменные окружения (`docker-compose.yml`):

| Переменная | По умолчанию | Описание |
|---|---|---|
| `PANEL_PORT` | `8080` | Порт веб-панели |
| `PANEL_HOST` | `0.0.0.0` | Адрес прослушивания |
| `PANEL_DOMAIN` | — | Домен для автоматического SSL (Let's Encrypt) |
| `PANEL_DEFAULT_USER` | `admin` | Начальный логин администратора |
| `PANEL_DEFAULT_PASS` | `admin` | Начальный пароль администратора |
| `SECRET_KEY` | авто (`data/.secret_key`) | Ключ подписи JWT и авторизации бота |
| `TOKEN_EXPIRY_MINUTES` | `360` | Время жизни сессии JWT (минуты) |
| `PROXY_BACKEND` | `official` | Движок по умолчанию (`official` или `telemt`) |
| `STATS_INTERVAL` | `10` | Интервал сбора статистики трафика (секунды) |
| `DOCKER_HOST_IP` | `127.0.0.1` | IP Docker-хоста (`host.docker.internal` в Compose) |
| `DATA_HOST_PATH` | — | Путь к `./data` на хосте (для монтирования томов из контейнера) |
| `TRUSTED_PROXIES` | — | Список доверенных reverse-proxy IP/CIDR через запятую |
| `SKIP_TELEMT_BUILD` | `0` | Установите `1`, чтобы пропустить автосборку `telemt-local` при старте |

### SSL / HTTPS

Панель поддерживает два режима HTTPS (порты `80` и `443` должны быть проброшены в `docker-compose.yml`):

1. **Let's Encrypt (автоматически)** — укажите домен в `PANEL_DOMAIN` или в **Настройках** панели:
   ```yaml
   # docker-compose.yml
   environment:
     - PANEL_DOMAIN=panel.example.com
   ports:
     - "80:80"
     - "443:443"
   ```
2. **Собственный сертификат** — загрузите файлы сертификата (`.pem` / `.crt`) и приватного ключа (`.pem` / `.key`) в **Настройках → SSL Сертификат** и перезапустите панель.

## Тест-режим

Быстрая проверка без запуска панели — поднимает по одному контейнеру Official (C) и `telemt` (Rust), выводит готовые `tg://` ссылки и ждёт `Ctrl+C` для очистки:

```bash
docker compose run --rm --entrypoint "" panel ./mtproxy-panel --test --test-ip IP_СЕРВЕРА
```

| Флаг | По умолчанию | Описание |
|---|---|---|
| `--test` | — | Включить тест-режим |
| `--test-ip` | `TEST_SERVER_IP` или `YOUR_SERVER_IP` | IP сервера для ссылок `tg://` |
| `--test-domain` | `google.com` | Домен Fake TLS |
| `--test-port-c` | `10443` | Порт для Official (C) |
| `--test-port-rust` | `10444` | Порт для `telemt` (Rust) |

## Обновление

```bash
cd /opt/MTProto-ui   # или путь к вашей папке с проектом
git pull
docker compose up -d --build --wait
```

## Стек

<table>
<tr><td><b>Backend</b></td><td>Go 1.27, Gin, GORM, SQLite (pure Go)</td></tr>
<tr><td><b>Frontend</b></td><td>HTML, CSS, Vanilla JS (EN / RU / ZH)</td></tr>
<tr><td><b>Безопасность</b></td><td>JWT (HS256), bcrypt, CSRF, rate limiting</td></tr>
<tr><td><b>Telegram Bot</b></td><td>Python, aiogram v3</td></tr>
<tr><td><b>SSL</b></td><td>Let's Encrypt (autocert) / Custom PEM</td></tr>
<tr><td><b>Прокси</b></td><td>Docker-контейнеры (Official C / telemt Rust)</td></tr>
</table>

## Благодарности

- [3x-ui](https://github.com/MHSanaei/3x-ui) — вдохновение для дизайна панели
- [telegrammessenger/proxy](https://github.com/TelegramMessenger/MTProxy) — официальный MTProto прокси (C)
- [telemt](https://github.com/telemt/telemt) — Rust MTProto прокси

## Лицензия

[MIT](LICENSE)
