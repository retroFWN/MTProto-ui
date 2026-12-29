"""MTProxy Panel Telegram Bot — aiogram v3 with inline keyboards."""

import asyncio
import logging
import sys

from aiogram import Bot, Dispatcher
from aiogram.client.default import DefaultBotProperties
from aiogram.fsm.storage.memory import MemoryStorage

from api import panel
from config import cfg
from handlers import start, proxy, admin

logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(levelname)s] %(message)s")
log = logging.getLogger(__name__)


async def main() -> None:
    if not cfg.bot_token:
        log.error("BOT_BOT_TOKEN is not set; exiting.")
        sys.exit(1)

    bot = Bot(token=cfg.bot_token, default=DefaultBotProperties(parse_mode="HTML"))
    dp = Dispatcher(storage=MemoryStorage())

    dp.include_router(start.router)
    dp.include_router(proxy.router)
    dp.include_router(admin.router)

    log.info("Bot starting (panel: %s)", cfg.panel_url)
    try:
        await dp.start_polling(bot)
    finally:
        await panel.close()
        await bot.session.close()


if __name__ == "__main__":
    try:
        asyncio.run(main())
    except (KeyboardInterrupt, SystemExit):
        pass
