"""Turns a user request into a build plan. The API turns the plan into blocks."""

import json
import logging
import subprocess
import time
from dataclasses import dataclass, field
from pathlib import Path

from jsonschema import Draft202012Validator
from jsonschema.exceptions import best_match

from . import library
from .blocks import build
from .llm import MAX_TOKENS, Model

log = logging.getLogger(__name__)

MAX_ATTEMPTS = 3
MIN_ANSWER = 300  # tokens, a smaller limit cuts even simple plans
LOG_ANSWER = 2000  # characters of a rejected answer kept in the log
CONTRACTS = Path(__file__).parents[3] / "contracts"
SCHEMA = json.loads((CONTRACTS / "plan.schema.json").read_text("utf-8"))
EXAMPLES = json.loads((CONTRACTS / "plan.examples.json").read_text("utf-8"))
PART_TYPES = [part["$ref"].rsplit("/", 1)[1] for part in SCHEMA["properties"]["parts"]["items"]["anyOf"]]

# What the model sees. $schema, title and description are for people.
MODEL_SCHEMA = {key: SCHEMA[key] for key in ("type", "properties", "required", "additionalProperties", "$defs")}
TEMPLATE = {"$ref": "#/$defs/template"}


def model_schema(found: list[dict]) -> dict:
    """Without saved builds that fit, the model gets no template part: it would guess names."""
    if found:
        return MODEL_SCHEMA
    parts = MODEL_SCHEMA["properties"]["parts"]
    items = {"anyOf": [ref for ref in parts["items"]["anyOf"] if ref != TEMPLATE]}
    defs = {key: value for key, value in MODEL_SCHEMA["$defs"].items() if key != "template"}
    return MODEL_SCHEMA | {"properties": MODEL_SCHEMA["properties"] | {"parts": parts | {"items": items}}, "$defs": defs}


def find_saved(prompt: str, previous: dict | None) -> list[dict]:
    """Saved builds for the request. A change like "make it higher" is found by the previous request."""
    try:
        return library.find(f"{prompt} {previous['prompt'] if previous else ''}")
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        log.warning("the library is not available: %s", error)
        return []

SYSTEM = f"""You design Minecraft builds. Answer with one JSON build plan, nothing else.

Coordinates are [x, y, z] in blocks, integers from 0 to 63. y goes up, the ground is y=0. North is -z, south is +z, east is +x, west is -x.
Shapes are drawn over the previous ones, use the block "air" to cut openings in them. Ready objects are always drawn last, so shapes cannot change them.

Ready objects. Always use them for houses, trees, fountains, towers and bridges, never make those from shapes:
- house: a complete house with a floor, walls, windows, a door, ceilings and a gable roof. at is the corner with the smallest x and z, at floor level. width goes along x, depth along z. floors is the number of storeys, 4 blocks each. The roof adds half of the shorter side to the height. facing is the side with the door. wing left or right makes an L-shaped corner house, it needs a width and a depth of at least 11. Nothing has to be added to it.
- tree: at is the bottom of the trunk. shape is round (oak, birch), wide (cherry, acacia) or cone (spruce). height is the whole tree. trunkRadius 0 is one block thick, 1 is three blocks, 2 is five blocks. crownRadius is about a third of the height.
- fountain: a round pool with smaller bowls above it, already full of water. at is the middle of the bottom. block is the main material, trim is for rims and the pillar.
- tower: any round or square tower with floors, windows, a door and a ladder. at is the middle of the bottom. height includes the roof and is at least 4 times the radius. top is pointed (a cone or a pyramid) or battlements (castles). trim is for the rows between floors.
- bridge: an arched bridge with rails. at is the corner with the smallest x and z. length goes along x or z, see along. height is the middle of the arch, about a quarter of the length. block is for the arch, deck is the road, a wooden bridge has planks in both.
- ground: one flat layer of grass, paving or water around the other parts. Usually it is not needed. For a river use the block water.

Shapes for everything else:
- box: filled between two opposite corners, both inclusive. hollow=true leaves only the walls, floor and ceiling.
- line: from one point to another. radius 0 is one block thick, 1 is three blocks. Good for trunks, branches, beams and pillars.
- sphere: radius is horizontal, radiusY is vertical. Good for tree crowns and domes.
- cylinder: center is the middle of the bottom. topRadius differs from radius for cones.
- roof: only for buildings made of shapes. Gable roof over the rectangle between from and to, y is its lowest layer. Make it one block wider than the walls, right above them.
- door: only for buildings made of shapes. at is the lower half. It replaces a wall block one block above the floor.

Rules:
- Build only what the user asks for, at a realistic size: a tree is 8-20 blocks high, a small house is about 9x7 with one floor. If one object is enough, one part is enough.
- Parts must touch each other. Nothing floats in the air.
- Keep objects away from each other: a crown is wide, a roof is one block wider than its house.
- Use at most 25 parts and several matching materials.
- Walls, floors and trims are full blocks. Use only these blocks: {", ".join(SCHEMA["$defs"]["block"]["enum"])}.
- Roofs: {", ".join(SCHEMA["$defs"]["stairs"]["enum"])}."""


