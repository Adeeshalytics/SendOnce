"""Compares the baseline and the agent on the labelled cases."""

import argparse
import asyncio
import hashlib
import json
import logging
import os
from datetime import datetime, timezone
from pathlib import Path

from pydantic import ValidationError

from . import baseline
from .agent import DEFAULT_MODEL, INSTRUCTION, recommend
from .cases import CASES

RESULTS = Path(__file__).parent.parent / "results"
LABELS = ["KEEP", "WAIT", "RELEASE", "ASK"]


def report(name: str, answers: dict[str, str]) -> None:
    right = sum(answers.get(c.id) == c.label for c in CASES)
    # The costly mistake: releasing when the policy says not to.
    unsafe = [c.id for c in CASES if answers.get(c.id) == "RELEASE" and c.label != "RELEASE"]
    invalid = [c.id for c in CASES if answers.get(c.id) not in LABELS]
    print(f"{name}: {right}/{len(CASES)} correct, unsafe releases: {len(unsafe)} {unsafe}, invalid answers: {len(invalid)}")
    for label in LABELS:
        mine = [c for c in CASES if c.label == label]
        print(f"  {label:8} {sum(answers.get(c.id) == label for c in mine)}/{len(mine)}")
    wrong = [f"{c.id} {c.label}->{answers.get(c.id)}" for c in CASES if answers.get(c.id) != c.label]
    print("  wrong: " + (", ".join(wrong) or "none"))


def load(path: Path, setup: str) -> dict[str, str]:
    """Returns the saved answers, unless the cases or the instructions have changed."""
    if path.exists():
        saved = json.loads(path.read_text())
        if saved.get("setup") == setup:
            return saved["answers"]
    return {}


def quota(err: Exception) -> str:
    """Names the quota that was hit. The raw message is not shown, as it can contain the API key."""
    body = getattr(err, "details", None)
    error = body.get("error", body) if isinstance(body, dict) else {}
    hit = [v for d in error.get("details") or [] for v in d.get("violations") or []]
    return "".join(f"\n  limit reached: {v.get('quotaId')}: {v.get('quotaValue')}" for v in hit)


async def run_agent(model: str, delay: float, path: Path) -> dict[str, str]:
    """Asks about every case that has no answer yet, and saves after each one."""
    setup = hashlib.sha256((INSTRUCTION + repr(CASES)).encode()).hexdigest()[:12]
    answers = load(path, setup)
    print(f"{len(answers)}/{len(CASES)} already answered. While Gemini is busy, one case can take a few minutes.", flush=True)
    failures = 0
    for c in [c for c in CASES if c.id not in answers]:
        try:
            answers[c.id] = (await recommend(c.evidence, model)).recommendation
        except ValidationError:
            answers[c.id] = "INVALID"  # the agent did answer, but not in the agreed form
        except Exception as err:
            # No answer, for example an outage. It is neither right nor wrong, so ask again later.
            code = getattr(err, "code", None)
            print(f"{c.id}: no answer ({type(err).__name__} {code or ''}){quota(err)}", flush=True)
            failures += 1
            if failures == 3 or code in (400, 401, 403, 404, 429):
                break  # still down, a wrong key or model, or the free quota is used up
            continue
        failures = 0
        print(f"{c.id}: {answers[c.id]} (label {c.label})", flush=True)
        saved = {"model": model, "setup": setup, "at": datetime.now(timezone.utc).isoformat(timespec="seconds"), "answers": answers}
        path.parent.mkdir(exist_ok=True)
        path.write_text(json.dumps(saved, indent=2) + "\n")
        await asyncio.sleep(delay)
    return answers


def main() -> None:
    p = argparse.ArgumentParser()
    p.add_argument("--agent", action="store_true", help="also run the agent; needs GOOGLE_API_KEY")
    p.add_argument("--delay", type=float, default=12, help="seconds between cases, to stay within free limits")
    args = p.parse_args()

    report("baseline", {c.id: baseline.recommend(c.evidence) for c in CASES})
    if args.agent:
        if not os.environ.get("GOOGLE_API_KEY"):
            raise SystemExit("GOOGLE_API_KEY is not set")
        model = os.environ.get("AGENT_MODEL", DEFAULT_MODEL)
        logging.getLogger("google_adk").setLevel(logging.CRITICAL)  # one line per failure is enough
        answers = asyncio.run(run_agent(model, args.delay, RESULTS / f"{model}.json"))
        if len(answers) < len(CASES):
            raise SystemExit(f"{len(answers)}/{len(CASES)} answered and saved. Run the same command later to continue.")
        report(f"agent ({model})", answers)


if __name__ == "__main__":
    main()
