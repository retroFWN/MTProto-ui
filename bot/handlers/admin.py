"""Client management via inline keyboards + FSM for adding clients."""

from datetime import datetime
import math

from aiogram import Router, types, F
from aiogram.fsm.context import FSMContext
from aiogram.fsm.state import StatesGroup, State
from aiogram.types import InlineKeyboardMarkup, InlineKeyboardButton

from api import panel
from i18n import t
from utils import esc, format_bytes, is_admin, parse_callback_ints, safe_edit_text

router = Router()

MAX_TRAFFIC_GB = 1_000_000.0
MAX_EXPIRY_DAYS = 36500


# ── Helpers (reusable render functions) ───────────────────────────────────


async def show_client_list(
    message: types.Message | types.InaccessibleMessage | None,
    proxy_id: int,
    user_id: int | None = None,
) -> None:
    """Render client list into the given message."""
    try:
        clients = await panel.list_clients(proxy_id)
    except Exception as e:
        await safe_edit_text(message, t(user_id, "error", err=esc(e)))
        return

    if not clients:
        kb = InlineKeyboardMarkup(inline_keyboard=[
            [InlineKeyboardButton(text=t(user_id, "btn_add_client"), callback_data=f"cl_add:{proxy_id}")],
            [InlineKeyboardButton(text=t(user_id, "btn_back_proxy"), callback_data=f"px:{proxy_id}")],
        ])
        await safe_edit_text(message, t(user_id, "no_clients"), reply_markup=kb)
        return

    text = t(user_id, "clients_title")
    buttons = []
    for c in clients:
        icon = "✅" if c.get("enabled") else "⛔"
        name = str(c.get("name", "—"))
        cid = c.get("id")
        is_telemt = c.get("proxy_backend", "telemt") == "telemt"
        if is_telemt:
            total = format_bytes(c.get("traffic_up", 0) + c.get("traffic_down", 0))
            limit = c.get("traffic_limit", 0)
            traffic_str = total
            if limit > 0:
                traffic_str += f" / {format_bytes(limit)}"
            label = f"{icon} {name} — {traffic_str}"
        else:
            label = f"{icon} {name}"

        buttons.append([InlineKeyboardButton(
            text=label,
            callback_data=f"cl:{proxy_id}:{cid}",
        )])

    buttons.append([InlineKeyboardButton(text=t(user_id, "btn_add"), callback_data=f"cl_add:{proxy_id}")])
    buttons.append([InlineKeyboardButton(text=t(user_id, "btn_back_proxy"), callback_data=f"px:{proxy_id}")])

    await safe_edit_text(message, text, reply_markup=InlineKeyboardMarkup(inline_keyboard=buttons))


