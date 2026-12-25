// Server-only code that talks to the gateway. The reviewer's token stays in an
// httpOnly cookie, so scripts in the page can never read it.
import { cookies } from "next/headers";
import { NextResponse } from "next/server";

export const COOKIE = "sendonce_token";

export async function callGateway(path: string, token: string, init: RequestInit = {}): Promise<Response> {
  const base = process.env.GATEWAY_URL;
  if (!base) throw new Error("GATEWAY_URL is not set");
  return fetch(base + path, {
    ...init,
    cache: "no-store",
    signal: AbortSignal.timeout(15_000),
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${token}` },
  });
}

// forward passes a request on with the signed-in reviewer's token.
export async function forward(path: string, init: RequestInit = {}): Promise<NextResponse> {
  const token = (await cookies()).get(COOKIE)?.value;
  if (!token) return NextResponse.json({ error: "unauthorized", message: "Sign in first" }, { status: 401 });
  try {
    const res = await callGateway(path, token, init);
    return NextResponse.json(await res.json(), { status: res.status });
  } catch {
    return NextResponse.json({ error: "gateway_unreachable", message: "The gateway did not answer" }, { status: 502 });
  }
}

// isJson rejects plain form posts from other sites, which cannot send JSON
// without the browser asking us first.
export const isJson = (r: Request) => r.headers.get("content-type")?.startsWith("application/json") ?? false;
