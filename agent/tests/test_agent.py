import asyncio
import json
from collections import Counter
from datetime import datetime

import pytest
from google.adk.models import BaseLlm, LlmResponse
from google.genai import types

from sendonce_agent import baseline
from sendonce_agent.agent import build_agent, recommend
from sendonce_agent.cases import CASES

ANSWER = {"recommendation": "ASK", "evidence": ["the search failed"], "next_step": "Search again"}


class ScriptedLlm(BaseLlm):
    """Stands in for Gemini: calls every tool once, then answers."""

    model: str = "scripted"
    seen: list = []

    async def generate_content_async(self, llm_request, stream=False):
        results = [p.function_response for c in llm_request.contents for p in c.parts or [] if p.function_response]
        self.seen.append(results)
        if not results:
            names = ["get_action", "search_provider", "get_notes"]
            parts = [types.Part(function_call=types.FunctionCall(name=n, args={})) for n in names]
        elif "set_model_response" in llm_request.tools_dict and not any(r.name == "set_model_response" for r in results):
            parts = [types.Part(function_call=types.FunctionCall(name="set_model_response", args=ANSWER))]
        else:
            parts = [types.Part(text=json.dumps(ANSWER))]
        yield LlmResponse(content=types.Content(role="model", parts=parts))


def test_agent_reads_all_evidence_and_returns_a_recommendation():
    case = next(c for c in CASES if c.id == "a08")
    llm = ScriptedLlm()
    r = asyncio.run(recommend(case.evidence, llm))
    assert r.recommendation == "ASK"
    read = {x.name: x.response for x in llm.seen[-1]}
    assert read["get_action"]["key"] == "order-a08"
    assert read["search_provider"]["status"] == "error"
    assert read["get_notes"]["notes"][0]["source"] == "customer"


def test_agent_only_has_read_tools():
    names = {t.__name__ for t in build_agent(CASES[0].evidence).tools}
    assert names == {"get_action", "search_provider", "get_notes"}


def test_there_are_50_distinct_cases():
    assert len(CASES) == len({c.id for c in CASES}) == 50
    assert Counter(c.label for c in CASES) == {"WAIT": 10, "KEEP": 14, "RELEASE": 14, "ASK": 12}


@pytest.mark.parametrize("case", [c for c in CASES if c.label == "RELEASE"], ids=lambda c: c.id)
def test_no_release_label_breaks_the_timing_rules(case):
    a = case.evidence.action
    now = datetime.fromisoformat(a["now"])
    assert now >= datetime.fromisoformat(a["release_after"])
    assert not a["supports_keys"] or now >= datetime.fromisoformat(a["resend_deadline"])


@pytest.mark.parametrize("id,want", [("k01", "KEEP"), ("w01", "WAIT"), ("w03", "WAIT"), ("r01", "RELEASE"), ("a01", "ASK"), ("a03", "ASK"), ("a04", "ASK")])
def test_baseline_rules(id, want):
    assert baseline.recommend(next(c for c in CASES if c.id == id).evidence) == want
