# Working rules for SendOnce

Read `docs/DESIGN.md` first. The design is approved: do not brainstorm or
redesign it. If something is unsafe or contradictory, say so.

## How work happens

- Work on a branch, open a pull request, check it, then merge to `main`.
- Continue from stage to stage. Stop only when something needs the owner, such
  as an account, billing, an API key or publishing.
- Keep the core small and plain enough that the owner can explain every line.

## Standards

- Pin dependency versions.
- Check current docs instead of relying on memory.
- Report real test output only. Never invent results.
- Never log secrets or full payloads.
- Never claim "exactly once".
- Total cost must be $0.
