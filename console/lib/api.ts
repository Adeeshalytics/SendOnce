import type { Action, State } from "./types";

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message); }
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, { ...init, headers: { "Content-Type": "application/json" } });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(res.status, body.message ?? `Request failed (${res.status})`);
  return body as T;
}

export const getSession = () => request<{ name: string; reviewer: boolean }>("/api/session");
export const signIn = (token: string) => request("/api/session", { method: "POST", body: JSON.stringify({ token }) });
export const signOut = () => request("/api/session", { method: "DELETE" });
export const listActions = (state: State) =>
  request<{ actions: Action[] }>(`/api/actions?state=${state}`).then((r) => r.actions);
export const releaseAction = (id: string, why: string, confirm: boolean) =>
  request<Action>(`/api/actions/${id}/release`, {
    method: "POST", body: JSON.stringify({ why, confirm_duplicate_risk: confirm }),
  });
export const confirmAction = (id: string, why: string) =>
  request<Action>(`/api/actions/${id}/confirm`, { method: "POST", body: JSON.stringify({ why }) });
