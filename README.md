# SendOnce

SendOnce aims to stop n8n workflows from repeating an external action, such as
a charge or an email, after a crash, retry or timeout.

It does not promise "exactly once". When it cannot prove what happened, it
marks the action UNKNOWN instead of guessing.

- [Try it in n8n](docs/TRY-IT.md)
- [How the core works](docs/HOW-IT-WORKS.md)
- [Design and stages](docs/DESIGN.md)
- [Provider limits](docs/PROVIDERS.md)
- [Write-up](docs/WRITEUP.md)

## Status

| Stage | State |
| ----- | ----- |
| 1. Reproduce the double charge | Done |
| 2. Gateway | Done |
| 3. Crash tests | Done |
| 4. n8n node | Done: [on npm](https://www.npmjs.com/package/n8n-nodes-sendonce); not verified by n8n |
| 5. Console and Cloud Run | Console done; Cloud Run script written but not run |
| 6. Review agent | Done: 42 of 50 made-up cases right, against 37 for simple rules |
| 7. Outside users and write-up | Draft write-up; no outside users yet |

## The problem, reproduced

Needs Docker with Compose, and Node.js 24.

```
node demo/stage1-reproduce.mjs
```

This runs a real n8n workflow that charges one order through a fake payment
API. The API records the charge but its first reply is lost, so n8n retries:

```
no fault: n8n says success, charges for order-123: 1
first reply lost after charging: n8n says success, charges for order-123: 2
Reproduced: one order, charged more than once
```

n8n reports success, and the customer has paid twice.

## The same failure through the gateway

```
node demo/stage2-gateway.mjs
```

The gateway records the action before sending it. When a reply is lost, it
marks the action UNKNOWN and then resends with the same provider key, or looks
the charge up if the provider has no keys. Each case below ends with one charge:

```
fakepay, timeout_after: ended SUCCEEDED (provider answered 201), charges: 1
fakepay, drop_after: ended SUCCEEDED (provider answered 201), charges: 1
fakepay-nokeys, timeout_after: ended SUCCEEDED (found by lookup), charges: 1
fakepay-nokeys, drop_after: ended SUCCEEDED (found by lookup), charges: 1
```

What it can and cannot promise depends on the provider: see
[provider limits](docs/PROVIDERS.md).

## Crash tests

```
cd crashtest
go run . -runs 1000                     # simulated crashes, pauses and network faults
go run . -runs 1000 -bug resend-expired # plant a bug; the checker must catch it
go run . -runs 1 -seed 42 -v            # replay one run step by step
```

Results for seeds 1 to 1,000:

| Provider        | Runs | SUCCEEDED | FAILED | UNKNOWN     | Stuck |
| --------------- | ---- | --------- | ------ | ----------- | ----- |
| With keys       | 493  | 478       | 12     | 3 (0.6%)    | 0     |
| Without keys    | 507  | 346       | 20     | 141 (27.8%) | 0     |

- No run broke the promise. A person released an UNKNOWN in 101 runs, and 5 of
  those ended with more than one charge: the documented limit. In 63 runs a person
  confirmed that it had happened.
- The checker caught the planted bug `resend-expired` in 81 runs and
  `timeout-is-failure` in 191.
- The UNKNOWN rate reflects the simulated faults, which are far more common than
  in real life.

`node demo/stage3-kill.mjs` kills the real gateway process mid-send. In the last
run, 4 kills cut off 38 calls, and all 48 orders ended with one charge each.

## The n8n node

[`n8n-node/`](n8n-node/README.md) is a community node that calls the gateway,
waits for a result, and stops the workflow with a clear error on UNKNOWN.

```
node demo/stage4-node.mjs 0.1.1
```

This installs version 0.1.1 from npm in fresh n8n containers and runs five cases. Each
install and run took 47 to 62 seconds in the last run. To test a local build instead,
run `npm ci && npm run build` in `n8n-node/`, and leave out the version.

## The review console

```
docker compose -f deploy/compose.yml up --build
```

Open http://localhost:3000 and sign in with `local-only-reviewer-token`, a token
that only exists in the local Compose file. The console lists UNKNOWN actions,
shows the evidence and history, and asks the reviewer what they found:

- **It happened:** mark it as succeeded. It is never sent again.
- **It did not happen:** release it for retry.

Either way it records who decided, when and why.

To create an UNKNOWN, submit a charge with the test order `test-timeout_before-1`:

```
curl -X POST http://localhost:8090/v1/actions \
  -H "Authorization: Bearer local-only-caller-token" \
  -d '{"provider":"fakepay-nokeys","action":"charge","key":"test-timeout_before-1","payload":{"order_id":"test-timeout_before-1","amount_cents":100}}'
```

A Cloud Run script is in [`deploy/cloudrun/`](deploy/cloudrun/deploy.sh). It has
not been run yet. It needs a Google Cloud project with billing turned on, and staying within
the free limits is not guaranteed.

## The review agent

[`agent/`](agent/README.md) gathers evidence about an UNKNOWN and recommends KEEP,
WAIT, RELEASE or ASK. It can only read: the gateway refuses to let its token
release or confirm anything. On 50 made-up cases:

| Approach                       | Correct | Unsafe releases |
| ------------------------------ | ------- | --------------- |
| Simple rules                   | 37      | 9               |
| Agent, `gemini-3.5-flash-lite` | 42      | 0               |

This is one run, and the cases favour the agent, because it can read notes and the rules
cannot. [Read the details](agent/README.md#comparison) before trusting the numbers.

## Licence

[MIT](LICENSE), for everything in this repository. n8n itself is not included and has its
own licence.
