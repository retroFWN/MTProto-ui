"""Proxy list, detail and control via inline keyboards."""

from aiogram import Router, types, F
from aiogram.fsm.context import FSMContext
from aiogram.types import InlineKeyboardMarkup, InlineKeyboardButton

from api import panel
from i18n import t
from utils import esc, format_bytes, is_admin, parse_callback_ints, safe_edit_text

router = Router()


# ── Helpers (reusable render functions) ───────────────────────────────────


async def show_proxy_list(
    message: types.Message | types.InaccessibleMessage | None,
    user_id: int | None = None,
) -> None:
    """Render proxy list into the given message."""
    try:
        proxies = await panel.list_proxies()
    except Exception as e:
        await safe_edit_text(message, t(user_id, "error", err=esc(e)))
        return

    if not proxies:
        kb = InlineKeyboardMarkup(inline_keyboard=[
            [InlineKeyboardButton(text=t(user_id, "btn_menu"), callback_data="menu")],
        ])
        await safe_edit_text(message, t(user_id, "no_proxies"), reply_markup=kb)
        return

    text = t(user_id, "proxies_title")
    buttons = []
    for p in proxies:
        running = p.get("status", {}).get("running", False)
        icon = "🟢" if running else "🔴"
        name = str(p.get("name", "—"))
        port = p.get("port", "?")
        pid = p.get("id")
        clients = p.get("client_count", 0)
        backend = "Rust" if p.get("backend") == "telemt" else "C"
        total = format_bytes(p.get("traffic_up", 0) + p.get("traffic_down", 0))

        text += f"\n{icon} <b>{esc(name)}</b> — :{esc(port)} ({backend})\n"
        text += f"    {total} | {t(user_id, 'clients_short', n=clients)}\n"

        buttons.append([InlineKeyboardButton(
            text=f"{icon} {name} — :{port}",
            callback_data=f"px:{pid}",
        )])

    buttons.append([InlineKeyboardButton(text=t(user_id, "btn_menu"), callback_data="menu")])
    await safe_edit_text(message, text, reply_markup=InlineKeyboardMarkup(inline_keyboard=buttons))


async def show_proxy_detail(
    message: types.Message | types.InaccessibleMessage | None,
    proxy_id: int,
    user_id: int | None = None,
) -> None:
    """Render proxy detail into the given message."""
    try:
        proxies = await panel.list_proxies()
    except Exception as e:
        await safe_edit_text(message, t(user_id, "error", err=esc(e)))
        return

    p = next((x for x in proxies if x.get("id") == proxy_id), None)
    if not p:
        kb = InlineKeyboardMarkup(inline_keyboard=[
            [InlineKeyboardButton(text=t(user_id, "btn_back_list"), callback_data="proxies")],
        ])
        await safe_edit_text(message, t(user_id, "proxy_not_found"), reply_markup=kb)
        return

    running = p.get("status", {}).get("running", False)
    status = t(user_id, "status_running") if running else t(user_id, "status_stopped")
    is_telemt = p.get("backend") == "telemt"
    backend = "Rust" if is_telemt else "C"
    domain_part = f" | {esc(p.get('fake_tls_domain', ''))}" if is_telemt and p.get("fake_tls_domain") else ""
    up = format_bytes(p.get("traffic_up", 0))
    down = format_bytes(p.get("traffic_down", 0))
    total = format_bytes(p.get("traffic_up", 0) + p.get("traffic_down", 0))
    limit = p.get("traffic_total_limit", 0)
    limit_str = format_bytes(limit) if limit > 0 else "∞"
    clients = p.get("client_count", 0)

    text = t(
        user_id,
        "proxy_detail",
        name=esc(p.get("name", "—")),
        port=esc(p.get("port")),
        domain_part=domain_part,
        backend=backend,
        status=status,
        up=up,
        down=down,
        total=total,
        limit=limit_str,
        clients=clients,
    )

    row1 = [
        InlineKeyboardButton(text=t(user_id, "btn_clients"), callback_data=f"clients:{proxy_id}"),
        InlineKeyboardButton(text=t(user_id, "btn_add"), callback_data=f"cl_add:{proxy_id}"),
    ]

    if running:
        row2 = [
            InlineKeyboardButton(text=t(user_id, "btn_restart"), callback_data=f"px_restart:{proxy_id}"),
            InlineKeyboardButton(text=t(user_id, "btn_stop"), callback_data=f"px_stop:{proxy_id}"),
        ]
    else:
        row2 = [
            InlineKeyboardButton(text=t(user_id, "btn_start"), callback_data=f"px_start:{proxy_id}"),
        ]

    row3 = [InlineKeyboardButton(text=t(user_id, "btn_back_list"), callback_data="proxies")]

    kb = InlineKeyboardMarkup(inline_keyboard=[row1, row2, row3])
    await safe_edit_text(message, text, reply_markup=kb)


# ── Callback Handlers ─────────────────────────────────────────────────────


@router.callback_query(F.data == "proxies")
async def cb_proxy_list(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer(t(user_id, "no_access_short"), show_alert=True)
        return
    await state.clear()
    await cq.answer()
    await show_proxy_list(cq.message, user_id)


@router.callback_query(F.data.startswith("px:"))
async def cb_proxy_detail(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer(t(user_id, "no_access_short"), show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 2)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    await state.clear()
    await cq.answer()
    await show_proxy_detail(cq.message, ids[0], user_id)


@router.callback_query(F.data.startswith("px_start:"))
async def cb_proxy_start(cq: types.CallbackQuery) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 2)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    proxy_id = ids[0]
    try:
        await panel.start_proxy(proxy_id)
        await cq.answer(t(user_id, "toast_started"))
    except Exception as e:
        await cq.answer(f"❌ {e}", show_alert=True)
        return
    await show_proxy_detail(cq.message, proxy_id, user_id)


@router.callback_query(F.data.startswith("px_stop:"))
async def cb_proxy_stop(cq: types.CallbackQuery) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 2)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    proxy_id = ids[0]
    try:
        await panel.stop_proxy(proxy_id)
        await cq.answer(t(user_id, "toast_stopped"))
    except Exception as e:
        await cq.answer(f"❌ {e}", show_alert=True)
        return
    await show_proxy_detail(cq.message, proxy_id, user_id)


@router.callback_query(F.data.startswith("px_restart:"))
async def cb_proxy_restart(cq: types.CallbackQuery) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 2)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    proxy_id = ids[0]
    try:
        await panel.restart_proxy(proxy_id)
        await cq.answer(t(user_id, "toast_restarted"))
    except Exception as e:
        await cq.answer(f"❌ {e}", show_alert=True)
        return
    await show_proxy_detail(cq.message, proxy_id, user_id)
