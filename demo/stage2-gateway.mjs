// Runs the Stage 1 failure through the gateway, with and without provider keys.
import { dc, post, waitFor, charges, runWorkflow, workflow, httpNode, pool, sleep, FAKEPAY, GATEWAY, CALLER } from "./lib.mjs";

await dc(["up", "-d", "--build", "fakepay", "gateway"]);
try {
  await Promise.all([waitFor(`${FAKEPAY}/healthz`), waitFor(`${GATEWAY}/healthz`)]);
  const cases = ["fakepay", "fakepay-nokeys"].flatMap((provider) => ["none", "timeout_after", "drop_after"].map((mode) => ({ provider, mode })));
  const passed = await pool(cases.map(({ provider, mode }) => async () => {
    const order = `${provider}-${mode}`;
    await post(`${FAKEPAY}/admin/fault`, { order_id: order, mode, count: 1, delay_ms: 5000 });
    const body = { provider, action: "charge", key: order, payload: { order_id: order, amount_cents: 5000 } };
    const run = await runWorkflow(workflow(httpNode("http://gateway:8090/v1/actions", body, CALLER)));

    // The same key and payload returns the existing action; then only read it.
    let a = await post(`${GATEWAY}/v1/actions`, body, CALLER);
    for (let i = 0; i < 60 && !["SUCCEEDED", "FAILED"].includes(a.state); i++) {
      await sleep(250);
      a = await (await fetch(`${GATEWAY}/v1/actions/${a.id}`, { headers: CALLER })).json();
    }
    const n = (await charges(order)).length;
    console.log(`${provider}, ${mode}: ended ${a.state} (${a.detail}), charges: ${n}`);
    if (!run.ok) console.log(run.output);
    return mode === "none" ? n === 1 && a.state === "SUCCEEDED" : n <= 1 && ["SUCCEEDED", "FAILED", "UNKNOWN"].includes(a.state);
  }));
  const ok = passed.every(Boolean);
  console.log(ok ? "Stage 2 gate passed" : "Stage 2 gate FAILED");
  process.exitCode = ok ? 0 : 1;
} finally {
  await dc(["down", "-v"]);
}
