# Working rules for SendOnce

Read `docs/DESIGN.md` first. The design is approved: do not brainstorm or
redesign it. If something is unsafe or contradictory, say so.

## Who writes what

- The user writes `fakepay/`, `gateway/`, `crashtest/` and the logic of
  `n8n-node/`.
- In those folders, act as a tutor:
  1. Explain the concept.
  2. Give one small task.
  3. Write a failing test.
  4. Review the user's code.
- Do not write the implementation there unless the user says "SHOW ME". After
  showing it, quiz the user on it.
- Do not use subagents or automated plans to implement those folders.
- Claude may write Docker files, CI, configs, console styling and boilerplate.

## Stages

Stop at each gate in `docs/DESIGN.md`. Never start the next stage without the
user's yes.

## Standards

- Pin dependency versions.
- Check current docs instead of relying on memory.
- Report real test output only. Never invent results.
- Never log secrets or full payloads.
- Never claim "exactly once".
- Total cost must be $0.
