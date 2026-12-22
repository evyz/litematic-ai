import json
import unittest

from app import library
from app.blocks import build
from app.generate import build_messages, find_problem, generate, model_schema
from tests.test_generate import fake_model

TOWER = {"name": "watchtower", "tags": ["lookout", "вышка"], "description": "A tower.", "size": [7, 13, 7],
         "materials": ["cobblestone"], "repeat": {"axis": "y", "from": 3, "to": 6, "max": 5}}
WALL = {"name": "castle-wall", "tags": ["castle", "fortress", "крепостная", "стена"], "description": "A wall.",
        "size": [16, 8, 3], "materials": [], "repeat": None}


class Find(unittest.TestCase):
    def test_words_in_other_forms(self):
        for text, want in [
            ("a watchtower by the river", ["watchtower"]),
            ("two castle walls", ["castle-wall"]),
            ("крепостную стену с воротами", ["castle-wall"]),
            ("деревянную вышку", ["watchtower"]),
            ("a castle with a lookout", ["castle-wall", "watchtower"]),  # equal, in the order of the library
            ("a birch tree", []),
            ("a cat", []),
        ]:
            with self.subTest(text):
                self.assertEqual([e["name"] for e in library.find(text, [WALL, TOWER])], want)

    def test_short_words_need_to_be_the_same(self):
        self.assertFalse(library.similar("wall", "war"))
        self.assertFalse(library.similar("tower", "town"))
        self.assertTrue(library.similar("крепостную", "крепостная"))
        self.assertTrue(library.similar("towers", "tower"))

    def test_rare_word_wins(self):
        common = [TOWER | {"name": f"tower-{i}", "tags": ["castle"]} for i in range(3)]
        found = library.find("castle fortress", common + [WALL])
        self.assertEqual(found[0]["name"], "castle-wall")
        self.assertLessEqual(len(found), library.MAX_FOUND)

    def test_description(self):
        text = library.describe(TOWER)
        self.assertIn("7 wide (x), 13 high and 7 deep (z)", text)
        self.assertIn("4 blocks higher, at most 5", text)
        self.assertNotIn("repeat", library.describe(WALL))


class Prompt(unittest.TestCase):
    def test_only_found_builds_are_shown(self):
        plain = build_messages("a cat", None)
        self.assertNotIn("template", plain[0]["content"])
        self.assertNotIn("template", json.dumps(model_schema([])))
        found = build_messages("a lookout", None, [TOWER])
        self.assertIn("- watchtower: A tower.", found[0]["content"])
        self.assertIn('"type":"template"', found[-2]["content"])
        self.assertEqual(len(found), len(plain) + 2)
        self.assertIn("template", json.dumps(model_schema([TOWER])))

    def test_example_is_valid(self):
        _, plan = library.example(TOWER)
        self.assertEqual(find_problem(json.dumps(plan))[1], "")


class RealLibrary(unittest.IsolatedAsyncioTestCase):
    """With the plan builder: the saved builds in the API."""

    async def test_every_build_can_be_placed(self):
        for entry in library.entries():
            with self.subTest(entry["name"]):
                _, plan = library.example(entry)
                built = await build(plan)
                self.assertIsNotNone(built.preview, built.problems)
                self.assertEqual(built.problems, [])

    async def test_the_model_gets_the_found_builds(self):
        requests = []
        plan = {"name": "Wall", "parts": [{"type": "template", "name": "castle-wall", "at": [0, 0, 0], "repeat": 2,
                                           "materials": [{"from": "stone_bricks", "to": "sandstone"}]}]}
        result = await generate(fake_model(json.dumps(plan), requests=requests), "a long sandstone castle wall", None)
        self.assertEqual(result.plan, plan, result.error)
        self.assertIn("castle-wall:", requests[0]["messages"][0]["content"])

    async def test_a_wrong_name_is_repaired(self):
        requests = []
        wrong = {"name": "Wall", "parts": [{"type": "template", "name": "wall", "at": [0, 0, 0]}]}
        right = wrong | {"parts": [wrong["parts"][0] | {"name": "castle-wall"}]}
        result = await generate(fake_model(json.dumps(wrong), json.dumps(right), requests=requests), "a castle wall", None)
        self.assertEqual(result.plan, right, result.error)
        self.assertIn("there are: castle-wall", requests[1]["messages"][-1]["content"])
