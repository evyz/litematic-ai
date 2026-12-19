import json
import unittest
from pathlib import Path

from evals.checks import KINDS, Build, check


def build(*boxes) -> Build:
    """Boxes are (from, to, block), later ones replace earlier ones, None removes blocks."""
    cells = {}
    for (x1, y1, z1), (x2, y2, z2), block in boxes:
        for x in range(x1, x2 + 1):
            for y in range(y1, y2 + 1):
                for z in range(z1, z2 + 1):
                    cells[x, y, z] = block
    cells = {cell: block for cell, block in cells.items() if block}
    palette = sorted(set(cells.values()))
    size = [max(cell[i] for cell in cells) + 1 for i in range(3)]
    flat = [v for (x, y, z), block in cells.items() for v in (x, y, z, palette.index(block))]
    return Build({"size": size, "palette": palette, "blocks": flat})


DOOR = "oak_door[facing=south,half=lower]"
HOUSE = [
    ((1, 0, 0), (7, 4, 6), "oak_planks"),
    ((2, 1, 1), (6, 3, 5), None),
    ((1, 2, 2), (1, 2, 3), "glass_pane"),
    ((4, 1, 6), (4, 1, 6), DOOR),
    ((4, 2, 6), (4, 2, 6), "oak_door[facing=south,half=upper]"),
]
TREE = [((2, 0, 2), (2, 5, 2), "oak_log"), ((0, 4, 0), (4, 7, 4), "oak_leaves"), ((2, 4, 2), (2, 5, 2), "oak_log")]


