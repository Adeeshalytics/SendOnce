// Shared helpers for the demo scripts. They use a separate Compose project, so
// they never touch your own n8n data.
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const compose = fileURLToPath(new URL("../deploy/compose.yml", import.meta.url));
const workflows = fileURLToPath(new URL("./workflows", import.meta.url));
export const FAKEPAY = "http://127.0.0.1:18080";
const env = { ...process.env, FAKEPAY_PORT: "18080", N8N_PORT: "15678", GATEWAY_PORT: "18090" };

export function dc(args, { allowFail = false } = {}) {
  const r = spawnSync("docker", ["compose", "-p", "sendonce-demo", "-f", compose, ...args], { env, encoding: "utf8" });
  if (r.status !== 0 && !allowFail) throw new Error(`docker compose ${args[0]} failed:\n${r.stderr}${r.stdout}`);
  return r;
}

export async function post(url, body, headers = {}) {
  const r = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json", ...headers }, body: JSON.stringify(body ?? {}) });
  if (!r.ok) throw new Error(`POST ${url}: ${r.status} ${await r.text()}`);
  return r.status === 204 ? null : r.json();
}

export async function waitFor(url) {
  for (let i = 0; i < 60; i++) {
    try { if ((await fetch(url)).ok) return; } catch { /* not up yet */ }
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`${url} did not start`);
}

export const charges = async (order) => (await fetch(`${FAKEPAY}/charges?order_id=${order}`)).json();

// Imports a workflow into a throwaway n8n container and runs it once.
export function runWorkflow(file, id, extraArgs = []) {
  const r = dc(["run", "--rm", "--no-deps", "-T", "-v", `${workflows}:/demo:ro`, ...extraArgs, "--entrypoint", "sh", "n8n", "-c",
    `n8n import:workflow --input=/demo/${file} >/dev/null 2>&1 && n8n execute --id=${id}`], { allowFail: true });
  return { ok: r.status === 0, output: r.stdout + r.stderr };
}
