import unittest

from app.blocks import MAX_PROBLEMS, Built, build
from app.generate import EXAMPLES


class Blocks(unittest.IsolatedAsyncioTestCase):
    async def test_examples_have_no_problems(self):
        for example in EXAMPLES:
            built = await build(example["plan"])
            self.assertTrue(built.preview["blocks"], example["prompt"])
            self.assertEqual(built.problems, [], example["prompt"])

    async def test_plan_that_cannot_be_built(self):
        built = await build({"name": "a", "parts": [{"type": "box", "from": [0, 0, 0], "to": [90, 0, 0], "block": "stone"}]})
        self.assertIsNone(built.preview)
        self.assertEqual(built.explain(), "The plan cannot be built: part 1 (box): coordinate 90 is outside of 0..63.")

    def test_long_explanations_are_cut(self):
        built = Built({"blocks": []}, [f"Part {n} hangs." for n in range(1, 6)])
        self.assertEqual(built.explain(), f"Part 1 hangs. Part 2 hangs. Part 3 hangs. And {5 - MAX_PROBLEMS} more. "
                         "Move them so they stand on the ground or touch other parts.")


if __name__ == "__main__":
    unittest.main()
