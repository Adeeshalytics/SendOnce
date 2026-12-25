# SendOnce

SendOnce aims to stop n8n workflows from repeating an external action, such as
a charge or an email, after a crash, retry or timeout.

It does not promise "exactly once". When it cannot prove what happened, it
marks the action UNKNOWN instead of guessing.

**Status:** project skeleton. Stage 1 (reproducing the problem) has not started.

- [Design and stages](docs/DESIGN.md)
- [Working rules](CLAUDE.md)

## Run locally

Needs Docker with Compose. Start n8n:

```
docker compose -f deploy/compose.yml up n8n
```

Then open http://localhost:5678.

`fakepay` is in the Compose file but cannot build until its Go code exists.
