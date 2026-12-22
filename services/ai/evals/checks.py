"""Automatic checks of a finished build. They find clear mistakes, only a person can say if it looks good."""

import re
from collections import Counter

Pos = tuple[int, int, int]
SIDES = ((1, 0, 0), (-1, 0, 0), (0, 0, 1), (0, 0, -1))
FACES = (*SIDES, (0, 1, 0), (0, -1, 0))
AROUND = tuple((x, y, z) for x in (-1, 0, 1) for y in (-1, 0, 1) for z in (-1, 0, 1) if x or y or z)
FACING = {"north": (0, 0, -1), "south": (0, 0, 1), "west": (-1, 0, 0), "east": (1, 0, 0)}


def add(a: Pos, b: Pos) -> Pos:
    return a[0] + b[0], a[1] + b[1], a[2] + b[2]


def groups(cells: set[Pos], steps) -> list[set[Pos]]:
    """Splits cells into connected groups, the largest first."""
    left, out = set(cells), []
    while left:
        stack = [left.pop()]
        group = set(stack)
        while stack:
            cell = stack.pop()
            for step in steps:
                near = add(cell, step)
                if near in left:
                    left.remove(near)
                    group.add(near)
                    stack.append(near)
        out.append(group)
    return sorted(out, key=len, reverse=True)


class Build:
    """Blocks of a build, y goes up."""

    def __init__(self, preview: dict):
        self.size: Pos = tuple(preview["size"])
        self.blocks: dict[Pos, str] = {}
        flat = preview["blocks"]
        for i in range(0, len(flat), 4):
            x, y, z, block = flat[i:i + 4]
            self.blocks[x, y, z] = preview["palette"][block].removeprefix("minecraft:")

    def name(self, cell: Pos) -> str:
        return self.blocks.get(cell, "air").split("[")[0]

    def find(self, pattern: str) -> set[Pos]:
        return {cell for cell, block in self.blocks.items() if re.search(pattern, block.split("[")[0])}

    def rooms(self) -> set[Pos]:
        """Spaces with walls on four sides, the attic too. Works with holes instead of windows."""
        w, h, d = self.size
        walled = set()
        for y in range(h):
            rows: dict[int, list[int]] = {}
            columns: dict[int, list[int]] = {}
            for x, by, z in self.by_level.get(y, ()):
                rows.setdefault(z, []).append(x)
                columns.setdefault(x, []).append(z)
            for z, xs in rows.items():
                for x in range(min(xs) + 1, max(xs)):
                    zs = columns.get(x)
                    if zs and min(zs) < z < max(zs) and (x, y, z) not in self.blocks:
                        walled.add((x, y, z))
        return {cell for group in groups(walled, FACES) if len(group) >= 12 for cell in group}

    @property
    def by_level(self) -> dict[int, list[Pos]]:
        if not hasattr(self, "_levels"):
            self._levels: dict[int, list[Pos]] = {}
            for cell in self.blocks:
                self._levels.setdefault(cell[1], []).append(cell)
        return self._levels


