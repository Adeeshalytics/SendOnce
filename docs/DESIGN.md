# SendOnce design

Status: approved. Change it only by explicit decision, not in passing.

## Goal

Stop n8n workflows from repeating an external action (charge, email) after a
crash, retry or timeout.

This is a portfolio project. The author must be able to explain every line of
the core without notes. Total cost must be $0.

## Parts

| Folder       | Language   | Purpose                                                          |
| ------------ | ---------- | ---------------------------------------------------------------- |
| `fakepay/`   | Go         | Fake payment API with controllable failures.                     |
| `gateway/`   | Go         | Records each action before sending it.                           |
| `crashtest/` | Go         | Seeded crash and retry runs, plus a checker.                     |
| `n8n-node/`  | TypeScript | Thin community node that calls the gateway.                      |
| `console/`   | TypeScript | Next.js, React Query, React Testing Library. Reviews UNKNOWNs.   |
| `agent/`     | Python     | ADK agent that recommends what to do with an UNKNOWN.            |
| `deploy/`    | -          | Docker Compose now, Cloud Run in stage 5.                        |

## Guarantee

At most one charge per key, except after a human release, with the limits
documented here. Never say "exactly once".

Known limit: without provider idempotency keys, a late send stays possible
after a human release. The console must warn about this.

## Gateway rules

1. **Input:** business key, provider, action, payload.
   - A key is unique per authenticated caller + provider + action + business
     key. The action may include a purpose, such as `charge:deposit`.
   - The document ID is a hash of an unambiguous encoding of these fields.
   - Same key and same payload returns the saved result. If the state is
     FAILED, it starts a new attempt instead (rule 3).
   - Same key and different payload returns 409, except after FAILED with
     reason REJECTED.
   - If there is no result yet, return 202 with the current state. Never start
     a second send.
2. **States:** PENDING, SENDING, SUCCEEDED, FAILED, UNKNOWN.
   - Save SENDING before calling the provider.
   - An expired PENDING may be claimed in a transaction, because SENDING is
     always saved before any send.
   - An expired SENDING becomes UNKNOWN, never PENDING.
3. **FAILED** only when the action provably did not happen, or when a human
   releases an UNKNOWN. A timeout, dropped connection or 5xx after sending is
   UNKNOWN. A repeat call moves FAILED to PENDING as a new attempt. Always
   record the reason:

   | Reason              | Provider key on the next attempt | Changed payload |
   | ------------------- | -------------------------------- | --------------- |
   | `NOT_SENT`          | Keep the old key                 | 409             |
   | `REJECTED`          | New key                          | Allowed         |
   | `RELEASED_BY_HUMAN` | Keep the old key                 | 409             |

4. **UNKNOWN:** never blindly resend.
   - Resend only with a provider-supported idempotency key. Otherwise look it
     up. If unsettled, wait for a human.
   - "Not found" never settles an UNKNOWN, for any provider, because the request
     could still arrive. It is only evidence for the human, and only once the
     lease, the request timeout and a safety margin have all passed.
   - Each provider sets a resend deadline, counted from the saved first-send
     time. Stripe v1: 20 hours, below its 24-hour minimum.
   - The deadline applies to UNKNOWN and `RELEASED_BY_HUMAN`, not to
     `NOT_SENT`, which means the gateway itself knows the request never left.
     A new provider key after `REJECTED` restarts the clock.
   - Without provider keys the deadline is zero, so every release needs the
     confirmation.
   - If a resend is refused or cannot connect, the action stays UNKNOWN: an
     earlier request with the same key may still have worked.
   - After the deadline, never resend automatically. Block human release to
     retry unless the person confirms the duplicate risk.
   - A release is refused until that same waiting period has passed.
   - Record who released an UNKNOWN, when and why.
   - A reviewer can also confirm that an UNKNOWN did happen. It becomes SUCCEEDED
     for good and is never sent again. Record who confirmed it, when and why.
5. **Leases:** workers hold a lease with an increasing version.
   - Reject stale updates.
   - Check the lease right before sending, and set a hard request timeout.
6. **Storage** sits behind an interface: in-memory for unit tests, Firestore
   (emulator locally) for real use. State changes are transactional. Gateway
   records are never auto-deleted in version 1.
7. **Security:** callers are authenticated. Never log secrets or full payloads.
   Auditors can read every action but release none. Only reviewers release or
   confirm.
8. **Honest claims:** document what each provider type allows.
9. **Disconnects:** if n8n disconnects, the gateway must not cancel a provider
   call that is already in progress.

## n8n node rules

- Do not treat 202 as success. Poll, then stop the workflow with a clear error
  if the state is UNKNOWN.
- Reject an empty business key. Warn if it looks like an n8n execution ID.

## Stages

Each stage has a gate that must pass before the next one starts.

1. **Reproduce:** plain n8n charges fakepay more than once for one order.
2. **Gateway:**
   - With no faults: exactly one charge, ending in SUCCEEDED.
   - With the timeout fault: at most one charge, ending in SUCCEEDED, FAILED or
     UNKNOWN.
3. **Crash tests:** 1,000 seeded runs pass and a planted bug is caught.
   - Report the UNKNOWN rate.
   - Fail if any action is stuck in PENDING or SENDING.
   - Include a named test where a worker pauses during SENDING and sends late,
     with and without provider keys. Without keys, record the duplicate as a
     known limit.
4. **n8n node:** works on a fresh n8n install in under 5 minutes.
5. **Console and Cloud Run demo.**
6. **ADK agent:** gathers evidence on UNKNOWNs and only recommends. The author
   approves. Compare it with a rule-based baseline on 50 labelled cases.
7. **Outside users and write-up.**
