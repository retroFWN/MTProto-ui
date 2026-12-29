"""Shared helpers for bot handlers."""

from __future__ import annotations

import html
from typing import Any

from aiogram import types
from aiogram.exceptions import TelegramBadRequest
from aiogram.types import InlineKeyboardMarkup

from config import cfg


def is_admin(user_id: int | None) -> bool:
    return user_id is not None and user_id in cfg.admin_ids


def esc(value: Any) -> str:
    """Escape text for Telegram HTML parse_mode."""
    if value is None:
        return ""
    return html.escape(str(value), quote=True)


def format_bytes(b: int | float) -> str:
    value = float(b)
    for unit in ("B", "KB", "MB", "GB", "TB"):
        if abs(value) < 1024:
            if value == int(value):
                return f"{int(value)} {unit}"
            return f"{value:.1f} {unit}"
        value /= 1024
    return f"{value:.1f} PB"


def parse_callback_ints(data: str | None, expected_parts: int) -> list[int] | None:
    """Parse colon-separated callback data like 'cl:1:2' into integer arguments."""
    if not data:
        return None
    parts = data.split(":")
    if len(parts) != expected_parts:
        return None
    try:
        return [int(p) for p in parts[1:]]
    except ValueError:
        return None


async def safe_edit_text(
    message: types.Message | types.InaccessibleMessage | None,
    text: str,
    reply_markup: InlineKeyboardMarkup | None = None,
) -> None:
    """Edit message text safely, ignoring 'message is not modified' errors."""
    if not isinstance(message, types.Message):
        return
    try:
        await message.edit_text(text, reply_markup=reply_markup)
    except TelegramBadRequest as e:
        if "message is not modified" in str(e).lower():
            return
        raise
