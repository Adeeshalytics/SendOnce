# What each provider type allows

The gateway promises at most one charge per key, except after a human release.
How well it can settle an UNKNOWN depends on the provider.

| Provider type           | After a lost reply                                     | When a human is needed                    |
| ----------------------- | ------------------------------------------------------ | ----------------------------------------- |
| Idempotency keys        | Resends with the same key until the resend deadline    | After the deadline                        |
| No keys, but searchable | Looks it up. Finding it settles it; not finding it never does | Whenever the lookup finds nothing  |
| Neither                 | Stays UNKNOWN                                          | Always                                    |

## Known limits

- **Late send after a release, no keys.** A worker can pause just before
  sending. If a person then releases the action and a retry succeeds, the paused
  worker can still wake up and send. That is two charges.
- **Very late requests, with keys.** A key only protects until the provider
  forgets it. Stripe v1 can remove keys once they are 24 hours old, and the
  gateway stops resending at 20 hours. A request that arrives more than about 4
  hours late could therefore be treated as new.
- **Wrong confirmation.** If a person confirms an action that did not happen, it is
  never sent. The record shows who confirmed it and why.
- **Wrong business key.** The gateway cannot see that two different keys mean the
  same order. Build the key from the order, never from an n8n execution ID.
- **Rejections must be real.** 400, 401, 402, 403, 404 and 422 are read as "it did
  not happen". Check that this is true before adding a provider.

## Providers included

- `fakepay`: the test API, using idempotency keys.
- `fakepay-nokeys`: the same API, using lookup only.

There is no adapter for a real payment provider yet.
