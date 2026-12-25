// Installs the SendOnce node into fresh n8n containers and runs it.
// Default: the local build. With a version, such as 0.1.0: that version from npm.
import { execSync } from "node:child_process";
import { mkdtempSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { dc, post, waitFor, charges, runWorkflow, workflow, pool, quiet, FAKEPAY, GATEWAY } from "./lib.mjs";

const nodeDir = fileURLToPath(new URL("../n8n-node", import.meta.url));
const pack = mkdtempSync(join(tmpdir(), "sendonce-"));
const version = process.argv[2];
if (version && !/^\d+\.\d+\.\d+$/.test(version)) throw new Error("the version must look like 0.1.0");
if (!version) execSync(`npm pack --silent --pack-destination "${pack}"`, { cwd: nodeDir }); // needs "npm run build" first
const source = version ? `n8n-nodes-sendonce@${version}` : "/pack/*.tgz";
console.log(`Installing ${version ? `${source} from npm` : "the local build"}`);
writeFileSync(join(pack, "credentials.json"), JSON.stringify([{
  id: "cred1", name: "Local gateway", type: "sendOnceApi",
  data: { baseUrl: "http://gateway:8090", token: "local-only-caller-token" },
}]));

await dc(["up", "-d", "--build", "fakepay", "gateway"]);
try {
  await Promise.all([waitFor(`${FAKEPAY}/healthz`), waitFor(`${GATEWAY}/healthz`)]);
  const cases = [
    { provider: "fakepay", mode: "none", ok: true, charges: 1 },
    { provider: "fakepay", mode: "timeout_after", ok: true, charges: 1 },
    { provider: "fakepay", mode: "reject", ok: false, says: "The action failed: REJECTED", charges: 0 },
    { provider: "fakepay-nokeys", mode: "drop_after", ok: true, charges: 1 },
    { provider: "fakepay-nokeys", mode: "timeout_before", ok: false, says: "The result is UNKNOWN", charges: 0 },
  ];
  const passed = await pool(cases.map((c) => async () => {
    const order = `${c.provider}-${c.mode}`;
    await post(`${FAKEPAY}/admin/fault`, { order_id: order, mode: c.mode, count: 1, delay_ms: 5000 });
    const node = {
      type: "n8n-nodes-sendonce.sendOnce", typeVersion: 1, credentials: { sendOnceApi: { id: "cred1", name: "Local gateway" } },
      parameters: { operation: "run", key: order, provider: c.provider, action: "charge", maxWait: 15,
        payload: JSON.stringify({ order_id: order, amount_cents: 5000 }) },
    };
    const started = Date.now();
    const run = await runWorkflow(workflow(node), {
      // n8n creates its rotating encryption key when the server first starts.
      // These containers only use the CLI, so they need the plain key instead.
      args: ["-v", `${pack}:/pack:ro`, "-e", "N8N_UNVERIFIED_PACKAGES_ENABLED=true", "-e", "N8N_ENV_FEAT_ENCRYPTION_KEY_ROTATION=false"],
      setup: `(${quiet(`mkdir -p /tmp/.n8n/nodes && cd /tmp/.n8n/nodes && npm install --omit=peer --no-audit --no-fund ${source}`)}) && ${quiet("n8n import:credentials --input=/pack/credentials.json")}`,
    });
    const seconds = Math.round((Date.now() - started) / 1000);
    const n = (await charges(order)).length;
    const good = run.ok === c.ok && n === c.charges && (!c.says || run.output.includes(c.says));
    console.log(`${order}: n8n ${run.ok ? "succeeded" : "stopped"}${c.says ? ` ("${c.says}")` : ""}, charges: ${n}, fresh install and run: ${seconds}s ${good ? "" : "<- WRONG"}`);
    if (!good) console.log(run.output.slice(-3000));
    return good && seconds < 300;
  }));
  const ok = passed.every(Boolean);
  console.log(ok ? "Stage 4 gate passed" : "Stage 4 gate FAILED");
  process.exitCode = ok ? 0 : 1;
} finally {
  await dc(["down", "-v"]);
  rmSync(pack, { recursive: true });
}