def check(case: dict, build: Build) -> dict[str, bool]:
    low, high = case["height"]
    results = {
        "height": low <= build.size[1] <= high,
        "nothing floats": all(min(y for _, y, _ in group) == 0 for group in groups(set(build.blocks), AROUND)),
    }
    if "uses" in case:
        results["materials"] = all(build.find(pattern) for pattern in case["uses"])
    if "length" in case:
        results["length"] = case["length"][0] <= max(build.size[0], build.size[2]) <= case["length"][1]
    if case.get("corner"):
        results["L-shaped"] = corner_shape(build)
    if case.get("open_top"):
        results["battlements"] = battlements(build)
    if case.get("wide_base"):
        results["wide base"] = level_area(build, 0) >= 3 * level_area(build, build.size[1] // 2)
    return results | KINDS[case["kind"]](build)


def tree(build: Build) -> dict[str, bool]:
    logs, leaves = build.find(r"_log$|mushroom_stem"), build.find("_leaves$")
    if not logs or not leaves:
        return {"trunk": bool(logs), "crown": False}
    width = lambda cells: max(max(c[i] for c in cells) - min(c[i] for c in cells) + 1 for i in (0, 2))
    bottom = min(y for _, y, _ in logs)
    foot = {c for c in logs if c[1] == bottom}
    heights = [y for _, y, _ in leaves]
    return {
        "trunk": bottom <= 2,  # there may be some ground under it
        "crown": len(leaves) >= 20 and max(heights) - min(heights) >= 2 and width(leaves) >= width(foot) + 2,
        "crown on the trunk": any(add(cell, face) in leaves for cell in logs for face in FACES),
    }


def house(build: Build) -> dict[str, bool]:
    room = build.rooms()
    floor = {}
    top = {}
    for x, y, z in room:
        floor[x, z] = min(y, floor.get((x, z), y))
        top[x, z] = max(y, top.get((x, z), y))
    # An attic is not enough for a house, and it has no floor above the eaves.
    ground = {column: y for column, y in floor.items() if y <= 3}
    covered = [(x, y + 1, z) in build.blocks for (x, z), y in top.items()]

    glass = build.find("glass")
    windows = {cell for cell in glass if faces_outside(build, room, cell)}

    doors = [cell for cell, block in build.blocks.items() if "_door[" in block and "half=lower" in block]
    return {
        "room": sum(top[column] > y for column, y in ground.items()) >= 6,
        "floor": bool(ground) and all((x, y - 1, z) in build.blocks for (x, z), y in ground.items()),
        "roof": bool(covered) and sum(covered) >= 0.95 * len(covered),
        "windows in walls": len(windows) >= 1 and len(windows) >= 0.8 * len(glass),
        "door in a wall": bool(doors) and all(door_works(build, room, cell) for cell in doors),
    }


def corner_shape(build: Build) -> bool:
    """The room fills only a part of the rectangle around it."""
    columns = {(x, z) for x, y, z in build.rooms() if y <= 3}
    if not columns:
        return False
    xs, zs = [x for x, _ in columns], [z for _, z in columns]
    return len(columns) <= 0.85 * (max(xs) - min(xs) + 1) * (max(zs) - min(zs) + 1)


def battlements(build: Build) -> bool:
    """The highest level has many separate blocks."""
    top = {c for c in build.blocks if c[1] == build.size[1] - 1}
    return len(groups(top, SIDES)) >= 4


def faces_outside(build: Build, room: set[Pos], cell: Pos) -> bool:
    """One side of a window is the room, the opposite one is not."""
    for dx, _, dz in SIDES:
        back, front = add(cell, (-dx, 0, -dz)), add(cell, (dx, 0, dz))
        if back in room and front not in room and front not in build.blocks:
            return True
    return False


def door_works(build: Build, room: set[Pos], cell: Pos) -> bool:
    facing = re.search(r"facing=(\w+)", build.blocks[cell])[1]
    dx, _, dz = FACING[facing]
    sides = [add(cell, (dx, 0, dz)), add(cell, (-dx, 0, -dz))]
    # People can enter through the door: the room is on one side and free space is on the other.
    inside = [side in room for side in sides]
    free = all(add(side, (0, up, 0)) not in build.blocks for side in sides for up in (0, 1))
    return inside[0] != inside[1] and free


def tower(build: Build) -> dict[str, bool]:
    w, h, d = build.size
    doors = [cell for cell, block in build.blocks.items() if "_door[" in block and "half=lower" in block]
    return {"tall": h >= 1.2 * max(w, d), "has a door": bool(doors)}


def landmark(build: Build) -> dict[str, bool]:
    w, h, d = build.size
    return {"tall": h >= 1.5 * max(w, d), "pointed top": level_area(build, h - 1) <= w * d / 4}


def free(build: Build) -> dict[str, bool]:
    """Only the common checks: it can be anything."""
    return {}


def level_area(build: Build, y: int) -> int:
    """The rectangle around one level, so hollow and solid towers are equal."""
    cells = build.by_level.get(y)
    if not cells:
        return 0
    xs, zs = [c[0] for c in cells], [c[2] for c in cells]
    return (max(xs) - min(xs) + 1) * (max(zs) - min(zs) + 1)


def bridge(build: Build) -> dict[str, bool]:
    # A river may be wider than the bridge, so water does not count.
    ground = {c for c in build.blocks if build.name(c) not in ("water", "lava")}
    if not ground:
        return {"long": False, "can be crossed": False, "open below": False}
    ends = {axis: (min(c[axis] for c in ground), max(c[axis] for c in ground)) for axis in (0, 2)}
    along = max(ends, key=lambda axis: ends[axis][1] - ends[axis][0])
    first, last = ends[along]
    # Places to stand on: a block with two free blocks above.
    stand = {c for c in ground if add(c, (0, 1, 0)) not in build.blocks and add(c, (0, 2, 0)) not in build.blocks}
    steps = [(x, y, z) for x, _, z in SIDES for y in (-1, 0, 1)]
    crossings = [g for g in groups(stand, steps) if min(c[along] for c in g) <= first + 1 and max(c[along] for c in g) >= last - 1]
    free_below = lambda c: any(build.name((c[0], y, c[2])) in ("air", "water") for y in range(c[1]))
    open_at = {c[along] for group in crossings for c in group if free_below(c)}
    return {"long": last - first >= 7, "can be crossed": bool(crossings), "open below": len(open_at) >= 3}


def fountain(build: Build) -> dict[str, bool]:
    water = build.find("^water$")
    leaks = [c for c in water if any(add(c, step) not in build.blocks for step in (*SIDES, (0, -1, 0)))]
    below = Counter(y for _, y, _ in water)
    return {
        "water": len(water) >= 4,
        # A stream in the middle may fall, but the pool must hold it.
        "pool holds water": bool(water) and not [c for c in leaks if c[1] == min(below)],
        "has a centre": build.size[1] >= 3 and max(y for _, y, _ in build.blocks) > min(below, default=0),
    }


KINDS = {
    "tree": tree, "house": house, "tower": tower, "bridge": bridge, "fountain": fountain,
    "landmark": landmark, "scene": free, "free": free,
    # A saved build from the library: it was checked when it was added.
    "saved": free,
}
