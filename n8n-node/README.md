# n8n-nodes-sendonce

An n8n node that runs an external action, such as a charge, through a
[SendOnce](https://github.com/Adeeshalytics/SendOnce) gateway. If the workflow
is retried, the gateway returns the earlier result instead of acting again.

It does not promise "exactly once". When the result cannot be proven, the node
stops the workflow and says the result is UNKNOWN.

## Install

This is an unverified community node. n8n 3 blocks those by default, so start
n8n with `N8N_UNVERIFIED_PACKAGES_ENABLED=true`. Then open **Settings >
Community nodes > Install** and enter `n8n-nodes-sendonce`.

It is not on npm yet. Until then, build it with `npm install && npm run build
&& npm pack`, and install the `.tgz` file in `~/.n8n/nodes`.

## Credentials

- **Gateway URL:** the address n8n uses to reach the gateway, such as
  `http://gateway:8090`
- **Token:** a caller token from the gateway's `GATEWAY_CALLERS` setting

## Use

| Field        | What to enter                                                             |
| ------------ | ------------------------------------------------------------------------- |
| Business Key | The order ID or similar. Never the n8n execution ID: it changes on a rerun |
| Provider     | A provider set up in the gateway                                          |
| Action       | `charge`, or `charge:deposit` when one order needs several                |
| Payload      | The JSON object to send                                                   |
| Max Wait     | How long to wait for a final result                                       |

## What happens

| Gateway state after waiting | The node                                          |
| --------------------------- | ------------------------------------------------- |
| SUCCEEDED                   | Returns the action and the provider's answer      |
| FAILED                      | Stops. Running it again starts a new attempt      |
| UNKNOWN                     | Stops. Review it in the console; do not repeat it by hand |
| PENDING or SENDING          | Stops. Running it again with the same key is safe |
