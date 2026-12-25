// Kills the real gateway process while charges are in flight, restarts it, and
// checks that no order was charged twice.
import { dc, post, waitFor, charges, sleep, FAKEPAY, GATEWAY, CALLER } from "./lib.mjs";

const ROUNDS = 4, ORDERS = 6;
await dc(["up", "-d", "--build", "fakepay", "gateway"]);
try {
  await Promise.all([waitFor(`${FAKEPAY}/healthz`), waitFor(`${GATEWAY}/healthz`)]);
  // Every reply takes 800 ms, so there is time to kill the gateway mid-send.
  await post(`${FAKEPAY}/admin/fault`, { mode: "timeout_after", count: 1e6, delay_ms: 800 });
  let bad = 0, interrupted = 0;
  const ends = {};
  for (let round = 0; round < ROUNDS; round++) {
    const bodies = ["fakepay", "fakepay-nokeys"].flatMap((provider) => Array.from({ length: ORDERS }, (_, i) => {
      const order = `${provider}-${round}-${i}`;
      return { provider, action: "charge", key: order, payload: { order_id: order, amount_cents: 100 } };
    }));
    const first = bodies.map((b, i) => sleep(i * 60).then(() => post(`${GATEWAY}/v1/actions`, b, CALLER)).catch(() => { interrupted++; }));
    await sleep(300 + round * 200);
    await dc(["kill", "-s", "KILL", "gateway"]);
    await Promise.all(first);
    await dc(["start", "gateway"]);
    await waitFor(`${GATEWAY}/healthz`);
    await Promise.all(bodies.map(async (b) => {
      let a = await post(`${GATEWAY}/v1/actions`, b, CALLER); // the caller retries
      for (let i = 0; i < 120 && !["SUCCEEDED", "FAILED"].includes(a.state); i++) {
        await sleep(250);
        a = await (await fetch(`${GATEWAY}/v1/actions/${a.id}`, { headers: CALLER })).json();
      }
      const n = (await charges(b.key)).length;
      ends[a.state] = (ends[a.state] ?? 0) + 1;
      if (n > 1 || (a.state === "SUCCEEDED" && n !== 1) || ["PENDING", "SENDING"].includes(a.state)) {
        bad++;
        console.log(`${b.key}: ${a.state}, charges: ${n}`);
      }
    }));
  }
  console.log(`kills: ${ROUNDS}, orders: ${ROUNDS * ORDERS * 2}, calls cut off by a kill: ${interrupted}, end states: ${JSON.stringify(ends)}, wrong: ${bad}`);
  const ok = bad === 0 && interrupted > 0;
  console.log(ok ? "Kill test passed" : "Kill test FAILED");
  process.exitCode = ok ? 0 : 1;
} finally {
  await dc(["down", "-v"]);
}
