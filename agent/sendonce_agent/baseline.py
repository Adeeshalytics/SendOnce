"""The rule-based baseline. It uses only the structured fields, not the notes."""

from datetime import datetime

from .evidence import Evidence


def recommend(e: Evidence) -> str:
    action, search = e.get_action(), e.search_provider()
    now = _time(action["now"])

    if any(m["same_reference"] for m in search["matches"]):
        return "KEEP"  # the provider has our exact request
    if now < _time(action["release_after"]):
        return "WAIT"  # the request could still arrive
    if action["supports_keys"] and now < _time(action["resend_deadline"]):
        return "WAIT"  # the gateway is still resending safely by itself
    if search["status"] != "ok" or _time(search["complete_until"]) < _time(action["release_after"]):
        return "ASK"  # the search could have missed it
    if any(m["same_order"] and m["same_amount"] for m in search["matches"]):
        return "ASK"  # looks the same, but is not clearly ours
    return "RELEASE"


def _time(iso: str) -> datetime:
    return datetime.fromisoformat(iso)
