# How the core works

A guide to reading and explaining the gateway. Start with
[`engine.go`](../gateway/engine.go): it holds every rule. The other files support it.

| File           | Job                                                            |
| -------------- | -------------------------------------------------------------- |
| `action.go`    | The record, its states, its ID and the payload hash            |
| `store.go`     | The storage interface, and the in-memory version               |
| `firestore.go` | The Firestore version                                          |
| `provider.go`  | Calls fakepay and turns the answer into one of four outcomes   |
| `engine.go`    | Decides what happens next                                      |
| `http.go`      | Tokens, routes and what callers may see                        |

## The life of one charge

1. **Submit** hashes caller, provider, action and business key into an ID. In one
   transaction it creates the record as PENDING.
2. **send** saves SENDING, in a second transaction. Only then does it call the
   provider. This order is the main idea: if the process dies, the record already
   says that a request may have left.
3. **settle** saves the outcome:

| What the provider call showed         | New state                  |
| ------------------------------------- | -------------------------- |
| 200 or 201                            | SUCCEEDED                  |
| 400, 401, 402, 403, 404, 422          | FAILED, `REJECTED`         |
| No connection was ever made           | FAILED, `NOT_SENT`         |
| Timeout, dropped connection, 5xx, 409 | UNKNOWN                    |

4. **Recover** runs regularly and picks up whatever is due:

| It finds         | It does                                                              |
| ---------------- | -------------------------------------------------------------------- |
| Expired PENDING  | Sends it. SENDING was never saved, so nothing left                   |
| Expired SENDING  | Marks it UNKNOWN. A request may have left                            |
| UNKNOWN, keys    | Sends again with the same provider key, until the deadline           |
| UNKNOWN, no keys | Looks it up. Found means SUCCEEDED. Not found changes nothing        |

## Questions you should be able to answer

**Why save SENDING before the call, and not after?**
If the process died between the call and the save, the record would say PENDING, and
recovery would send a second time.

**Why is a timeout not a failure?**
"The request never arrived" and "it worked but the reply was lost" look the same to
the sender. Calling it a failure would invite a second charge.

**What does the lease version do?**
Every new owner raises it. When a slow worker tries to save, its old version no longer
matches, so the save is refused. It protects the record. It cannot stop a request that
has already left.

**Why check the lease again right before sending?**
The whole call must fit inside the lease. Otherwise another worker could take over
while the request is still running.

**How does the gateway know that a request never left?**
`provider.go` asks Go's HTTP client to report when it gets a connection. No connection
means that no byte was sent.

**Why does a refused resend stay UNKNOWN?**
The refusal is about the second request. The first may still have worked. The field
`FirstSendAt` remembers that something may have left with this key.

**Why does REJECTED get a new provider key, but NOT_SENT keep the old one?**
A provider may remember the rejected key and repeat its refusal forever. After NOT_SENT
the key was never used, so it is still good.

**Why must a release wait, but not a confirmation?**
A release says "it did not happen", and a request still on its way could prove that wrong.
A confirmation says "it happened", which nothing that arrives later can undo.

**Why not "exactly once"?**
The gateway and the provider are two systems, and a reply between them can always be
lost. The gateway can avoid a second send, or it can guarantee that the send happens.
Without help from the provider it cannot do both.

**What happens if n8n disconnects?**
`context.WithoutCancel` separates the provider call from the caller's connection, so
the call finishes and its result is saved.

## Try it yourself

- `go run . -runs 1 -seed 42 -v` in `crashtest/` prints one run step by step.
- Add `-bug resend-expired` to see what goes wrong when SENDING is not trusted.
- Change one rule in `engine.go`, and predict which test fails before you run it.