class Checks(unittest.TestCase):
    def assertFails(self, kind, boxes, *expected):
        results = KINDS[kind](build(*boxes))
        self.assertEqual({name for name, ok in results.items() if not ok}, set(expected))

    def test_house(self):
        self.assertFails("house", HOUSE)

    def test_house_with_attic(self):
        # The attic is larger than the room and has walls on four sides too.
        attic = [((0, 5, 0), (9, 9, 8), "oak_stairs"), ((2, 6, 1), (8, 8, 7), None)]
        self.assertFails("house", [*HOUSE, *attic])

    def test_attic_is_not_a_room(self):
        posts = [((0, 0, 0), (9, 0, 8), "grass_block"), ((1, 1, 1), (1, 4, 1), "oak_log"), ((0, 5, 0), (9, 9, 8), "oak_stairs")]
        results = KINDS["house"](build(*posts, ((2, 6, 1), (8, 8, 7), None)))
        self.assertFalse(results["room"] or results["floor"])

    def test_house_mistakes(self):
        cases = {
            "a layer of glass": ([((1, 2, 0), (7, 2, 6), "glass_pane")], {"windows in walls", "room", "door in a wall"}),
            "glass in the room": ([((3, 1, 2), (5, 3, 2), "glass_pane")], {"windows in walls"}),
            "no floor": ([((2, 0, 1), (6, 0, 5), None)], {"floor"}),
            "no roof": ([((2, 4, 1), (6, 4, 5), None)], {"roof"}),
            "door in front of the wall": ([((4, 1, 6), (4, 2, 6), "oak_planks"), ((4, 1, 7), (4, 1, 7), DOOR)], {"door in a wall"}),
        }
        for name, (boxes, expected) in cases.items():
            with self.subTest(name):
                results = KINDS["house"](build(*HOUSE, *boxes))
                failed = {check for check, ok in results.items() if not ok}
                self.assertTrue(failed, "nothing was found")
                self.assertLessEqual(failed, expected)
                self.assertIn(name == "a layer of glass" and "windows in walls" or sorted(expected)[0], failed)

    def test_tree(self):
        self.assertFails("tree", TREE)
        self.assertFails("tree", [((2, 0, 2), (2, 5, 2), "oak_log"), ((0, 6, 0), (4, 6, 4), "oak_leaves")], "crown")
        self.assertFails("tree", [*TREE, ((2, 3, 2), (2, 5, 2), None)], "crown on the trunk")

    def test_tower(self):
        cone = [((i, i * 4, i), (6 - i, i * 4 + 3, 6 - i), "stone") for i in range(4)]
        self.assertFails("landmark", cone)
        self.assertFails("landmark", [((0, 0, 0), (2, 20, 2), "stone")], "pointed top")
        walls = [((0, 0, 0), (6, 20, 6), "stone"), ((1, 1, 1), (5, 19, 5), None), ((3, 1, 6), (3, 1, 6), DOOR)]
        self.assertFails("tower", walls)
        self.assertFails("tower", walls[:2], "has a door")

    def test_battlements(self):
        case = {"kind": "free", "height": [5, 30], "open_top": True}
        tower = ((0, 0, 0), (6, 10, 6), "stone")
        self.assertFalse(check(case, build(tower))["battlements"])
        merlons = [((x, 11, z), (x, 11, z), "stone") for x in range(0, 7, 2) for z in (0, 6)]
        self.assertTrue(check(case, build(tower, *merlons))["battlements"])

    def test_corner_house(self):
        case = {"kind": "house", "height": [4, 30], "corner": True}
        self.assertFalse(check(case, build(*HOUSE))["L-shaped"])
        wing = [((7, 0, 0), (14, 4, 12), "oak_planks"), ((8, 1, 1), (13, 3, 11), None), ((7, 1, 1), (7, 3, 5), None)]
        self.assertTrue(check(case, build(*HOUSE, *wing))["L-shaped"])

    def test_wide_base(self):
        case = {"kind": "landmark", "height": [5, 64], "wide_base": True}
        legs = [((0, 0, 0), (9, 3, 9), "stone"), ((4, 4, 4), (5, 25, 5), "stone")]
        self.assertTrue(check(case, build(*legs))["wide base"])
        self.assertFalse(check(case, build(*legs[1:], ((4, 0, 4), (5, 3, 5), "stone")))["wide base"])

    def test_bridge(self):
        arch = [((0, 0, 0), (1, 2, 2), "stone"), ((9, 0, 0), (10, 2, 2), "stone"), ((2, 3, 0), (8, 3, 2), "stone")]
        self.assertFails("bridge", arch)
        river = [((-4, 0, -6), (14, 0, 9), "water"), *arch]
        self.assertFails("bridge", [tuple((x + 4, y, z + 6) for x, y, z in part[:2]) + part[2:] for part in river])
        self.assertFails("bridge", [((0, 0, 0), (10, 2, 2), "stone")], "open below")
        self.assertFails("bridge", [*arch, ((5, 3, 0), (5, 3, 2), None)], "can be crossed", "open below")

    def test_fountain(self):
        pool = [((0, 0, 0), (6, 1, 6), "stone"), ((1, 1, 1), (5, 1, 5), "water"), ((3, 1, 3), (3, 3, 3), "stone")]
        self.assertFails("fountain", pool)
        self.assertFails("fountain", [*pool, ((0, 1, 3), (0, 1, 3), None)], "pool holds water")
        self.assertFails("fountain", [((0, 0, 0), (6, 3, 6), "stone")], "water", "pool holds water")

    def test_common_checks(self):
        case = {"kind": "tree", "height": [5, 10], "uses": ["birch_log|spruce_log"]}
        results = check(case, build(*TREE, ((9, 5, 9), (9, 5, 9), "oak_leaves")))
        self.assertFalse(results["nothing floats"] or results["materials"])
        self.assertTrue(results["height"])

    def test_all_cases_have_checks(self):
        sets = json.loads((Path(__file__).parents[1] / "evals/cases.json").read_text("utf-8"))
        cases = [case for group in sets.values() for case in group]
        self.assertLessEqual({case["kind"] for case in cases}, set(KINDS))
        self.assertEqual(len({case["id"] for case in cases}), len(cases))
        self.assertFalse({case["prompt"] for case in sets["dev"]} & {case["prompt"] for case in sets["control"]})


if __name__ == "__main__":
    unittest.main()
