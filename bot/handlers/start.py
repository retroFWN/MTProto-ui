"""Main menu, /start command, and language selection."""

from aiogram import Router, types, F
from aiogram.filters import CommandStart, Command
from aiogram.fsm.context import FSMContext
from aiogram.types import InlineKeyboardMarkup, InlineKeyboardButton

from i18n import CHOOSE_LANG_TEXT, SUPPORTED_LANGS, has_lang, set_lang, t
from utils import is_admin, safe_edit_text

router = Router()


def language_kb() -> InlineKeyboardMarkup:
    return InlineKeyboardMarkup(inline_keyboard=[
        [
            InlineKeyboardButton(text=label, callback_data=f"set_lang:{code}")
            for code, label in SUPPORTED_LANGS.items()
        ],
    ])


def main_menu_kb(user_id: int | None) -> InlineKeyboardMarkup:
    return InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=t(user_id, "btn_proxies"), callback_data="proxies")],
        [InlineKeyboardButton(
            text=t(user_id, "btn_language", lang=t(user_id, "lang_label")),
            callback_data="lang_menu",
        )],
    ])


@router.message(CommandStart())
async def cmd_start(msg: types.Message, state: FSMContext) -> None:
    user_id = msg.from_user.id if msg.from_user else None
    if not is_admin(user_id):
        await msg.answer(t(user_id, "no_access"))
        return
    await state.clear()
    if not has_lang(user_id):
        await msg.answer(CHOOSE_LANG_TEXT, reply_markup=language_kb())
        return
    await msg.answer(t(user_id, "welcome"), reply_markup=main_menu_kb(user_id))


@router.message(Command("lang"))
async def cmd_lang(msg: types.Message, state: FSMContext) -> None:
    user_id = msg.from_user.id if msg.from_user else None
    if not is_admin(user_id):
        await msg.answer(t(user_id, "no_access"))
        return
    await state.clear()
    await msg.answer(CHOOSE_LANG_TEXT, reply_markup=language_kb())


@router.message(Command("help"))
async def cmd_help(msg: types.Message, state: FSMContext) -> None:
    await cmd_start(msg, state)


@router.callback_query(F.data == "lang_menu")
async def cb_lang_menu(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer(t(user_id, "no_access_short"), show_alert=True)
        return
    await state.clear()
    await cq.answer()
    await safe_edit_text(cq.message, CHOOSE_LANG_TEXT, reply_markup=language_kb())


@router.callback_query(F.data.startswith("set_lang:"))
async def cb_set_lang(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id) or user_id is None:
        await cq.answer(t(user_id, "no_access_short"), show_alert=True)
        return
    code = (cq.data or "").split(":", 1)[1] if ":" in (cq.data or "") else ""
    if code not in SUPPORTED_LANGS:
        await cq.answer(t(user_id, "invalid_request"), show_alert=True)
        return

    set_lang(user_id, code)
    await state.clear()
    await cq.answer(t(user_id, "lang_saved"))
    await safe_edit_text(cq.message, t(user_id, "welcome"), reply_markup=main_menu_kb(user_id))


@router.callback_query(F.data == "menu")
async def cb_menu(cq: types.CallbackQuery, state: FSMContext) -> None:
    user_id = cq.from_user.id if cq.from_user else None
    if not is_admin(user_id):
        await cq.answer(t(user_id, "no_access_short"), show_alert=True)
        return
    await state.clear()
    await cq.answer()
    await safe_edit_text(cq.message, t(user_id, "welcome"), reply_markup=main_menu_kb(user_id))
