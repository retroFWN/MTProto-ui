"""Internationalization (RU / EN / ZH) for MTProxy Panel Telegram Bot."""

from __future__ import annotations

import json
import os
from pathlib import Path
from typing import Any

SUPPORTED_LANGS: dict[str, str] = {
    "ru": "🇷🇺 Русский",
    "en": "🇬🇧 English",
    "zh": "🇨🇳 中文",
}

DEFAULT_LANG = "en"

CHOOSE_LANG_TEXT = (
    "🌐 <b>Choose language / Выберите язык / 请选择语言</b>"
)

TRANSLATIONS: dict[str, dict[str, str]] = {
    "ru": {
        "lang_label": "🇷🇺 Русский",
        "lang_saved": "✅ Язык: Русский",
        "no_access": "⛔ Нет доступа.",
        "no_access_short": "⛔ Нет доступа",
        "invalid_request": "Некорректный запрос",
        "error": "❌ Ошибка: {err}",
        "welcome": (
            "🔹 <b>MTProxy Panel Bot</b>\n\n"
            "Управление MTProto прокси-серверами\n"
            "прямо из Telegram."
        ),
        "btn_proxies": "📡 Прокси-серверы",
        "btn_language": "🌐 Язык: {lang}",
        "btn_menu": "🔙 Меню",
        "btn_back_list": "🔙 К списку",
        "btn_back_proxy": "🔙 К прокси",
        "btn_back_clients": "🔙 К клиентам",
        "btn_clients": "👥 Клиенты",
        "btn_add": "➕ Добавить",
        "btn_add_client": "➕ Добавить клиента",
        "btn_restart": "⟳ Рестарт",
        "btn_stop": "⏹ Стоп",
        "btn_start": "▶️ Запуск",
        "btn_reset_traffic": "⟳ Сброс трафика",
        "btn_disable": "⏸ Отключить",
        "btn_enable": "▶️ Включить",
        "btn_delete": "🗑 Удалить",
        "btn_confirm_delete": "✅ Да, удалить",
        "btn_cancel": "❌ Отмена",
        "btn_to_client": "👤 К клиенту",
        "btn_all_clients": "👥 Все клиенты",
        "no_proxies": "📡 Нет прокси-серверов.",
        "proxies_title": "📡 <b>Прокси-серверы</b>\n",
        "clients_short": "{n} кл.",
        "proxy_not_found": "Прокси не найден.",
        "status_running": "🟢 Работает",
        "status_stopped": "🔴 Остановлен",
        "proxy_detail": (
            "📡 <b>{name}</b>\n"
            "Port: {port}{domain_part} | {backend}\n"
            "{status}\n\n"
            "↑ {up}  ↓ {down}  Σ {total}\n"
            "Лимит: {limit}\n"
            "Клиентов: {clients}"
        ),
        "toast_started": "✅ Запуск инициирован",
        "toast_stopped": "✅ Остановлен",
        "toast_restarted": "✅ Перезапуск инициирован",
        "no_clients": "👥 Нет клиентов.",
        "clients_title": "👥 <b>Клиенты</b>\n",
        "client_not_found": "Клиент не найден.",
        "client_active": "✅ Активен",
        "client_disabled": "⛔ Отключён",
        "expiry_expired": "❌ Истёк",
        "expiry_permanent": "Бессрочно",
        "traffic_telemt": "Трафик: {total} / {limit}{bar}\n↑ {up}  ↓ {down}\n",
        "traffic_official": (
            "Трафик: только общий по прокси (Official C)\n"
            "<i>Поюзерные лимиты и статистика доступны на telemt (Rust)</i>\n"
        ),
        "client_detail": (
            "👤 <b>{name}</b>\n"
            "Статус: {status}\n"
            "{traffic_block}"
            "Срок: {expiry}\n\n"
            "Секрет:\n<code>{secret}</code>\n\n"
            "Ссылка:\n<code>{tg_link}</code>"
        ),
        "toast_enabled": "✅ Включён",
        "toast_disabled": "⏸ Отключён",
        "toast_traffic_reset": "✅ Трафик сброшен",
        "toast_deleted": "✅ Удалён",
        "confirm_delete_client": "🗑 <b>Удалить клиента?</b>\n\nЭто действие необратимо.",
        "fsm_new_client_step1": (
            "➕ <b>Новый клиент</b>\n\n"
            "Шаг 1/{steps} — Введите <b>имя</b> клиента:"
        ),
        "fsm_empty_name": "Имя не может быть пустым. Отправьте текстовое имя:",
        "fsm_long_name": "Имя слишком длинное (максимум 128 символов). Попробуйте ещё раз:",
        "fsm_expired_session": "Сессия устарела. Начните заново через /start.",
        "fsm_expired_session_short": "Сессия устарела. Начните заново.",
        "fsm_step2_traffic": (
            "➕ <b>Новый клиент:</b> {name}\n\n"
            "Шаг 2/3 — Лимит трафика (GB, можно дробное, например 0.5).\n"
            "Введите число или нажмите кнопку:"
        ),
        "fsm_step2_official_expiry": (
            "➕ <b>Новый клиент:</b> {name}\n"
            "<i>Official (C): лимиты трафика по клиентам доступны только на telemt (Rust).</i>\n\n"
            "Шаг 2/2 — Срок действия (дни).\n"
            "Введите число или нажмите кнопку:"
        ),
        "fsm_step3_expiry": (
            "➕ <b>Новый клиент:</b> {name}\n"
            "Лимит: {limit}\n\n"
            "Шаг 3/3 — Срок действия (дни).\n"
            "Введите число или нажмите кнопку:"
        ),
        "fsm_bad_traffic": "Введите неотрицательное число (GB). Например: 5 или 0.5",
        "fsm_bad_expiry": "Введите целое число дней (0–{max_days}). Например: 30",
        "btn_limit_unlimited": "0 — безлимит",
        "btn_expiry_permanent": "0 — бессрочно",
        "btn_days": "{n} дней",
        "unlimited": "безлимит",
        "permanent": "бессрочно",
        "days_value": "{n} дней",
        "client_created": (
            "✅ <b>Клиент создан!</b>\n\n"
            "Имя: <b>{name}</b>\n"
            "Лимит: {limit}\n"
            "Срок: {expiry}\n\n"
            "Секрет:\n<code>{secret}</code>\n\n"
            "Ссылка:\n<code>{tg_link}</code>"
        ),
    },
    "en": {
        "lang_label": "🇬🇧 English",
        "lang_saved": "✅ Language: English",
        "no_access": "⛔ Access denied.",
        "no_access_short": "⛔ Access denied",
        "invalid_request": "Invalid request",
        "error": "❌ Error: {err}",
        "welcome": (
            "🔹 <b>MTProxy Panel Bot</b>\n\n"
            "Manage your MTProto proxy servers\n"
            "directly from Telegram."
        ),
        "btn_proxies": "📡 Proxy Servers",
        "btn_language": "🌐 Language: {lang}",
        "btn_menu": "🔙 Menu",
        "btn_back_list": "🔙 Back to list",
        "btn_back_proxy": "🔙 Back to proxy",
        "btn_back_clients": "🔙 Back to clients",
        "btn_clients": "👥 Clients",
        "btn_add": "➕ Add",
        "btn_add_client": "➕ Add Client",
        "btn_restart": "⟳ Restart",
        "btn_stop": "⏹ Stop",
        "btn_start": "▶️ Start",
        "btn_reset_traffic": "⟳ Reset Traffic",
        "btn_disable": "⏸ Disable",
        "btn_enable": "▶️ Enable",
        "btn_delete": "🗑 Delete",
        "btn_confirm_delete": "✅ Yes, delete",
        "btn_cancel": "❌ Cancel",
        "btn_to_client": "👤 View client",
        "btn_all_clients": "👥 All clients",
        "no_proxies": "📡 No proxy servers configured.",
        "proxies_title": "📡 <b>Proxy Servers</b>\n",
        "clients_short": "{n} cl.",
        "proxy_not_found": "Proxy not found.",
        "status_running": "🟢 Running",
        "status_stopped": "🔴 Stopped",
        "proxy_detail": (
            "📡 <b>{name}</b>\n"
            "Port: {port}{domain_part} | {backend}\n"
            "{status}\n\n"
            "↑ {up}  ↓ {down}  Σ {total}\n"
            "Limit: {limit}\n"
            "Clients: {clients}"
        ),
        "toast_started": "✅ Start initiated",
        "toast_stopped": "✅ Stopped",
        "toast_restarted": "✅ Restart initiated",
        "no_clients": "👥 No clients.",
        "clients_title": "👥 <b>Clients</b>\n",
        "client_not_found": "Client not found.",
        "client_active": "✅ Active",
        "client_disabled": "⛔ Disabled",
        "expiry_expired": "❌ Expired",
        "expiry_permanent": "Permanent",
        "traffic_telemt": "Traffic: {total} / {limit}{bar}\n↑ {up}  ↓ {down}\n",
        "traffic_official": (
            "Traffic: proxy total only (Official C)\n"
            "<i>Per-user stats & limits require telemt (Rust)</i>\n"
        ),
        "client_detail": (
            "👤 <b>{name}</b>\n"
            "Status: {status}\n"
            "{traffic_block}"
            "Expiry: {expiry}\n\n"
            "Secret:\n<code>{secret}</code>\n\n"
            "Link:\n<code>{tg_link}</code>"
        ),
        "toast_enabled": "✅ Enabled",
        "toast_disabled": "⏸ Disabled",
        "toast_traffic_reset": "✅ Traffic reset",
        "toast_deleted": "✅ Deleted",
        "confirm_delete_client": "🗑 <b>Delete this client?</b>\n\nThis action cannot be undone.",
        "fsm_new_client_step1": (
            "➕ <b>New Client</b>\n\n"
            "Step 1/{steps} — Enter client <b>name</b>:"
        ),
        "fsm_empty_name": "Name cannot be empty. Please send a text name:",
        "fsm_long_name": "Name is too long (max 128 characters). Try again:",
        "fsm_expired_session": "Session expired. Please start over with /start.",
        "fsm_expired_session_short": "Session expired. Please start over.",
        "fsm_step2_traffic": (
            "➕ <b>New Client:</b> {name}\n\n"
            "Step 2/3 — Traffic limit (GB, decimals allowed e.g. 0.5).\n"
            "Enter a number or tap a button:"
        ),
        "fsm_step2_official_expiry": (
            "➕ <b>New Client:</b> {name}\n"
            "<i>Official (C): per-user traffic limits are available only on telemt (Rust).</i>\n\n"
            "Step 2/2 — Expiry (days).\n"
            "Enter a number or tap a button:"
        ),
        "fsm_step3_expiry": (
            "➕ <b>New Client:</b> {name}\n"
            "Limit: {limit}\n\n"
            "Step 3/3 — Expiry (days).\n"
            "Enter a number or tap a button:"
        ),
        "fsm_bad_traffic": "Enter a non-negative number (GB). Example: 5 or 0.5",
        "fsm_bad_expiry": "Enter a whole number of days (0–{max_days}). Example: 30",
        "btn_limit_unlimited": "0 — unlimited",
        "btn_expiry_permanent": "0 — permanent",
        "btn_days": "{n} days",
        "unlimited": "unlimited",
        "permanent": "permanent",
        "days_value": "{n} days",
        "client_created": (
            "✅ <b>Client created!</b>\n\n"
            "Name: <b>{name}</b>\n"
            "Limit: {limit}\n"
            "Expiry: {expiry}\n\n"
            "Secret:\n<code>{secret}</code>\n\n"
            "Link:\n<code>{tg_link}</code>"
        ),
    },
    "zh": {
        "lang_label": "🇨🇳 中文",
        "lang_saved": "✅ 语言：中文",
        "no_access": "⛔ 无访问权限。",
        "no_access_short": "⛔ 无访问权限",
        "invalid_request": "无效请求",
        "error": "❌ 错误：{err}",
        "welcome": (
            "🔹 <b>MTProxy Panel Bot</b>\n\n"
            "直接在 Telegram 中管理您的\n"
            "MTProto 代理服务器。"
        ),
        "btn_proxies": "📡 代理服务器",
        "btn_language": "🌐 语言：{lang}",
        "btn_menu": "🔙 主菜单",
        "btn_back_list": "🔙 返回列表",
        "btn_back_proxy": "🔙 返回代理",
        "btn_back_clients": "🔙 返回客户端",
        "btn_clients": "👥 客户端",
        "btn_add": "➕ 添加",
        "btn_add_client": "➕ 添加客户端",
        "btn_restart": "⟳ 重启",
        "btn_stop": "⏹ 停止",
        "btn_start": "▶️ 启动",
        "btn_reset_traffic": "⟳ 重置流量",
        "btn_disable": "⏸ 禁用",
        "btn_enable": "▶️ 启用",
        "btn_delete": "🗑 删除",
        "btn_confirm_delete": "✅ 确认删除",
        "btn_cancel": "❌ 取消",
        "btn_to_client": "👤 查看客户端",
        "btn_all_clients": "👥 所有客户端",
        "no_proxies": "📡 暂无代理服务器。",
        "proxies_title": "📡 <b>代理服务器</b>\n",
        "clients_short": "{n} 个客户端",
        "proxy_not_found": "未找到代理。",
        "status_running": "🟢 运行中",
        "status_stopped": "🔴 已停止",
        "proxy_detail": (
            "📡 <b>{name}</b>\n"
            "端口: {port}{domain_part} | {backend}\n"
            "{status}\n\n"
            "↑ {up}  ↓ {down}  Σ {total}\n"
            "限额: {limit}\n"
            "客户端: {clients}"
        ),
        "toast_started": "✅ 已发起启动",
        "toast_stopped": "✅ 已停止",
        "toast_restarted": "✅ 已发起重启",
        "no_clients": "👥 暂无客户端。",
        "clients_title": "👥 <b>客户端</b>\n",
        "client_not_found": "未找到客户端。",
        "client_active": "✅ 活跃",
        "client_disabled": "⛔ 已禁用",
        "expiry_expired": "❌ 已过期",
        "expiry_permanent": "永久",
        "traffic_telemt": "流量: {total} / {limit}{bar}\n↑ {up}  ↓ {down}\n",
        "traffic_official": (
            "流量: 仅统计代理总流量 (Official C)\n"
            "<i>按用户统计与流量限额需使用 telemt (Rust)</i>\n"
        ),
        "client_detail": (
            "👤 <b>{name}</b>\n"
            "状态: {status}\n"
            "{traffic_block}"
            "到期: {expiry}\n\n"
            "密钥:\n<code>{secret}</code>\n\n"
            "链接:\n<code>{tg_link}</code>"
        ),
        "toast_enabled": "✅ 已启用",
        "toast_disabled": "⏸ 已禁用",
        "toast_traffic_reset": "✅ 流量已重置",
        "toast_deleted": "✅ 已删除",
        "confirm_delete_client": "🗑 <b>确定删除此客户端？</b>\n\n此操作不可恢复。",
        "fsm_new_client_step1": (
            "➕ <b>新建客户端</b>\n\n"
            "步骤 1/{steps} — 请输入客户端<b>名称</b>："
        ),
        "fsm_empty_name": "名称不能为空，请发送文本名称：",
        "fsm_long_name": "名称过长（最多 128 个字符），请重试：",
        "fsm_expired_session": "会话已过期，请发送 /start 重新开始。",
        "fsm_expired_session_short": "会话已过期，请重新开始。",
        "fsm_step2_traffic": (
            "➕ <b>新建客户端：</b> {name}\n\n"
            "步骤 2/3 — 流量限额（GB，支持小数如 0.5）。\n"
            "请输入数字或点击按钮："
        ),
        "fsm_step2_official_expiry": (
            "➕ <b>新建客户端：</b> {name}\n"
            "<i>Official (C)：按用户流量限额仅支持 telemt (Rust)。</i>\n\n"
            "步骤 2/2 — 有效期（天）。\n"
            "请输入数字或点击按钮："
        ),
        "fsm_step3_expiry": (
            "➕ <b>新建客户端：</b> {name}\n"
            "限额: {limit}\n\n"
            "步骤 3/3 — 有效期（天）。\n"
            "请输入数字或点击按钮："
        ),
        "fsm_bad_traffic": "请输入非负数字（GB），例如：5 或 0.5",
        "fsm_bad_expiry": "请输入整数天数（0–{max_days}），例如：30",
        "btn_limit_unlimited": "0 — 无限流量",
        "btn_expiry_permanent": "0 — 永久有效",
        "btn_days": "{n} 天",
        "unlimited": "无限",
        "permanent": "永久",
        "days_value": "{n} 天",
        "client_created": (
            "✅ <b>客户端已创建！</b>\n\n"
            "名称: <b>{name}</b>\n"
            "限额: {limit}\n"
            "有效期: {expiry}\n\n"
            "密钥:\n<code>{secret}</code>\n\n"
            "链接:\n<code>{tg_link}</code>"
        ),
    },
}

