"""A small client for any OpenAI-compatible API: Ollama, a cloud provider and so on."""

from dataclasses import dataclass

import httpx

MAX_TOKENS = 6000


class ModelUnavailable(Exception):
    """The model server does not answer. The request can be repeated later."""


class ModelError(Exception):
    """The model server refused the request, so repeating it will not help."""


@dataclass
class Answer:
    text: str
    complete: bool  # False if the answer was cut by the length limit
    input_tokens: int
    output_tokens: int


class Model:
    def __init__(self, base_url: str, name: str, api_key: str, reasoning: str,
                 client: httpx.AsyncClient | None = None, context: int = 4096):
        self.name = name
        self.context = context  # tokens of the request and the answer together
        self.reasoning = reasoning
        self.client = client or httpx.AsyncClient(timeout=httpx.Timeout(600, connect=5))
        self.base_url = base_url.rstrip("/")
        self.headers = {"Authorization": f"Bearer {api_key}"} if api_key else {}

    async def ready(self) -> bool:
        """Checks that the server is on and has the model. This does not load the model into the GPU."""
        try:
            response = await self.client.get(f"{self.base_url}/models", headers=self.headers, timeout=3)
            response.raise_for_status()
            return any(model["id"] == self.name for model in response.json()["data"] or [])
        except (httpx.HTTPError, ValueError, KeyError, TypeError):
            return False

    async def complete(self, messages: list[dict], schema: dict, max_tokens: int = MAX_TOKENS) -> Answer:
        body = {
            "model": self.name,
            "messages": messages,
            "max_tokens": max_tokens,
            "temperature": 0.2,
            "response_format": {"type": "json_schema", "json_schema": {"name": "plan", "schema": schema}},
        }
        if self.reasoning:
            body["reasoning_effort"] = self.reasoning
        try:
            response = await self.client.post(f"{self.base_url}/chat/completions", json=body, headers=self.headers)
        except httpx.TransportError as error:
            raise ModelUnavailable(repr(error)) from error
        if response.status_code >= 400:
            raise ModelError(f"status {response.status_code}: {response.text[:300]}")
        data = response.json()
        choice, usage = data["choices"][0], data.get("usage") or {}
        return Answer(
            text=choice["message"].get("content") or "",
            complete=choice.get("finish_reason") != "length",
            input_tokens=usage.get("prompt_tokens", 0),
            output_tokens=usage.get("completion_tokens", 0),
        )
