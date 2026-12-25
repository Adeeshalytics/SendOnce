# SendOnce

SendOnce aims to stop n8n workflows from repeating an external action, such as
a charge or an email, after a crash, retry or timeout.

It does not promise "exactly once". When it cannot prove what happened, it
marks the action UNKNOWN instead of guessing.

- [Design and stages](docs/DESIGN.md)
- [Working rules](CLAUDE.md)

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
