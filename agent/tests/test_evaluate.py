import asyncio
import json
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest
from google.genai import errors, types

from sendonce_agent import agent, evaluate
from sendonce_agent.cases import CASES

ANSWER = {"recommendation": "WAIT", "evidence": ["too early"], "next_step": "Wait"}


class FakeGemini(BaseHTTPRequestHandler):
    """Overloaded for the first two requests, then it answers."""

    requests = 0

    def do_POST(self):
        self.rfile.read(int(self.headers["Content-Length"]))
        type(self).requests += 1
        if self.requests <= 2:
            status, body = 503, {"error": {"code": 503, "message": "high demand", "status": "UNAVAILABLE"}}
        else:
            content = {"role": "model", "parts": [{"text": json.dumps(ANSWER)}]}
            status, body = 200, {"candidates": [{"content": content, "finishReason": "STOP"}]}
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(body).encode())

    def log_message(self, *args):
        pass


def test_agent_retries_when_gemini_is_overloaded(monkeypatch):
    server = HTTPServer(("127.0.0.1", 0), FakeGemini)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    monkeypatch.setenv("GOOGLE_GEMINI_BASE_URL", f"http://127.0.0.1:{server.server_port}")
    monkeypatch.setenv("GOOGLE_API_KEY", "not-a-real-key")
    monkeypatch.setattr(agent, "RETRY", types.HttpRetryOptions(attempts=3, initial_delay=0.01, jitter=0.01), raising=False)
    try:
        assert asyncio.run(agent.recommend(CASES[0].evidence)).recommendation == "WAIT"
        assert FakeGemini.requests == 3
    finally:
        server.shutdown()


def api_error(code):
    kind = errors.ServerError if code >= 500 else errors.ClientError
    return kind(code, {"error": {"code": code, "message": "x", "status": "X"}})


@pytest.fixture
def run(monkeypatch, tmp_path):
    """Runs the evaluation with a scripted agent. Returns the answers and the cases asked."""

    def go(script):
        asked = []

        async def fake(evidence, model):
            case = next(c for c in CASES if c.evidence is evidence)
            asked.append(case.id)
            result = script(case)
            if isinstance(result, Exception):
                raise result
            return agent.Recommendation.model_validate_json(json.dumps(ANSWER | {"recommendation": result}))

        monkeypatch.setattr(evaluate, "recommend", fake)
        return asyncio.run(evaluate.run_agent("m", 0, tmp_path / "m.json")), asked

    return go


def test_an_outage_is_not_an_answer_and_the_next_run_continues(run):
    answers, _ = run(lambda c: api_error(503) if c.id in ("w03", "k02") else c.label)
    assert len(answers) == 48 and "w03" not in answers
    answers, asked = run(lambda c: c.label)
    assert asked == ["w03", "k02"]
    assert answers == {c.id: c.label for c in CASES}


@pytest.mark.parametrize("code,asked_cases", [(503, 3), (429, 1), (400, 1)])
def test_stops_when_there_is_no_point_in_going_on(run, code, asked_cases):
    answers, asked = run(lambda c: api_error(code))
    assert answers == {} and len(asked) == asked_cases


def test_a_malformed_answer_counts_as_wrong_and_is_not_asked_again(run):
    answers, _ = run(lambda c: "MAYBE" if c.id == "w01" else c.label)
    assert answers["w01"] == "INVALID"
    assert run(lambda c: c.label)[1] == []


def test_changed_instructions_start_from_zero(run, monkeypatch):
    run(lambda c: c.label)
    monkeypatch.setattr(evaluate, "INSTRUCTION", "something else", raising=False)
    assert len(run(lambda c: c.label)[1]) == 50


def test_a_quota_error_names_the_limit_but_never_the_raw_message(run, capsys):
    violation = {"quotaId": "GenerateRequestsPerDayPerProjectPerModel-FreeTier", "quotaValue": "20"}
    details = [{"@type": "type.googleapis.com/google.rpc.QuotaFailure", "violations": [violation]}]
    body = {"error": {"code": 429, "message": "consumer api_key:SECRET", "status": "RESOURCE_EXHAUSTED", "details": details}}
    run(lambda c: errors.ClientError(429, body))
    out = capsys.readouterr().out
    assert "GenerateRequestsPerDayPerProjectPerModel-FreeTier: 20" in out
    assert "SECRET" not in out
