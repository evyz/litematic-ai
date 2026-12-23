import json
import unittest

import httpx

from app.generate import EXAMPLES, MAX_ATTEMPTS, find_problem, generate
from app.llm import MAX_TOKENS, Model, ModelError, ModelUnavailable


def fake_model(*answers, requests=None, context=100_000):
    """Answers are texts, or (text, finish_reason), or an exception to raise."""
    queue = list(answers)

    def handle(request: httpx.Request) -> httpx.Response:
        if requests is not None:
            requests.append(json.loads(request.content))
        answer = queue.pop(0)
        if isinstance(answer, Exception):
            raise answer
        if isinstance(answer, int):
            return httpx.Response(answer, text="no")
        text, reason = answer if isinstance(answer, tuple) else (answer, "stop")
        return httpx.Response(200, json={
            "choices": [{"message": {"content": text}, "finish_reason": reason}],
            "usage": {"prompt_tokens": 10, "completion_tokens": 5},
        })

    client = httpx.AsyncClient(transport=httpx.MockTransport(handle))
    return Model("http://model/v1/", "test", "", "none", client, context)


EXAMPLE = EXAMPLES[0]["plan"]
GOOD = json.dumps(EXAMPLE)
BOX = {"type": "box", "from": [0, 0, 0], "to": [4, 0, 4], "hollow": False, "block": "stone"}
# A lamp high above the slab touches nothing: the plan builds, but it floats.
FLOATING = {"name": "slab", "parts": [BOX, BOX | {"from": [2, 9, 2], "to": [2, 9, 2], "block": "glowstone"}]}
NO_BLOCKS = {"name": "nothing", "parts": [BOX | {"block": "air"}]}


class FindProblem(unittest.TestCase):
    def test_examples_are_valid(self):
        for example in EXAMPLES:
            self.assertEqual(find_problem(json.dumps(example["plan"])), (example["plan"], ""))

    def test_problems_name_the_part(self):
        sphere = {"type": "sphere", "center": [0, 0, 0], "radius": 3, "radiusY": 3, "hollow": False, "block": "stone"}
        cases = {
            "not valid JSON": "oops",
            "unknown type": json.dumps({"name": "a", "parts": [{"type": "pyramid"}]}),
            "Part 2 (sphere), $.block": json.dumps({"name": "a", "parts": [sphere, sphere | {"block": "unobtainium"}]}),
            "$.center[1]": json.dumps({"name": "a", "parts": [sphere | {"center": [0, -1, 0]}]}),
            "$.parts": json.dumps({"name": "a", "parts": []}),
            "$: ": json.dumps([1]),
        }
        for expected, text in cases.items():
            with self.subTest(expected):
                plan, problem = find_problem(text)
                self.assertIsNone(plan)
                self.assertIn(expected, problem)


