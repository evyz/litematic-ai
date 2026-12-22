"""Saved builds the model may place whole instead of drawing them (RAG over services/api/internal/library).

The builds are found by the words of the request. Only the best ones go into the prompt: the context of local
models is small, and a long list makes them pick a saved build where shapes would fit better.
"""

import json
import math
import re
import subprocess
from functools import cache

from .blocks import COMMAND

MAX_FOUND = 3
# Two words must share this many letters from the start, and differ in at most two at the end:
# tower, towers; стена, стену; крепостная, крепостную.
MIN_COMMON = 4


@cache
def entries() -> list[dict]:
    """The library, as the plan builder sees it."""
    out = subprocess.run([COMMAND, "library"], capture_output=True, check=True, timeout=30)
    return json.loads(out.stdout)


def words(text: str) -> set[str]:
    return set(re.findall(r"\w+", text.lower()))


def similar(a: str, b: str) -> bool:
    """The same word in another form, without a dictionary for every language."""
    if a == b:
        return True
    common = 0
    for x, y in zip(a, b):
        if x != y:
            break
        common += 1
    return common >= MIN_COMMON and common >= max(len(a), len(b)) - 2


def keywords(entry: dict) -> set[str]:
    return words(" ".join([entry["name"].replace("-", " "), *entry["tags"]]))


def find(text: str, library: list[dict] | None = None) -> list[dict]:
    """The saved builds that fit the request best, at most MAX_FOUND. A rare word weighs more."""
    library = entries() if library is None else library
    asked = words(text)
    keys = [keywords(e) for e in library]
    scored = []
    for entry, own in zip(library, keys):
        score = 0.0
        for word in asked:
            if any(similar(word, key) for key in own):
                used = sum(any(similar(word, key) for key in other) for other in keys)
                score += math.log(1 + len(library) / used)
        if score:
            scored.append((score, entry))
    scored.sort(key=lambda pair: -pair[0])
    return [entry for _, entry in scored[:MAX_FOUND]]


def describe(entry: dict) -> str:
    """One line for the prompt."""
    x, y, z = entry["size"]
    text = f'- {entry["name"]}: {entry["description"]} It is {x} wide (x), {y} high and {z} deep (z), the door faces south.'
    if repeat := entry.get("repeat"):
        length = repeat["to"] - repeat["from"] + 1
        grows = {"x": "longer", "y": "higher", "z": "deeper"}[repeat["axis"]]
        text += f" Each repeat makes it {length} blocks {grows}, at most {repeat['max']}."
    if entry["materials"]:
        text += f' Materials that can be replaced: {", ".join(entry["materials"])}.'
    return text


def prompt_section(found: list[dict]) -> str:
    if not found:
        return ""
    lines = "\n".join(describe(e) for e in found)
    return f"""

Saved builds. When the user asks for one of them, place it with a template part instead of drawing it:
{lines}
- template: name is one of the saved builds above. at is its corner with the smallest x and z, on the ground. facing is the side of its door. When facing is east or west, its width and depth swap. repeat makes it longer or higher. materials is a list of {{"from", "to"}} to change its blocks. Other parts may stand next to it."""


def example(entry: dict) -> tuple[str, dict]:
    """A request and its plan, so that the model sees the format."""
    title = entry["name"].replace("-", " ")
    return f"a {title}", {"name": title.capitalize(), "parts": [{"type": "template", "name": entry["name"], "at": [4, 0, 4], "facing": "south"}]}
