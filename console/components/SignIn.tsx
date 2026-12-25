"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { signIn } from "@/lib/api";

export function SignIn() {
  const [token, setToken] = useState("");
  const queryClient = useQueryClient();
  const login = useMutation({
    mutationFn: () => signIn(token.trim()),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["session"] }),
  });
  return (
    <form className="signin" onSubmit={(e) => { e.preventDefault(); login.mutate(); }}>
      <h1>SendOnce</h1>
      <label htmlFor="token">Reviewer token</label>
      <input id="token" type="password" autoComplete="current-password" value={token} onChange={(e) => setToken(e.target.value)} />
      {login.isError && <p className="error" role="alert">{login.error.message}</p>}
      <button type="submit" disabled={!token.trim() || login.isPending}>Sign in</button>
    </form>
  );
}
