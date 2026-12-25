"use client";

import { useState } from "react";
import type { Action } from "@/lib/types";
import { ConfirmForm } from "./ConfirmForm";
import { ReleaseForm } from "./ReleaseForm";

// Review asks what the person found first, so that the two opposite decisions
// are never side by side.
export function Review({ action }: { action: Action }) {
  const [found, setFound] = useState<"happened" | "not">();
  return (
    <section className="review">
      <fieldset>
        <legend>What did you find at the provider?</legend>
        <label className="check">
          <input type="radio" name="found" checked={found === "happened"} onChange={() => setFound("happened")} />
          It happened
        </label>
        <label className="check">
          <input type="radio" name="found" checked={found === "not"} onChange={() => setFound("not")} />
          It did not happen
        </label>
      </fieldset>
      {found === "happened" && <ConfirmForm action={action} />}
      {found === "not" && <ReleaseForm action={action} />}
    </section>
  );
}