async def show_client_detail(
    message: types.Message | types.InaccessibleMessage | None,
    proxy_id: int,
    client_id: int,
    user_id: int | None = None,
) -> None:
    """Render client detail into the given message."""
    try:
        clients = await panel.list_clients(proxy_id)
    except Exception as e:
        await safe_edit_text(message, t(user_id, "error", err=esc(e)))
        return

    c = next((x for x in clients if x.get("id") == client_id), None)
    if not c:
        kb = InlineKeyboardMarkup(inline_keyboard=[
            [InlineKeyboardButton(text=t(user_id, "btn_back_clients"), callback_data=f"clients:{proxy_id}")],
        ])
        await safe_edit_text(message, t(user_id, "client_not_found"), reply_markup=kb)
        return

    enabled = c.get("enabled", True)
    status = t(user_id, "client_active") if enabled else t(user_id, "client_disabled")
    is_telemt = c.get("proxy_backend", "telemt") == "telemt"

    expiry = c.get("expiry_time", 0)
    if expiry and expiry > 0:
        now = int(datetime.now().timestamp())
        if expiry < now:
            expiry_str = t(user_id, "expiry_expired")
        else:
            try:
                expiry_str = datetime.fromtimestamp(expiry).strftime("%d.%m.%Y")
            except (OverflowError, OSError, ValueError):
                expiry_str = str(expiry)
    else:
        expiry_str = t(user_id, "expiry_permanent")

    if is_telemt:
        up = format_bytes(c.get("traffic_up", 0))
        down = format_bytes(c.get("traffic_down", 0))
        total_bytes = c.get("traffic_up", 0) + c.get("traffic_down", 0)
        total = format_bytes(total_bytes)
        limit = c.get("traffic_limit", 0)
        limit_str = format_bytes(limit) if limit > 0 else "∞"
        bar = ""
        if limit > 0:
            pct = min(100, round(total_bytes / limit * 100))
            filled = pct // 10
            bar = f"\n{'█' * filled}{'░' * (10 - filled)} {pct}%"
        traffic_block = t(
            user_id, "traffic_telemt", total=total, limit=limit_str, bar=bar, up=up, down=down
        )
    else:
        traffic_block = t(user_id, "traffic_official")

    secret = esc(c.get("secret", "—"))
    tg_link = esc(c.get("tg_link", ""))

    text = t(
        user_id,
        "client_detail",
        name=esc(c.get("name", "—")),
        status=status,
        traffic_block=traffic_block,
        expiry=expiry_str,
        secret=secret,
        tg_link=tg_link,
    )

    toggle_text = t(user_id, "btn_disable") if enabled else t(user_id, "btn_enable")
    toggle_data = f"cl_toggle:{proxy_id}:{client_id}"

    rows: list[list[InlineKeyboardButton]] = []
    if is_telemt:
        rows.append([
            InlineKeyboardButton(text=t(user_id, "btn_reset_traffic"), callback_data=f"cl_reset:{proxy_id}:{client_id}"),
        ])
    rows.extend([
        [
            InlineKeyboardButton(text=toggle_text, callback_data=toggle_data),
            InlineKeyboardButton(text=t(user_id, "btn_delete"), callback_data=f"cl_del:{proxy_id}:{client_id}"),
        ],
        [InlineKeyboardButton(text=t(user_id, "btn_back_clients"), callback_data=f"clients:{proxy_id}")],
    ])
    kb = InlineKeyboardMarkup(inline_keyboard=rows)

    await safe_edit_text(message, text, reply_markup=kb)


def _format_gb(user_id: int | None, value: float) -> str:
    if value <= 0:
        return t(user_id, "unlimited")
    if value == int(value):
        return f"{int(value)} GB"
    return f"{value:g} GB"


def _expiry_kb(user_id: int | None, proxy_id: int) -> InlineKeyboardMarkup:
    return InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=t(user_id, "btn_expiry_permanent"), callback_data="fsm_expiry:0")],
        [
            InlineKeyboardButton(text=t(user_id, "btn_days", n=30), callback_data="fsm_expiry:30"),
            InlineKeyboardButton(text=t(user_id, "btn_days", n=90), callback_data="fsm_expiry:90"),
        ],
        [InlineKeyboardButton(text=t(user_id, "btn_cancel"), callback_data=f"px:{proxy_id}")],
    ])


# ── Callback Handlers ─────────────────────────────────────────────────────


@router.callback_query(F.data.startswith("clients:"))
async def cb_client_list(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 2)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    await state.clear()
    await cq.answer()
    await show_client_list(cq.message, ids[0], user_id)


@router.callback_query(F.data.regexp(r"^cl:\d+:\d+$"))
async def cb_client_detail(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 3)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    await state.clear()
    await cq.answer()
    await show_client_detail(cq.message, ids[0], ids[1], user_id)


# ── Client Actions ────────────────────────────────────────────────────────