_user_langs: dict[int, str] = {}
_loaded = False


def _lang_file() -> Path:
    data_dir = os.environ.get("BOT_DATA_DIR") or os.environ.get("DATA_DIR")
    if data_dir:
        return Path(data_dir) / "bot_langs.json"
    return Path(__file__).resolve().parent.parent / "data" / "bot_langs.json"


def _ensure_loaded() -> None:
    global _loaded
    if _loaded:
        return
    _loaded = True
    path = _lang_file()
    try:
        if path.is_file():
            raw = json.loads(path.read_text(encoding="utf-8"))
            if isinstance(raw, dict):
                for k, v in raw.items():
                    if str(k).isdigit() and v in SUPPORTED_LANGS:
                        _user_langs[int(k)] = str(v)
    except Exception:
        pass


def _persist() -> None:
    path = _lang_file()
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        payload = {str(k): v for k, v in _user_langs.items()}
        tmp = path.with_suffix(".json.tmp")
        tmp.write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")
        os.replace(tmp, path)
    except Exception:
        pass


def reset_lang_cache() -> None:
    """Clear in-memory language cache (for tests)."""
    global _loaded
    _user_langs.clear()
    _loaded = False


def has_lang(user_id: int | None) -> bool:
    if user_id is None:
        return False
    _ensure_loaded()
    return user_id in _user_langs


def get_lang(user_id: int | None) -> str:
    if user_id is None:
        return DEFAULT_LANG
    _ensure_loaded()
    return _user_langs.get(user_id, DEFAULT_LANG)


def set_lang(user_id: int, lang: str) -> str:
    _ensure_loaded()
    chosen = lang if lang in SUPPORTED_LANGS else DEFAULT_LANG
    _user_langs[user_id] = chosen
    _persist()
    return chosen


def t(user_id: int | None, key: str, **params: Any) -> str:
    lang = get_lang(user_id)
    table = TRANSLATIONS.get(lang, TRANSLATIONS[DEFAULT_LANG])
    text = table.get(key) or TRANSLATIONS[DEFAULT_LANG].get(key, key)
    if params:
        return text.format(**params)
    return text
