"""Main menu and /start command."""

from aiogram import Router, types, F
from aiogram.filters import CommandStart, Command
from aiogram.fsm.context import FSMContext
from aiogram.types import InlineKeyboardMarkup, InlineKeyboardButton

from utils import is_admin, safe_edit_text

router = Router()


def main_menu_kb() -> InlineKeyboardMarkup:
    return InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text="📡 Прокси-серверы", callback_data="proxies")],
    ])


WELCOME = (
    "🔹 <b>MTProxy Panel Bot</b>\n\n"
    "Управление MTProto прокси-серверами\n"
    "прямо из Telegram."
)


@router.message(CommandStart())
async def cmd_start(msg: types.Message, state: FSMContext) -> None:
    user_id = msg.from_user.id if msg.from_user else None
    if not is_admin(user_id):
        await msg.answer("⛔ Нет доступа.")
        return
    await state.clear()
    await msg.answer(WELCOME, reply_markup=main_menu_kb())


@router.message(Command("help"))
async def cmd_help(msg: types.Message, state: FSMContext) -> None:
    await cmd_start(msg, state)


@router.callback_query(F.data == "menu")
async def cb_menu(cq: types.CallbackQuery, state: FSMContext) -> None:
    if not is_admin(cq.from_user.id if cq.from_user else None):
        await cq.answer("⛔ Нет доступа", show_alert=True)
        return
    await state.clear()
    await cq.answer()
    await safe_edit_text(cq.message, WELCOME, reply_markup=main_menu_kb())
