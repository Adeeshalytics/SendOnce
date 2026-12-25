"""Compares the baseline and the agent on the labelled cases."""

import argparse
import asyncio
import json
import os
from datetime import datetime, timezone
from pathlib import Path

from . import baseline
from .agent import DEFAULT_MODEL, recommend
from .cases import CASES

RESULTS = Path(__file__).parent.parent / "results"
LABELS = ["KEEP", "WAIT", "RELEASE", "ASK"]


def report(name: str, answers: dict[str, str]) -> None:
    right = sum(answers.get(c.id) == c.label for c in CASES)
    # The costly mistake: releasing when the policy says not to.
    unsafe = [c.id for c in CASES if answers.get(c.id) == "RELEASE" and c.label != "RELEASE"]
    failed = [c.id for c in CASES if answers.get(c.id) not in LABELS]
    print(f"{name}: {right}/{len(CASES)} correct, unsafe releases: {len(unsafe)} {unsafe}, no answer: {len(failed)}")
    for label in LABELS:
        mine = [c for c in CASES if c.label == label]
        print(f"  {label:8} {sum(answers.get(c.id) == label for c in mine)}/{len(mine)}")
    wrong = [f"{c.id} {c.label}->{answers.get(c.id)}" for c in CASES if answers.get(c.id) != c.label]
    print("  wrong: " + (", ".join(wrong) or "none"))


async def run_agent(model: str, delay: float) -> dict[str, str]:
    answers = {}
    for c in CASES:
        try:
            answers[c.id] = (await recommend(c.evidence, model)).recommendation
        except Exception as err:  # a failed answer counts as wrong; it is never skipped
            answers[c.id] = f"ERROR {type(err).__name__}"
        print(f"{c.id}: {answers[c.id]} (label {c.label})", flush=True)
        await asyncio.sleep(delay)
    return answers


def main() -> None:
    p = argparse.ArgumentParser()
    p.add_argument("--agent", action="store_true", help="also run the agent; needs GOOGLE_API_KEY")
    p.add_argument("--delay", type=float, default=12, help="seconds between cases, to stay within free limits")
    args = p.parse_args()

    runs = {"baseline": {c.id: baseline.recommend(c.evidence) for c in CASES}}
    if args.agent:
        if not os.environ.get("GOOGLE_API_KEY"):
            raise SystemExit("GOOGLE_API_KEY is not set")
        model = os.environ.get("AGENT_MODEL", DEFAULT_MODEL)
        runs["agent"] = asyncio.run(run_agent(model, args.delay))
        saved = {"model": model, "at": datetime.now(timezone.utc).isoformat(timespec="seconds"), "answers": runs["agent"]}
        RESULTS.mkdir(exist_ok=True)
        (RESULTS / f"{model}.json").write_text(json.dumps(saved, indent=2) + "\n")
    for name, answers in runs.items():
        report(name, answers)


if __name__ == "__main__":
    main()
