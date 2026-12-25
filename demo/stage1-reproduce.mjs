// Shows plain n8n charging one order more than once.
import { dc, post, waitFor, charges, runWorkflow, FAKEPAY } from "./lib.mjs";

dc(["up", "-d", "--build", "fakepay"]);
try {
  await waitFor(`${FAKEPAY}/healthz`);
  let failed = false;
  for (const [name, fault, bad] of [
    ["no fault", { mode: "none", count: 0 }, false],
    ["first reply lost after charging", { mode: "timeout_after", count: 1, delay_ms: 5000 }, true],
  ]) {
    await post(`${FAKEPAY}/admin/reset`);
    await post(`${FAKEPAY}/admin/fault`, fault);
    const run = runWorkflow("plain-charge.json", "plainCharge00001");
    const n = (await charges("order-123")).length;
    console.log(`${name}: n8n says ${run.ok ? "success" : "failure"}, charges for order-123: ${n}`);
    if (!run.ok || (bad ? n < 2 : n !== 1)) { failed = true; console.log(run.output); }
  }
  console.log(failed ? "NOT reproduced" : "Reproduced: one order, charged more than once");
  process.exitCode = failed ? 1 : 0;
} finally {
  dc(["down", "-v"]);
}
