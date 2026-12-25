"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ApiError, getSession, listActions, signOut } from "@/lib/api";
import { STATES, type State } from "@/lib/types";
import { ActionDetail } from "./ActionDetail";
import { SignIn } from "./SignIn";

export function Console() {
  const queryClient = useQueryClient();
  const session = useQuery({
    queryKey: ["session"], queryFn: getSession,
    retry: (count, e) => !(e instanceof ApiError && e.status === 401) && count < 2,
  });

  if (session.isPending) return <p className="center">Loading…</p>;
  if (session.isError) {
    if (session.error instanceof ApiError && session.error.status === 401) return <SignIn />;
    return <p className="center error" role="alert">{session.error.message}</p>;
  }
  return (
    <>
      <header>
        <h1>SendOnce</h1>
        <span>{session.data.name}</span>
        <button type="button" onClick={async () => { await signOut(); queryClient.clear(); location.reload(); }}>
          Sign out
        </button>
      </header>
      <Actions />
    </>
  );
}

export function Actions() {
  const [state, setState] = useState<State>("UNKNOWN");
  const [selectedId, setSelectedId] = useState<string>();
  const { data, error, isPending } = useQuery({
    queryKey: ["actions", state], queryFn: () => listActions(state), refetchInterval: 5000,
  });
  const selected = data?.find((a) => a.id === selectedId);

  return (
    <main>
      <nav aria-label="Filter by state">
        {STATES.map((s) => (
          <button key={s} type="button" aria-pressed={s === state} onClick={() => { setState(s); setSelectedId(undefined); }}>
            {s === "UNKNOWN" ? "Needs review" : s[0] + s.slice(1).toLowerCase()}
          </button>
        ))}
      </nav>
      {error && <p className="error" role="alert">{error.message}</p>}
      {isPending && <p>Loading…</p>}
      {data?.length === 0 && (
        <p className="empty">{state === "UNKNOWN" ? "Nothing needs review." : "No actions in this state."}</p>
      )}
      <div className="columns">
        {!!data?.length && (
          <ul className="list">
            {data.map((a) => (
              <li key={a.id}>
                <button type="button" aria-current={a.id === selectedId} onClick={() => setSelectedId(a.id)}>
                  <b>{a.key}</b>
                  <span>{a.action} via {a.provider}</span>
                  <span>{a.reason ?? a.detail}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
        {selected ? <ActionDetail action={selected} /> : !!data?.length && <p className="empty">Select an action.</p>}
      </div>
    </main>
  );
}
