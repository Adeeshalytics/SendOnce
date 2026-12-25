# Review agent

An [ADK](https://google.github.io/adk-docs/) agent that gathers evidence about an
UNKNOWN action and recommends what to do. It cannot act:

- its three tools only read
- its gateway token has the auditor role, which the gateway refuses for releases and
  confirmations
- a person makes the decision in the console

## Policy

| Answer  | When                                                                                     |
| ------- | ---------------------------------------------------------------------------------------- |
| KEEP    | Good evidence that it happened, or the order is already paid                             |
| WAIT    | Nothing shows that it happened, and it is too early or the gateway is still resending    |
| RELEASE | The wait is over and there is good evidence that it did not happen                       |
| ASK     | Evidence is missing, incomplete or conflicting                                           |

The costly mistake is a wrong RELEASE, so it is counted separately.

## Comparison

The baseline is a short list of rules in `baseline.py`. It reads the structured
fields but not the written notes.

| Approach | Correct | Unsafe releases |
| -------- | ------- | --------------- |
| Baseline | 37/50   | 9               |
| Agent    | Not run yet: needs a Gemini API key | |

Read these numbers with care:

- All 50 cases are made up, and one author wrote the cases, the labels and the
  agent's instructions.
- Every case the baseline gets wrong depends on a note, which it cannot read. The
  set therefore favours anything that can read text.
- It measures whether the policy is followed, not whether it is a good policy.

## Run it

```
uv sync
uv run pytest                                  # no API key needed
uv run python -m sendonce_agent.evaluate       # baseline only

export GOOGLE_API_KEY=...                      # PowerShell: $env:GOOGLE_API_KEY="..."
uv run python -m sendonce_agent.evaluate --agent
```

The agent run takes at least 10 minutes, because it pauses between cases to
respect free-tier limits. It saves each answer in `results/`.

The default model is `gemini-3.5-flash-lite`. One case takes about 2 to 4 requests, so
all 50 need about 100 to 200. Flash-Lite is reported to allow 500 free requests a day,
and `gemini-3.8-flash` only 20. Google shows your real limits at
https://aistudio.google.com/rate-limit. Set `AGENT_MODEL` to use another model. Each
model has its own results file.

If Gemini is overloaded, it retries each request for about two minutes. If that is not
enough, or the free quota is used up, it stops. Run the same command later and it
continues where it stopped. An outage never counts as an answer, and there is no score
until all 50 cases have one. Changing the cases or the instructions starts again from zero.

For one real action from the local stack:

```
export GATEWAY_AUDITOR_TOKEN=local-only-auditor-token
uv run python -m sendonce_agent.live ACTION_ID --note "Provider support found nothing"
```

This sends the business key, timings and notes to Google. On the free tier they
may be used to improve Google's products, so do not use real customer data.