@router.callback_query(F.data.startswith("cl_toggle:"))
async def cb_client_toggle(cq: types.CallbackQuery) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return

    ids = parse_callback_ints(cq.data, 3)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    proxy_id, client_id = ids

    try:
        clients = await panel.list_clients(proxy_id)
        c = next((x for x in clients if x.get("id") == client_id), None)
        if not c:
            await cq.answer(t(user_id, "client_not_found"), show_alert=True)
            return
        new_state = not c.get("enabled", True)
        await panel.update_client(proxy_id, client_id, enabled=new_state)
        await cq.answer(t(user_id, "toast_enabled") if new_state else t(user_id, "toast_disabled"))
    except Exception as e:
        await cq.answer(f"❌ {e}", show_alert=True)
        return

    await show_client_detail(cq.message, proxy_id, client_id, user_id)


@router.callback_query(F.data.startswith("cl_reset:"))
async def cb_client_reset(cq: types.CallbackQuery) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return

    ids = parse_callback_ints(cq.data, 3)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    proxy_id, client_id = ids

    try:
        await panel.reset_traffic(proxy_id, client_id)
        await cq.answer(t(user_id, "toast_traffic_reset"))
    except Exception as e:
        await cq.answer(f"❌ {e}", show_alert=True)
        return

    await show_client_detail(cq.message, proxy_id, client_id, user_id)


@router.callback_query(F.data.startswith("cl_del:"))
async def cb_client_delete_confirm(cq: types.CallbackQuery) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 3)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    proxy_id, client_id = ids
    await cq.answer()

    kb = InlineKeyboardMarkup(inline_keyboard=[
        [
            InlineKeyboardButton(text=t(user_id, "btn_confirm_delete"), callback_data=f"cl_delok:{proxy_id}:{client_id}"),
            InlineKeyboardButton(text=t(user_id, "btn_cancel"), callback_data=f"cl:{proxy_id}:{client_id}"),
        ],
    ])
    await safe_edit_text(
        cq.message,
        t(user_id, "confirm_delete_client"),
        reply_markup=kb,
    )


@router.callback_query(F.data.startswith("cl_delok:"))
async def cb_client_delete(cq: types.CallbackQuery) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return

    ids = parse_callback_ints(cq.data, 3)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    proxy_id, client_id = ids

    try:
        await panel.delete_client(proxy_id, client_id)
        await cq.answer(t(user_id, "toast_deleted"))
    except Exception as e:
        await cq.answer(f"❌ {e}", show_alert=True)
        return

    await show_client_list(cq.message, proxy_id, user_id)


# ── Add Client (FSM) ─────────────────────────────────────────────────────


class AddClient(StatesGroup):
    name = State()
    traffic_limit = State()
    expiry_days = State()


@router.callback_query(F.data.startswith("cl_add:"))
async def cb_add_client_start(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer("⛔", show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 2)
    if not ids or not isinstance(cq.message, types.Message):
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    proxy_id = ids[0]
    await cq.answer()

    backend = "telemt"
    try:
        proxies = await panel.list_proxies()
        p = next((x for x in proxies if x.get("id") == proxy_id), None)
        if p and p.get("backend"):
            backend = str(p["backend"])
    except Exception:
        pass

    await state.set_state(AddClient.name)
    await state.update_data(proxy_id=proxy_id, msg_id=cq.message.message_id, proxy_backend=backend)

    total_steps = 3 if backend == "telemt" else 2
    kb = InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=t(user_id, "btn_cancel"), callback_data=f"px:{proxy_id}")],
    ])
    await safe_edit_text(
        cq.message,
        t(user_id, "fsm_new_client_step1", steps=total_steps),
        reply_markup=kb,
    )


