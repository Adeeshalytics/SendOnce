export type State = "PENDING" | "SENDING" | "SUCCEEDED" | "FAILED" | "UNKNOWN";
export const STATES: State[] = ["UNKNOWN", "PENDING", "SENDING", "FAILED", "SUCCEEDED"];

export interface HistoryEvent {
  at: string;
  state: State;
  reason?: string;
  attempt: number;
  detail?: string;
}

export interface Release {
  by: string;
  at: string;
  why: string;
  risk_accepted: boolean;
}

export interface Action {
  id: string;
  provider: string;
  action: string;
  key: string;
  state: State;
  reason?: string;
  detail?: string;
  attempt: number;
  created_at: string;
  updated_at: string;
  review: {
    caller: string;
    provider_key: string;
    supports_keys: boolean;
    first_send_at?: string;
    resend_deadline?: string;
    release_after?: string;
    not_found_at?: string;
    needs_confirmation: boolean;
    releases: Release[] | null;
    confirmation?: { by: string; at: string; why: string };
    history: HistoryEvent[] | null;
  };
}
