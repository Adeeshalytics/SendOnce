# Try SendOnce in n8n

This runs n8n, the gateway, the review console and a fake payment API on your own
computer. No real money is involved. You need Git and Docker with Compose.

## 1. Start everything

```
git clone https://github.com/Adeeshalytics/SendOnce.git
cd SendOnce
docker compose -f deploy/compose.yml up -d --build
```

The first start downloads several images, so it can take a while.

## 2. Install the node

1. Open http://localhost:5678 and create the owner account. It exists only in this
   local n8n.
2. Go to **Settings > Community nodes** and choose **Install a community node**.
3. Enter `n8n-nodes-sendonce`, tick the box about the risks, and choose **Install**.

## 3. Build a workflow

1. Create a workflow with a manual trigger, and add the **SendOnce** node after it.
2. In the node, create a credential:
   - **Gateway URL:** `http://gateway:8090`. Do not use `localhost`, which from inside n8n
     means n8n itself.
   - **Token:** `local-only-caller-token`
3. Fill in the node:
   - **Business Key:** `order-1001`
   - **Provider:** `fakepay`
   - **Action:** `charge`
   - **Payload:** `{"order_id": "order-1001", "amount_cents": 5000}`

## 4. Try three cases

For cases 2 and 3, change the order in **both** the Business Key and the Payload, and set
the Provider to `fakepay-nokeys`. Orders that start with `test-` fail on purpose.

| Case | Order | What should happen |
| ---- | ----- | ------------------ |
| 1. Run the same order twice | `order-1001` | Both runs succeed, with one charge |
| 2. The reply is lost after charging | `test-drop_after-1` | The run succeeds, with one charge |
| 3. No reply, and no charge | `test-timeout_before-1` | After about a minute the run stops and says the result is UNKNOWN |

To see the charges for an order, open
http://localhost:8080/charges?order_id=order-1001 and change the order in the address.

## 5. Review the UNKNOWN

1. Open http://localhost:3000 and sign in with `local-only-reviewer-token`.
2. Select `test-timeout_before-1` and read the evidence.
3. Say what you found. The charges page shows no charge, so choose **It did not happen**,
   write what you checked, tick the box, and release it.

If you run this order again, it becomes UNKNOWN again, because this test order never gets
a reply.

## 6. Stop

```
docker compose -f deploy/compose.yml down
```

Add `-v` to also delete this n8n's data, including its workflows and account.

## Tell us what happened

[Open an issue](https://github.com/Adeeshalytics/SendOnce/issues) and say where you got
stuck, what confused you, and whether you would use this for a real workflow. "No, because"
is as useful as "yes".
