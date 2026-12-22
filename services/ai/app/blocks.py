"""Turns a plan into blocks with the plan builder of the API, so the service checks what users get."""

import asyncio
import json
from dataclasses import dataclass, field

COMMAND = "plan-blocks"  # services/api/cmd/blocks, the Dockerfile puts it here
MAX_PROBLEMS = 3  # the context of local models is small


@dataclass
class Built:
    preview: dict | None = None  # None if the plan cannot be built
    problems: list[str] = field(default_factory=list)

    def explain(self) -> str:
        """What the model should fix, in one line."""
        text = " ".join(self.problems[:MAX_PROBLEMS])
        if len(self.problems) > MAX_PROBLEMS:
            text += f" And {len(self.problems) - MAX_PROBLEMS} more."
        if self.preview:
            text += " Move them so they stand on the ground or touch other parts."
        return text


async def build(plan: dict) -> Built:
    process = await asyncio.create_subprocess_exec(
        COMMAND, stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE,
    )
    out, err = await process.communicate(json.dumps(plan).encode())
    if process.returncode:
        return Built(problems=[f"The plan cannot be built: {err.decode().strip()[:300]}."])
    data = json.loads(out)
    return Built(data["preview"], data["problems"] or [])
