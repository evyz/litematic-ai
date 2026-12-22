"""Asks the model for every build in cases.json, checks the results and writes a page with pictures."""

import argparse
import asyncio
import hashlib
import json
import os
import time
from datetime import datetime, timezone
from pathlib import Path

from app.blocks import build
from app import library
from app.generate import MODEL_SCHEMA, build_messages, generate
from app.llm import Model, ModelError, ModelUnavailable

from .checks import Build, check

HERE = Path(__file__).parent
RESULTS = HERE / "results"
RATED = HERE / "rated.json"  # written by scripts/generations.sh, not in git: these are prompts of users
TIME_LIMIT = 180  # seconds for one build


async def main() -> None:
    parser = argparse.ArgumentParser(prog="evals")
    parser.add_argument("--runs", type=int, default=2, help="how many times to repeat every request")
    parser.add_argument("--only", nargs="+", metavar="ID",
                        help="only these cases, kinds or sets: dev, control, or rated from make generations ARGS=rated")
    parser.add_argument("--recheck", action="store_true", help="check the last report again, without the model")
    args = parser.parse_args()

    sets = json.loads((HERE / "cases.json").read_text("utf-8"))
    # The rated requests of users: they change with every export, so they run only when asked for.
    if args.only and "rated" in args.only and RATED.exists():
        sets["rated"] = json.loads(RATED.read_text("utf-8"))
    cases = [case | {"set": name} for name, group in sets.items() for case in group]
    if args.recheck:
        recheck({case["id"]: case for case in cases})
        return
    if args.only:
        cases = [case for case in cases if {case["id"], case["kind"], case["set"]} & set(args.only)]
    model = Model(
        os.environ["LLM_BASE_URL"], os.environ["LLM_MODEL"],
        os.environ.get("LLM_API_KEY", ""), os.environ.get("LLM_REASONING", ""),
        context=int(os.environ.get("LLM_CONTEXT") or 4096),
    )
    if not cases or not await model.ready():
        raise SystemExit("no such cases" if not cases else f"model {model.name} is not available, start Ollama")

    previous = max(RESULTS.glob("*.json"), default=None)
    started = datetime.now(timezone.utc)
    report = {
        "started": started.isoformat(timespec="seconds"),
        "model": model.name,
        # Shows whether two reports used the same prompt and plan format.
        "prompt": hashlib.sha256(json.dumps([build_messages("", None), MODEL_SCHEMA, library.entries()]).encode()).hexdigest()[:8],
        "items": [],
    }
    name = started.strftime("%Y-%m-%d-%H%M%S")
    for run in range(1, args.runs + 1):
        for case in cases:
            prompt = " → ".join(filter(None, [case["prompt"], case.get("then")]))
            item = {"run": run, "set": case["set"], "case": case["id"], "kind": case["kind"], "prompt": prompt} | await evaluate(model, case)
            report["items"].append(item)
            failed = [check for check, ok in item["checks"].items() if not ok]
            print(f"{case['id']:16} run {run}  {item['seconds']:5.1f} s  {item['error'] or ', '.join(failed) or 'ok'}", flush=True)
            save(report, name)  # every time, so a stopped run is not lost
    print_summary(report, json.loads(previous.read_text("utf-8")) if previous else None)
    print(f"\nPictures: services/ai/evals/results/{name}.html")


def recheck(cases: dict[str, dict]) -> None:
    """Useful after a change in the checks: the builds stay the same."""
    reports = sorted(RESULTS.glob("*.json"))
    if not reports:
        raise SystemExit("there are no reports yet")
    report = json.loads(reports[-1].read_text("utf-8"))
    for item in report["items"]:
        if item["build"] and item["case"] in cases:
            item["checks"] = check(cases[item["case"]], Build(item["build"]))
    save(report, reports[-1].stem)
    print_summary(report, json.loads(reports[-2].read_text("utf-8")) if len(reports) > 1 else None)


async def evaluate(model: Model, case: dict) -> dict:
    out = {"checks": {}, "error": "", "plan": None, "build": None, "attempts": 0, "tokens": 0}
    start = time.monotonic()
    try:
        async with asyncio.timeout(TIME_LIMIT):
            result = await generate(model, case["prompt"], None)
            if "then" in case and result.plan:
                # The second request of a chat, only its answer is checked.
                result = await generate(model, case["then"], {"prompt": case["prompt"], "plan": result.plan})
        out |= {"plan": result.plan, "error": result.error, "attempts": result.attempts, "tokens": result.input_tokens + result.output_tokens}
    except TimeoutError:
        out["error"] = "too slow"
    except (ModelError, ModelUnavailable) as error:
        out["error"] = str(error)
    out["seconds"] = round(time.monotonic() - start, 1)
    if out["plan"]:
        built = await build(out["plan"])
        out["build"] = built.preview
        if built.preview:
            out["checks"] = check(case, Build(built.preview))
        else:
            out["error"] = built.explain()
    return out


def passed(item: dict) -> bool:
    return bool(item["checks"]) and all(item["checks"].values())


def save(report: dict, name: str) -> None:
    RESULTS.mkdir(exist_ok=True)
    text = json.dumps(report, ensure_ascii=False, separators=(",", ":"))
    (RESULTS / f"{name}.json").write_text(text, "utf-8")
    page = (HERE / "report.html").read_text("utf-8")
    # "<" can appear in model answers and must not close the script tag.
    (RESULTS / f"{name}.html").write_text(page.replace("/*REPORT*/null", text.replace("<", "\\u003c")), "utf-8")


def rates(report: dict, key) -> dict[str, tuple[int, int]]:
    out: dict[str, tuple[int, int]] = {}
    for item in report["items"]:
        for name, ok in key(item):
            good, total = out.get(name, (0, 0))
            out[name] = good + ok, total + 1
    return out


def print_summary(report: dict, previous: dict | None) -> None:
    def table(title: str, key) -> None:
        print(f"\n{title}")
        before = rates(previous, key) if previous else {}
        for name, (good, total) in rates(report, key).items():
            was = f"   before {before[name][0]}/{before[name][1]}" if name in before else ""
            print(f"  {name:32} {good}/{total}{was}")

    # Reports made before the control set have no "set".
    table("Builds without mistakes", lambda item: [(name, passed(item)) for name in (item.get("set", "dev"), item["kind"])])
    table("Checks", lambda item: [(f"{item['kind']}: {name}", ok) for name, ok in item["checks"].items()])
    seconds = sorted(item["seconds"] for item in report["items"])
    print(f"\nMedian time {seconds[len(seconds) // 2]} s, {report['model']}, prompt {report['prompt']}")
    if previous:
        print(f"Before: {previous['started']}, {previous['model']}, prompt {previous['prompt']}")


asyncio.run(main())
