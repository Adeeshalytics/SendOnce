"""Prints a recommendation for one real action. It never changes anything."""

import argparse
import asyncio
import os

from .agent import DEFAULT_MODEL, recommend
from .evidence import LiveEvidence


def main() -> None:
    p = argparse.ArgumentParser()
    p.add_argument("action_id")
    p.add_argument("--note", action="append", default=[], help="extra evidence, such as an answer from support")
    args = p.parse_args()
    evidence = LiveEvidence(args.action_id, notes=[{"source": "reviewer", "text": n} for n in args.note])
    r = asyncio.run(recommend(evidence, os.environ.get("AGENT_MODEL", DEFAULT_MODEL)))
    print(f"Recommendation: {r.recommendation}")
    for fact in r.evidence:
        print(f"  - {fact}")
    print(f"Next step: {r.next_step}\nThis is only a recommendation. Release it in the console if you agree.")


if __name__ == "__main__":
    main()
