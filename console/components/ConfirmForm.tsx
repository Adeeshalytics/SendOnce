"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { confirmAction } from "@/lib/api";
import type { Action } from "@/lib/types";

export function ConfirmForm({ action }: { action: Action }) {
  const [why, setWhy] = useState("");
  const queryClient = useQueryClient();
  const confirm = useMutation({
    mutationFn: () => confirmAction(action.id, why.trim()),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["actions"] }),
  });
  const blocked = !why.trim() || confirm.isPending;

  return (
    <form onSubmit={(e) => { e.preventDefault(); if (!blocked) confirm.mutate(); }}>
      <p>This is final. The gateway will treat the action as done and never send it again.</p>
      <label htmlFor="proof">How do you know it happened?</label>
      <textarea id="proof" rows={3} value={why} onChange={(e) => setWhy(e.target.value)} />
      {confirm.isError && <p className="error" role="alert">{confirm.error.message}</p>}
      <button type="submit" disabled={blocked}>{confirm.isPending ? "Saving…" : "Mark as succeeded"}</button>
    </form>
  );
}