class Generate(unittest.IsolatedAsyncioTestCase):
    async def test_budget(self):
        requests = []
        model = fake_model("oops", GOOD, requests=requests)
        result = await generate(model, "tree", None, budget=1)
        self.assertEqual((result.error, requests), ("Not enough tokens", []))
        result = await generate(model, "tree", None, budget=8000)
        self.assertEqual(result.input_tokens + result.output_tokens, 30)
        self.assertLess(requests[1]["max_tokens"], requests[0]["max_tokens"])
        budget = 8000 - requests[0]["max_tokens"] + 1
        result = await generate(fake_model("oops"), "tree", None, budget=budget)
        self.assertEqual((result.error, result.attempts, result.input_tokens, result.output_tokens),
                         ("Not enough tokens", 1, 10, 5))

    async def test_context(self):
        requests = []
        await generate(fake_model(GOOD, requests=requests), "tree", None)
        await generate(fake_model(GOOD, requests=requests, context=4096), "tree", None)
        self.assertEqual(requests[0]["max_tokens"], MAX_TOKENS)
        self.assertGreater(requests[1]["max_tokens"], 1500)
        self.assertLess(requests[1]["max_tokens"], 4096)
        result = await generate(fake_model(context=2000), "tree", None, budget=12000)
        self.assertIn("too long", result.error)
        self.assertEqual(result.attempts, 0)

    async def test_smallest_budget_pays_for_a_full_answer(self):
        # 6000 is minBudget in services/api/internal/store/generations.go.
        limits = []
        for budget in (None, 6000):
            requests = []
            await generate(fake_model(GOOD, requests=requests, context=4096), "дом " * 500, None, budget=budget)
            limits.append(requests[0]["max_tokens"])
        self.assertEqual(limits[0], limits[1])

    async def test_repairs_a_bad_answer(self):
        requests = []
        result = await generate(fake_model("oops", ("{", "length"), GOOD, requests=requests), "cabin", None)
        self.assertEqual((result.plan, result.error, result.attempts), (EXAMPLE, "", 3))
        self.assertEqual((result.input_tokens, result.output_tokens), (30, 15))
        self.assertIn("not valid JSON", requests[1]["messages"][-1]["content"])
        self.assertIn("too long", requests[2]["messages"][-1]["content"])
        self.assertNotIn("not valid JSON", requests[2]["messages"][-1]["content"])
        # The log keeps every answer, and the rejected ones with the reason.
        self.assertEqual([(e["inputTokens"], e["outputTokens"], e.get("answer")) for e in result.log],
                         [(10, 5, "oops"), (10, 5, "{"), (10, 5, None)])
        self.assertIn("not valid JSON", result.log[0]["problem"])
        self.assertEqual((result.log[1]["problem"], result.log[2]["problem"]), ("The answer is too long. Use fewer parts.", ""))
        self.assertTrue(all(isinstance(e["seconds"], float) for e in result.log))

    async def test_floating_parts_are_repaired(self):
        requests = []
        result = await generate(fake_model(json.dumps(FLOATING), GOOD, requests=requests), "slab", None)
        self.assertEqual((result.plan, result.error, result.attempts), (EXAMPLE, "", 2))
        self.assertIn("Part 2: 1 block at x 2..2, y 9..9, z 2..2 hang in the air.", requests[1]["messages"][-1]["content"])

    async def test_floating_plan_is_better_than_nothing(self):
        answers = [json.dumps(FLOATING), json.dumps(NO_BLOCKS), "oops"]
        requests = []
        result = await generate(fake_model(*answers, requests=requests), "slab", None)
        self.assertEqual((result.plan, result.error, result.attempts), (FLOATING, "", 3))
        self.assertIn("cannot be built: the plan has no blocks", requests[2]["messages"][-1]["content"])
        # Also when the tokens end before the last attempt.
        await generate(fake_model(GOOD, requests=requests), "slab", None, budget=8000)
        budget = 8000 - requests[-1]["max_tokens"] + 1
        result = await generate(fake_model(json.dumps(FLOATING)), "slab", None, budget=budget)
        self.assertEqual((result.plan, result.error, result.attempts), (FLOATING, "", 1))

    async def test_gives_up(self):
        result = await generate(fake_model(*["oops"] * MAX_ATTEMPTS), "cabin", None)
        self.assertIsNone(result.plan)
        self.assertTrue(result.error)

    async def test_previous_plan_is_sent(self):
        requests = []
        previous = {"prompt": "cabin", "plan": EXAMPLE}
        await generate(fake_model(GOOD, requests=requests), "make it taller", previous)
        messages = requests[0]["messages"]
        self.assertEqual([m["role"] for m in messages], ["system", *["user", "assistant"] * (len(EXAMPLES) + 1), "user"])
        self.assertEqual(json.loads(messages[-2]["content"]), EXAMPLE)

    async def test_server_errors(self):
        with self.assertRaises(ModelUnavailable):
            await generate(fake_model(httpx.ConnectError("off")), "cabin", None)
        with self.assertRaises(ModelError):
            await generate(fake_model(500), "cabin", None)

    async def test_ready_needs_the_model(self):
        def handle(_):
            return httpx.Response(200, json={"data": [{"id": "test"}]})

        client = httpx.AsyncClient(transport=httpx.MockTransport(handle))
        self.assertTrue(await Model("http://model", "test", "", "", client).ready())
        self.assertFalse(await Model("http://model", "other", "", "", client).ready())


if __name__ == "__main__":
    unittest.main()
