// Shows plain n8n charging one order more than once.
import { dc, post, waitFor, charges, runWorkflow, workflow, httpNode, pool, FAKEPAY } from "./lib.mjs";

await dc(["up", "-d", "--build", "fakepay"]);
try {
  await waitFor(`${FAKEPAY}/healthz`);
  const cases = [
    { name: "no fault", order: "order-1", mode: "none", want: (n) => n === 1 },
    { name: "first reply lost after charging", order: "order-2", mode: "timeout_after", want: (n) => n > 1 },
  ];
  const passed = await pool(cases.map((c) => async () => {
    await post(`${FAKEPAY}/admin/fault`, { order_id: c.order, mode: c.mode, count: 1, delay_ms: 5000 });
    const run = await runWorkflow(workflow(httpNode("http://fakepay:8080/charges", { order_id: c.order, amount_cents: 5000 })));
    const n = (await charges(c.order)).length;
    console.log(`${c.name}: n8n says ${run.ok ? "success" : "failure"}, charges for ${c.order}: ${n}`);
    if (!run.ok) console.log(run.output);
    return run.ok && c.want(n);
  }));
  const ok = passed.every(Boolean);
  console.log(ok ? "Reproduced: one order, charged more than once" : "NOT reproduced");
  process.exitCode = ok ? 0 : 1;
} finally {
  await dc(["down", "-v"]);
}