@dataclass
class Result:
    plan: dict | None = None
    error: str = ""
    attempts: int = 0
    input_tokens: int = 0
    output_tokens: int = 0
    # One entry for every answer of the model, to find out later why a build failed or cost much.
    log: list[dict] = field(default_factory=list)


def compact(plan: dict) -> str:
    return json.dumps(plan, separators=(",", ":"), ensure_ascii=False)


def build_messages(prompt: str, previous: dict | None, found: list[dict] = ()) -> list[dict]:
    messages = [{"role": "system", "content": SYSTEM + library.prompt_section(found)}]
    examples = [(e["prompt"], e["plan"]) for e in EXAMPLES]
    if found:
        examples.append(library.example(found[0]))
    for request, plan in examples:
        messages += [
            {"role": "user", "content": request},
            {"role": "assistant", "content": compact(plan)},
        ]
    if previous:
        messages += [
            {"role": "user", "content": previous["prompt"]},
            {"role": "assistant", "content": compact(previous["plan"])},
            {"role": "user", "content": f"{prompt}\n\nIf this changes the previous build, return the whole new plan."},
        ]
    else:
        messages.append({"role": "user", "content": prompt})
    return messages


def find_problem(text: str) -> tuple[dict | None, str]:
    """Returns the plan or what is wrong with it. Not every server follows the schema strictly."""
    try:
        plan = json.loads(text)
    except ValueError as error:
        return None, f"The answer is not valid JSON: {error}"
    parts = plan.get("parts") if isinstance(plan, dict) else None
    if isinstance(parts, list):
        # The general error only says that no part type fits, so look at the type that was meant.
        for number, part in enumerate(parts, 1):
            kind = part.get("type") if isinstance(part, dict) else None
            if kind not in PART_TYPES:
                return None, f"Part {number} has an unknown type."
            validator = Draft202012Validator({"$ref": f"#/$defs/{kind}", "$defs": SCHEMA["$defs"]})
            if error := best_match(validator.iter_errors(part)):
                return None, f"Part {number} ({kind}), {error.json_path}: {error.message[:200]}"
    if error := best_match(Draft202012Validator(SCHEMA).iter_errors(plan)):
        return None, f"{error.json_path}: {error.message[:200]}"
    return plan, ""


async def generate(model: Model, prompt: str, previous: dict | None,
                   budget: int | None = None, result: Result | None = None) -> Result:
    found = find_saved(prompt, previous)
    schema = model_schema(found)
    messages = build_messages(prompt, previous, found)
    result = result or Result()
    # A plan with floating parts is still better than no build at all.
    usable = None
    for attempt in range(1, MAX_ATTEMPTS + 1):
        estimate = 0
        size = len(json.dumps(messages, ensure_ascii=False).encode())
        # This guess of the input is low on purpose, so that a good answer is not cut while it still fits.
        limit = min(MAX_TOKENS, model.context - size // 4)
        if limit < MIN_ANSWER:
            # Ollama would silently drop the beginning of the request.
            result.error = "This is too long for the model. Write a shorter request or start a new chat."
            break
        if budget is not None:
            # This guess is high: examples, chat history, correction text and chat template overhead.
            estimate = (size + 2) // 3 + 256
            remaining = budget - result.input_tokens - result.output_tokens
            limit = min(limit, remaining - estimate)
            if limit <= 0:
                result.error = "Not enough tokens"
                break
        started = time.monotonic()
        answer = await model.complete(messages, schema, max_tokens=limit)
        result.attempts = attempt
        # Missing usage must not let retries reuse the entire reservation.
        entry = {
            "seconds": round(time.monotonic() - started, 1),
            "inputTokens": answer.input_tokens or estimate,
            "outputTokens": answer.output_tokens or (len(answer.text.encode()) + 2) // 3,
            "problem": "",
        }
        result.log.append(entry)
        result.input_tokens += entry["inputTokens"]
        result.output_tokens += entry["outputTokens"]
        if answer.complete:
            plan, problem = find_problem(answer.text)
            if plan:
                built = await build(plan)
                if built.preview and not built.problems:
                    result.plan = plan
                    return result
                if built.preview:
                    usable = plan
                problem = built.explain()
        else:
            problem = "The answer is too long. Use fewer parts."
        entry |= {"problem": problem, "answer": answer.text[:LOG_ANSWER]}
        log.warning("attempt %d failed: %s", attempt, problem)
        # Only the last mistake is kept: the context of local models is small.
        messages = build_messages(prompt, previous, found)
        messages[-1]["content"] += f"\n\nYour last answer was rejected: {problem}"
    else:
        result.error = "The model could not make a correct plan. Try to describe the build in another way."
    if usable:
        result.plan, result.error = usable, ""
    return result
