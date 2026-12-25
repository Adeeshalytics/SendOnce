"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { releaseAction } from "@/lib/api";
import type { Action } from "@/lib/types";
import { useNow } from "./useNow";

export function ReleaseForm({ action }: { action: Action }) {
  const [why, setWhy] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const queryClient = useQueryClient();
  const now = useNow();
  const { supports_keys, needs_confirmation, release_after } = action.review;

  const release = useMutation({
    mutationFn: () => releaseAction(action.id, why.trim(), confirmed),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["actions"] }),
  });

  const waitSeconds = release_after ? Math.ceil((Date.parse(release_after) - now) / 1000) : 0;
  const blocked = waitSeconds > 0 || !why.trim() || (needs_confirmation && !confirmed) || release.isPending;

  return (
    <form className="release" onSubmit={(e) => { e.preventDefault(); if (!blocked) release.mutate(); }}>
      <h3>Release for retry</h3>
      <p>
        Release only if you checked the provider yourself and the action did not happen. The next call with this key
        will send it again.
      </p>
      {!supports_keys && (
        <p className="warning" role="alert">
          This provider has no idempotency keys. If the first request is still on its way, a retry can repeat the
          action, even after you release it.
        </p>
      )}
      <label htmlFor="why">What did you check?</label>
      <textarea id="why" rows={3} value={why} onChange={(e) => setWhy(e.target.value)} />
      {needs_confirmation && (
        <label className="check">
          <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} />
          I understand that a retry may repeat this action
        </label>
      )}
      {waitSeconds > 0 && <p>The request could still arrive. You can release in {waitSeconds} s.</p>}
      {release.isError && <p className="error" role="alert">{release.error.message}</p>}
      <button type="submit" className="danger" disabled={blocked}>
        {release.isPending ? "Releasing…" : "Release for retry"}
      </button>
    </form>
  );
}
