import asyncio
import contextlib
import logging
import os
import signal

from .llm import Model
from .worker import Worker


async def main() -> None:
    model = Model(
        base_url=os.environ["LLM_BASE_URL"],
        name=os.environ["LLM_MODEL"],
        api_key=os.environ.get("LLM_API_KEY", ""),
        reasoning=os.environ.get("LLM_REASONING", ""),
        context=int(os.environ.get("LLM_CONTEXT") or 4096),
    )
    task = asyncio.create_task(Worker(os.environ["RABBITMQ_URL"], model).run())
    with contextlib.suppress(NotImplementedError):  # Windows
        asyncio.get_running_loop().add_signal_handler(signal.SIGTERM, task.cancel)
    with contextlib.suppress(asyncio.CancelledError):
        await task


logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
logging.getLogger("httpx").setLevel(logging.WARNING)
asyncio.run(main())