@router.message(AddClient.name)
async def fsm_name(msg: types.Message, state: FSMContext) -> None:
    user_id = msg.from_user.id if msg.from_user else None
    if not is_admin(user_id):
        return

    if not msg.text or not msg.text.strip():
        await msg.answer(t(user_id, "fsm_empty_name"))
        return

    name = msg.text.strip()
    if len(name) > 128:
        await msg.answer(t(user_id, "fsm_long_name"))
        return

    data = await state.get_data()
    if "proxy_id" not in data:
        await state.clear()
        await msg.answer(t(user_id, "fsm_expired_session"))
        return

    backend = data.get("proxy_backend", "telemt")
    await state.update_data(name=name)

    try:
        await msg.delete()
    except Exception:
        pass

    proxy_id = data["proxy_id"]
    if backend != "telemt":
        await state.update_data(traffic_limit=0.0)
        await state.set_state(AddClient.expiry_days)
        kb = _expiry_kb(user_id, proxy_id)
        prompt = t(user_id, "fsm_step2_official_expiry", name=esc(name))
    else:
        await state.set_state(AddClient.traffic_limit)
        kb = InlineKeyboardMarkup(inline_keyboard=[
            [InlineKeyboardButton(text=t(user_id, "btn_limit_unlimited"), callback_data="fsm_limit:0")],
            [InlineKeyboardButton(text=t(user_id, "btn_cancel"), callback_data=f"px:{proxy_id}")],
        ])
        prompt = t(user_id, "fsm_step2_traffic", name=esc(name))

    msg_id = data.get("msg_id")
    if msg_id and msg.bot:
        try:
            await msg.bot.edit_message_text(
                prompt,
                chat_id=msg.chat.id,
                message_id=msg_id,
                reply_markup=kb,
            )
            return
        except Exception:
            pass
    await msg.answer(prompt, reply_markup=kb)


