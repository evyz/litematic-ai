"""Takes one request at a time from RabbitMQ and answers with a build plan."""

import asyncio
import json
import logging
import time
from collections import deque

import aio_pika
from aio_pika.abc import AbstractIncomingMessage

from .generate import Result, generate
from .llm import Model, ModelError, ModelUnavailable

log = logging.getLogger(__name__)

REQUESTS = "generation.requests"
RESULTS = "generation.results"
CANCELS = "generation.cancel"

TIME_LIMIT = 600  # seconds, the API gives up after 15 minutes
CHECK_MODEL_EVERY = 5
RETRY_AFTER = 3


class Worker:
    def __init__(self, url: str, model: Model):
        self.url = url
        self.model = model
        self.job: asyncio.Task | None = None
        self.job_id = ""
        # A cancel message may come before its request.
        self.canceled: deque[str] = deque(maxlen=100)
        self.consumer_tag: str | None = None

    async def run(self) -> None:
        was_ok = True
        while True:
            try:
                connection = await aio_pika.connect(self.url)
                async with connection:
                    was_ok = True
                    await self.session(connection)
            except (aio_pika.exceptions.AMQPError, OSError) as error:
                if was_ok:
                    log.warning("RabbitMQ is not ready, trying again: %r", error)
                was_ok = False
            finally:
                self.consumer_tag = None
                if self.job:
                    self.job.cancel()
            await asyncio.sleep(RETRY_AFTER)

    async def session(self, connection: aio_pika.abc.AbstractConnection) -> None:
        self.channel = await connection.channel()
        await self.channel.set_qos(prefetch_count=1)
        # The API declares the queues. If it has not started yet, this fails and we try again.
        self.requests = await self.channel.get_queue(REQUESTS)
        cancels = await self.channel.declare_queue(exclusive=True)
        await cancels.bind(await self.channel.get_exchange(CANCELS))
        await cancels.consume(self.on_cancel, no_ack=True)
        log.info("connected to RabbitMQ")

        # The API sees a consumer only while the model is ready. Otherwise requests stay in its queue.
        while not connection.is_closed and not self.channel.is_closed:
            ready = await self.model.ready()
            if ready and not self.consumer_tag:
                log.info("model %s is ready", self.model.name)
                self.consumer_tag = await self.requests.consume(self.on_request)
            elif not ready and self.consumer_tag and not self.job:
                await self.pause()
            await asyncio.sleep(CHECK_MODEL_EVERY)

    async def pause(self) -> None:
        log.warning("model %s is not available, waiting for it", self.model.name)
        tag, self.consumer_tag = self.consumer_tag, None
        if tag:
            await self.requests.cancel(tag)

    async def on_cancel(self, message: AbstractIncomingMessage) -> None:
        job_id = json.loads(message.body)["id"]
        self.canceled.append(job_id)
        if self.job and self.job_id == job_id:
            self.job.cancel()  # closes the connection to the model server, and it stops too

    async def on_request(self, message: AbstractIncomingMessage) -> None:
        request = json.loads(message.body)
        self.job_id = request["id"]
        if self.job_id in self.canceled:
            await message.ack()
            return
        started = time.monotonic()
        self.job = asyncio.create_task(self.answer(request))
        try:
            answer = await self.job
        except asyncio.CancelledError:
            if self.job_id not in self.canceled:
                raise  # the service is stopping, RabbitMQ will give the request to the next one
            log.info("%s canceled", self.job_id)
            await message.ack()
            return
        except ModelUnavailable:
            # Not an error of the request: it waits until the model is back.
            await self.pause()
            await message.nack(requeue=True)
            return
        finally:
            self.job = None
        log.info(
            "%s %s in %.1f s, %d attempts, %d + %d tokens", self.job_id, "failed" if answer["error"] else "done",
            time.monotonic() - started, answer["attempts"], answer["inputTokens"], answer["outputTokens"],
        )
        body = json.dumps(answer, ensure_ascii=False).encode()
        await self.channel.default_exchange.publish(
            aio_pika.Message(body, content_type="application/json", delivery_mode=aio_pika.DeliveryMode.PERSISTENT),
            routing_key=RESULTS,
        )
        # Only now: if the service stops before this line, the request is done again and not lost.
        await message.ack()

    async def answer(self, request: dict) -> dict:
        answer = {
            "id": request["id"], "plan": None, "error": "", "model": self.model.name,
            "attempts": 0, "inputTokens": 0, "outputTokens": 0, "log": [],
        }
        result = Result()
        try:
            async with asyncio.timeout(TIME_LIMIT):
                await generate(self.model, request["prompt"], request.get("previous"), request["budget"], result)
        except TimeoutError:
            answer["error"] = "The model was too slow"
        except ModelUnavailable:
            if not result.attempts:
                raise
            answer["error"] = "The model became unavailable"
        except ModelError as error:
            log.error("model error: %s", error)
            answer["error"] = "The model server returned an error"
        except Exception:
            log.exception("generation failed")
            answer["error"] = "The AI service has failed"
        finally:
            answer.update(
                plan=result.plan, error=answer["error"] or result.error, attempts=result.attempts,
                inputTokens=result.input_tokens, outputTokens=result.output_tokens, log=result.log,
            )
        return answer
