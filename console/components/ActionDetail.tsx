import type { Action } from "@/lib/types";
import { Review } from "./Review";

const time = (iso?: string) => (iso ? new Date(iso).toLocaleString() : "—");

export function ActionDetail({ action }: { action: Action }) {
  const r = action.review;
  return (
    <article className="detail" aria-label={`Action ${action.key}`}>
      <h2>{action.key} <span className={`state ${action.state}`}>{action.state}</span></h2>
      {action.detail && <p>{action.detail}</p>}
      <dl>
        <dt>Action</dt><dd>{action.action} via {action.provider}</dd>
        <dt>Caller</dt><dd>{r.caller}</dd>
        <dt>First sent</dt><dd>{time(r.first_send_at)}</dd>
        <dt>Provider keys</dt><dd>{r.supports_keys ? `Yes, safe to resend until ${time(r.resend_deadline)}` : "Not supported"}</dd>
        <dt>Lookup</dt>
        <dd>{r.not_found_at ? `Not found at ${time(r.not_found_at)}. This is evidence, not proof.` : "No usable result"}</dd>
        <dt>Search the provider for</dt><dd><code>{r.provider_key}</code></dd>
        <dt>Action ID</dt><dd><code>{action.id}</code></dd>
      </dl>
      {action.state === "UNKNOWN" && <Review key={action.id} action={action} />}
      {r.confirmation && (
        <>
          <h3>Confirmation</h3>
          <p>{time(r.confirmation.at)}: {r.confirmation.by} confirmed that it happened. “{r.confirmation.why}”</p>
        </>
      )}
      {!!r.releases?.length && (
        <>
          <h3>Releases</h3>
          <ul>
            {r.releases.map((x) => (
              <li key={x.at}>
                {time(x.at)}: {x.by}{x.risk_accepted ? " accepted the duplicate risk" : ""}. “{x.why}”
              </li>
            ))}
          </ul>
        </>
      )}
      <h3>History</h3>
      <ol className="history">
        {r.history?.map((h, i) => (
          <li key={i}>
            <time>{time(h.at)}</time> <b>{h.state}</b>{h.reason ? ` ${h.reason}` : ""} (attempt {h.attempt})
            {h.detail ? `: ${h.detail}` : ""}
          </li>
        ))}
      </ol>
    </article>
  );
}
