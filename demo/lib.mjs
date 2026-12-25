// Shared helpers for the demo scripts. They use a separate Compose project and
// throwaway n8n containers, so they never touch your own n8n data.
import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";

const compose = fileURLToPath(new URL("../deploy/compose.yml", import.meta.url));
export const FAKEPAY = "http://127.0.0.1:18080";
export const GATEWAY = "http://127.0.0.1:18090";
export const CALLER = { Authorization: "Bearer local-only-caller-token" };
export const REVIEWER = { Authorization: "Bearer local-only-reviewer-token" };

// Short timings, so the demos do not have to wait for the real ones.
const env = {
  ...process.env, FAKEPAY_PORT: "18080", N8N_PORT: "15678", GATEWAY_PORT: "18090", FIRESTORE_PORT: "18085",
  SEND_TIMEOUT: "2s", LEASE: "5s", MARGIN: "2s", CHECK_EVERY: "1s", RECOVER_EVERY: "500ms",
};

export function dc(args, { input = "", allowFail = false } = {}) {
  return new Promise((resolve, reject) => {
    const p = spawn("docker", ["compose", "-p", "sendonce-demo", "-f", compose, ...args], { env });
    let output = "";
    p.stdout.on("data", (d) => (output += d));
    p.stderr.on("data", (d) => (output += d));
    p.on("error", reject);
    p.on("close", (code) => (code === 0 || allowFail ? resolve({ ok: code === 0, output })
      : reject(new Error(`docker compose ${args[0]} failed:\n${output}`))));
    p.stdin.end(input);
  });
}

export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

export async function post(url, body, headers = {}) {
  const r = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json", ...headers }, body: JSON.stringify(body ?? {}) });
  if (!r.ok) throw new Error(`POST ${url}: ${r.status} ${await r.text()}`);
  return r.status === 204 ? null : r.json();
}

export async function waitFor(url) {
  for (let i = 0; i < 120; i++) {
    try { if ((await fetch(url)).ok) return; } catch { /* not up yet */ }
    await sleep(250);
  }
  throw new Error(`${url} did not start`);
}

export const charges = async (order) => (await fetch(`${FAKEPAY}/charges?order_id=${order}`)).json();

// A workflow with one node after a manual start.
export const workflow = (node, extra = {}) => ({
  id: "demoWorkflow0001", name: "Demo", active: false, settings: { executionOrder: "v1" },
  nodes: [
    { id: "a1", name: "Start", type: "n8n-nodes-base.manualTrigger", typeVersion: 1, position: [0, 0], parameters: {} },
    { id: "a2", name: "Charge", position: [220, 0], ...node },
  ],
  connections: { Start: { main: [[{ node: "Charge", type: "main", index: 0 }]] } }, ...extra,
});

// An ordinary HTTP Request node with a 1 second timeout and Retry On Fail.
export const httpNode = (url, body, headers = {}) => ({
  type: "n8n-nodes-base.httpRequest", typeVersion: 4.2, retryOnFail: true, maxTries: 3, waitBetweenTries: 500,
  parameters: {
    method: "POST", url, sendBody: true, specifyBody: "json", jsonBody: JSON.stringify(body), options: { timeout: 1000 },
    sendHeaders: true, headerParameters: { parameters: Object.entries(headers).map(([name, value]) => ({ name, value })) },
  },
});

// Hides a shell command's output unless it fails.
export const quiet = (cmd) => `{ { ${cmd}; } >/tmp/step.log 2>&1 || { cat /tmp/step.log; exit 1; }; }`;

// Imports a workflow into a throwaway n8n container and runs it once.
// args are extra docker options and setup is a shell command to run first.
export const runWorkflow = (wf, { args = [], setup = "true" } = {}) => dc(["run", "--rm", "--no-deps", "-T", "-e", "N8N_USER_FOLDER=/tmp",
  ...args, "--entrypoint", "sh", "n8n", "-c",
  `cat > /tmp/w.json && ${setup} && ${quiet("n8n import:workflow --input=/tmp/w.json")} && ` + "n8n execute --id=demoWorkflow0001"],
{ input: JSON.stringify([wf]), allowFail: true });

// Runs jobs a few at a time: each n8n container needs a few hundred MB.
export async function pool(jobs, size = 3) {
  const out = [];
  let next = 0;
  await Promise.all(Array.from({ length: size }, async () => {
    while (next < jobs.length) { const i = next++; out[i] = await jobs[i](); }
  }));
  return out;
}
