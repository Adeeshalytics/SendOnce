"""Where the evidence about one UNKNOWN action comes from.

The agent and the baseline read the same evidence through the same three
functions, so the comparison is fair. All of them only read.
"""

import json
import os
import urllib.parse
import urllib.request
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Protocol


class Evidence(Protocol):
    def get_action(self) -> dict: ...
    def search_provider(self) -> dict: ...
    def get_notes(self) -> list[dict]: ...


@dataclass
class StaticEvidence:
    """Fixed evidence, used for the labelled cases."""

    action: dict
    search: dict
    notes: list[dict] = field(default_factory=list)

    def get_action(self) -> dict:
        return self.action

    def search_provider(self) -> dict:
        return self.search

    def get_notes(self) -> list[dict]:
        return self.notes


@dataclass
class LiveEvidence:
    """Evidence about a real action, from the gateway and fakepay."""

    action_id: str
    notes: list[dict] = field(default_factory=list)
    gateway: str = field(default_factory=lambda: os.environ.get("GATEWAY_URL", "http://127.0.0.1:8090"))
    fakepay: str = field(default_factory=lambda: os.environ.get("FAKEPAY_URL", "http://127.0.0.1:8080"))

    def _action(self) -> dict:
        # This must be an auditor token: it can read, but never release.
        headers = {"Authorization": "Bearer " + os.environ["GATEWAY_AUDITOR_TOKEN"]}
        return _get(f"{self.gateway}/v1/actions/{urllib.parse.quote(self.action_id)}", headers)

    def get_action(self) -> dict:
        a = self._action()
        r = a["review"]
        return {
            "now": _iso(datetime.now(timezone.utc)), "state": a["state"], "action": a["action"], "key": a["key"],
            "detail": a.get("detail"), "supports_keys": r["supports_keys"], "first_send_at": r.get("first_send_at"),
            "resend_deadline": r.get("resend_deadline"), "release_after": r.get("release_after"),
        }

    def search_provider(self) -> dict:
        ref = self._action()["review"]["provider_key"]
        now = _iso(datetime.now(timezone.utc))
        try:
            found = _get(f"{self.fakepay}/charges?reference={urllib.parse.quote(ref)}")
        except OSError:
            return {"status": "error", "complete_until": None, "matches": []}
        return {"status": "ok", "complete_until": now,
                "matches": [{"same_reference": True, "same_order": True, "same_amount": True} for _ in found]}

    def get_notes(self) -> list[dict]:
        return self.notes


def _iso(t: datetime) -> str:
    return t.isoformat(timespec="seconds").replace("+00:00", "Z")


def _get(url: str, headers: dict | None = None):
    with urllib.request.urlopen(urllib.request.Request(url, headers=headers or {}), timeout=15) as res:
        return json.load(res)
