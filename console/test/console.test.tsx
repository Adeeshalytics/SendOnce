import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { Console } from "../components/Console";
import type { Action } from "../lib/types";

const past = "2026-01-01T00:00:00Z";
const sample = (review: Partial<Action["review"]> = {}): Action => ({
  id: "abc", provider: "fakepay-nokeys", action: "charge", key: "order-1", state: "UNKNOWN", attempt: 1,
  detail: "no reply after sending", created_at: past, updated_at: past,
  review: {
    caller: "n8n", provider_key: "so-abc-1", supports_keys: false, needs_confirmation: true, release_after: past,
    not_found_at: past, releases: null, history: [{ at: past, state: "UNKNOWN", attempt: 1 }], ...review,
  },
});

let actions: Action[];
let signedIn: boolean;
let releases: unknown[];
let releaseReply: { status: number; body: unknown };

beforeEach(() => {
  actions = [sample()];
  signedIn = true;
  releases = [];
  releaseReply = { status: 200, body: {} };
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
    if (url === "/api/session" && init?.method === "POST") {
      if (!String(init.body).includes("good")) return json({ message: "That is not a valid reviewer token" }, 401);
      signedIn = true;
      return json({});
    }
    if (url === "/api/session") return signedIn ? json({ name: "ana", reviewer: true }) : json({ message: "Sign in first" }, 401);
    if (url === "/api/actions/abc/release") {
      releases.push(JSON.parse(String(init?.body)));
      if (releaseReply.status === 200) actions = [];
      return json(releaseReply.body, releaseReply.status);
    }
    return json({ actions: url.endsWith("UNKNOWN") ? actions : [] });
  }));
});
afterEach(() => vi.unstubAllGlobals());

const show = () => render(<QueryClientProvider client={new QueryClient()}><Console /></QueryClientProvider>);
const open = async () => { show(); await userEvent.click(await screen.findByRole("button", { name: /order-1/ })); };
const releaseButton = () => screen.getByRole("button", { name: "Release for retry" });

test("asks for a token, and shows why a bad one is refused", async () => {
  signedIn = false;
  show();
  await userEvent.type(await screen.findByLabelText("Reviewer token"), "bad");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("not a valid reviewer token");
  await userEvent.clear(screen.getByLabelText("Reviewer token"));
  await userEvent.type(screen.getByLabelText("Reviewer token"), "good");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  expect(await screen.findByText("ana")).toBeInTheDocument();
});

test("without provider keys it warns, and needs a reason and a confirmation", async () => {
  await open();
  expect(screen.getByRole("alert")).toHaveTextContent("no idempotency keys");
  expect(releaseButton()).toBeDisabled();
  await userEvent.type(screen.getByLabelText("What did you check?"), "Not on the dashboard");
  expect(releaseButton()).toBeDisabled();
  await userEvent.click(screen.getByRole("checkbox"));
  await userEvent.click(releaseButton());
  await waitFor(() => expect(releases).toEqual([{ why: "Not on the dashboard", confirm_duplicate_risk: true }]));
  expect(await screen.findByText("Nothing needs review.")).toBeInTheDocument();
});

test("before the deadline a provider with keys needs no confirmation", async () => {
  actions = [sample({ supports_keys: true, needs_confirmation: false })];
  await open();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  await userEvent.type(screen.getByLabelText("What did you check?"), "x");
  expect(releaseButton()).toBeEnabled();
});

test("cannot release while the request could still arrive", async () => {
  actions = [sample({ needs_confirmation: false, release_after: new Date(Date.now() + 60_000).toISOString() })];
  await open();
  await userEvent.type(screen.getByLabelText("What did you check?"), "x");
  expect(screen.getByText(/could still arrive/)).toBeInTheDocument();
  expect(releaseButton()).toBeDisabled();
});

test("shows an error from the gateway", async () => {
  releaseReply = { status: 409, body: { message: "only an UNKNOWN action can be released" } };
  actions = [sample({ supports_keys: true, needs_confirmation: false })];
  await open();
  await userEvent.type(screen.getByLabelText("What did you check?"), "x");
  await userEvent.click(releaseButton());
  expect(await screen.findByRole("alert")).toHaveTextContent("only an UNKNOWN action can be released");
});