@router.callback_query(F.data.startswith("fsm_limit:"))
async def fsm_limit_btn(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer(t(user_id, "no_access_short"), show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 2)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    data = await state.get_data()
    if "proxy_id" not in data or "name" not in data:
        await state.clear()
        await cq.answer(t(user_id, "fsm_expired_session_short"), show_alert=True)
        return

    await cq.answer()
    value = float(max(0, ids[0]))
    await state.update_data(traffic_limit=value)
    await state.set_state(AddClient.expiry_days)

    proxy_id = data["proxy_id"]
    await safe_edit_text(
        cq.message,
        t(user_id, "fsm_step3_expiry", name=esc(data["name"]), limit=_format_gb(user_id, value)),
        reply_markup=_expiry_kb(user_id, proxy_id),
    )


@router.message(AddClient.traffic_limit)
async def fsm_traffic(msg: types.Message, state: FSMContext) -> None:
    user_id = msg.from_user.id if msg.from_user else None
    if not is_admin(user_id):
        return

    if not msg.text:
        await msg.answer(t(user_id, "fsm_bad_traffic"))
        return

    raw = msg.text.strip().replace(",", ".")
    try:
        value = float(raw)
        if not math.isfinite(value) or value < 0 or value > MAX_TRAFFIC_GB:
            raise ValueError("out of range")
    except ValueError:
        await msg.answer(t(user_id, "fsm_bad_traffic"))
        return

    data = await state.get_data()
    if "proxy_id" not in data or "name" not in data:
        await state.clear()
        await msg.answer(t(user_id, "fsm_expired_session"))
        return

    try:
        await msg.delete()
    except Exception:
        pass

    await state.update_data(traffic_limit=value)
    await state.set_state(AddClient.expiry_days)

    proxy_id = data["proxy_id"]
    kb = _expiry_kb(user_id, proxy_id)
    prompt = t(user_id, "fsm_step3_expiry", name=esc(data["name"]), limit=_format_gb(user_id, value))
    msg_id = data.get("msg_id")
    if msg_id and msg.bot:
        try:
            await msg.bot.edit_message_text(
                prompt,
                chat_id=msg.chat.id,
                message_id=msg_id,
                reply_markup=kb,
            )
            return
        except Exception:
            pass
    await msg.answer(prompt, reply_markup=kb)


@router.callback_query(F.data.startswith("fsm_expiry:"))
async def fsm_expiry_btn(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer(t(user_id, "no_access_short"), show_alert=True)
        return
    ids = parse_callback_ints(cq.data, 2)
    if not ids:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return
    data = await state.get_data()
    if "proxy_id" not in data or "name" not in data:
        await state.clear()
        await cq.answer(t(user_id, "fsm_expired_session_short"), show_alert=True)
        return

    await cq.answer()
    value = min(MAX_EXPIRY_DAYS, max(0, ids[0]))
    await state.clear()
    await _create_client(cq.message, data, value, user_id=user_id)


@router.message(AddClient.expiry_days)
async def fsm_expiry(msg: types.Message, state: FSMContext) -> None:
    user_id = msg.from_user.id if msg.from_user else None
    if not is_admin(user_id):
        return

    if not msg.text:
        await msg.answer(t(user_id, "fsm_bad_expiry", max_days=MAX_EXPIRY_DAYS))
        return

    try:
        value = int(msg.text.strip())
        if value < 0 or value > MAX_EXPIRY_DAYS:
            raise ValueError("out of range")
    except ValueError:
        await msg.answer(t(user_id, "fsm_bad_expiry", max_days=MAX_EXPIRY_DAYS))
        return

    data = await state.get_data()
    if "proxy_id" not in data or "name" not in data:
        await state.clear()
        await msg.answer(t(user_id, "fsm_expired_session"))
        return

    try:
        await msg.delete()
    except Exception:
        pass

    await state.clear()
    await _create_client(msg, data, value, edit_msg_id=data.get("msg_id"), user_id=user_id)


async def _create_client(
    msg_or_target: types.Message | types.InaccessibleMessage | None,
    data: dict,
    expiry_days: int,
    edit_msg_id: int | None = None,
    user_id: int | None = None,
) -> None:
    proxy_id = data["proxy_id"]
    name = data["name"]
    traffic_gb = float(data.get("traffic_limit", 0))
    traffic_bytes = round(traffic_gb * 1024 * 1024 * 1024) if traffic_gb > 0 else 0

    try:
        result = await panel.create_client(proxy_id, name, traffic_bytes, expiry_days)
    except Exception as e:
        kb = InlineKeyboardMarkup(inline_keyboard=[
            [InlineKeyboardButton(text=t(user_id, "btn_back_proxy"), callback_data=f"px:{proxy_id}")],
        ])
        text = t(user_id, "error", err=esc(e))
        if edit_msg_id and isinstance(msg_or_target, types.Message) and msg_or_target.bot:
            try:
                await msg_or_target.bot.edit_message_text(
                    text, chat_id=msg_or_target.chat.id,
                    message_id=edit_msg_id, reply_markup=kb,
                )
                return
            except Exception:
                pass
        if isinstance(msg_or_target, types.Message):
            try:
                await safe_edit_text(msg_or_target, text, reply_markup=kb)
            except Exception:
                await msg_or_target.answer(text, reply_markup=kb)
        return

    secret = esc(result.get("secret", "—"))
    tg_link = esc(result.get("tg_link", ""))
    cid = result.get("id")
    limit_str = _format_gb(user_id, traffic_gb)
    expiry_str = t(user_id, "days_value", n=expiry_days) if expiry_days > 0 else t(user_id, "permanent")

    text = t(
        user_id,
        "client_created",
        name=esc(name),
        limit=limit_str,
        expiry=expiry_str,
        secret=secret,
        tg_link=tg_link,
    )

    kb = InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=t(user_id, "btn_to_client"), callback_data=f"cl:{proxy_id}:{cid}")],
        [InlineKeyboardButton(text=t(user_id, "btn_all_clients"), callback_data=f"clients:{proxy_id}")],
    ])

    if edit_msg_id and isinstance(msg_or_target, types.Message) and msg_or_target.bot:
        try:
            await msg_or_target.bot.edit_message_text(
                text, chat_id=msg_or_target.chat.id,
                message_id=edit_msg_id, reply_markup=kb,
            )
            return
        except Exception:
            pass

    if isinstance(msg_or_target, types.Message):
        try:
            await safe_edit_text(msg_or_target, text, reply_markup=kb)
        except Exception:
            await msg_or_target.answer(text, reply_markup=kb)
