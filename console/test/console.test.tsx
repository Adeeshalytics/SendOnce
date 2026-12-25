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
let confirmations: unknown[];
let reply: { status: number; body: unknown };

beforeEach(() => {
  actions = [sample()];
  signedIn = true;
  releases = [];
  confirmations = [];
  reply = { status: 200, body: {} };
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
      if (reply.status === 200) actions = [];
      return json(reply.body, reply.status);
    }
    if (url === "/api/actions/abc/confirm") {
      confirmations.push(JSON.parse(String(init?.body)));
      if (reply.status === 200) actions = [];
      return json(reply.body, reply.status);
    }
    return json({ actions: url.endsWith("UNKNOWN") ? actions : [] });
  }));
});
afterEach(() => vi.unstubAllGlobals());

const show = () => render(<QueryClientProvider client={new QueryClient()}><Console /></QueryClientProvider>);
const open = async () => { show(); await userEvent.click(await screen.findByRole("button", { name: /order-1/ })); };
const openAs = async (answer: string) => { await open(); await userEvent.click(screen.getByRole("radio", { name: answer })); };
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
  await openAs("It did not happen");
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
  await openAs("It did not happen");
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  await userEvent.type(screen.getByLabelText("What did you check?"), "x");
  expect(releaseButton()).toBeEnabled();
});

test("cannot release while the request could still arrive", async () => {
  actions = [sample({ needs_confirmation: false, release_after: new Date(Date.now() + 60_000).toISOString() })];
  await openAs("It did not happen");
  await userEvent.type(screen.getByLabelText("What did you check?"), "x");
  expect(screen.getByText(/could still arrive/)).toBeInTheDocument();
  expect(releaseButton()).toBeDisabled();
});

test("shows an error from the gateway", async () => {
  reply = { status: 409, body: { message: "only an UNKNOWN action can be released" } };
  actions = [sample({ supports_keys: true, needs_confirmation: false })];
  await openAs("It did not happen");
  await userEvent.type(screen.getByLabelText("What did you check?"), "x");
  await userEvent.click(releaseButton());
  expect(await screen.findByRole("alert")).toHaveTextContent("only an UNKNOWN action can be released");
});

test("offers no decision until the reviewer says what they found", async () => {
  await open();
  expect(screen.queryByRole("button", { name: "Release for retry" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Mark as succeeded" })).not.toBeInTheDocument();
});

test("marks an action as succeeded, with a reason", async () => {
  await openAs("It happened");
  expect(screen.queryByRole("button", { name: "Release for retry" })).not.toBeInTheDocument();
  const button = screen.getByRole("button", { name: "Mark as succeeded" });
  await userEvent.type(screen.getByLabelText("How do you know it happened?"), "  ");
  expect(button).toBeDisabled();
  await userEvent.type(screen.getByLabelText("How do you know it happened?"), "Receipt 42");
  await userEvent.click(button);
  await waitFor(() => expect(confirmations).toEqual([{ why: "Receipt 42" }]));
  expect(releases).toEqual([]);
  expect(await screen.findByText("Nothing needs review.")).toBeInTheDocument();
});

test("shows an error when confirming fails", async () => {
  reply = { status: 409, body: { message: "only an UNKNOWN action can be released or confirmed" } };
  await openAs("It happened");
  await userEvent.type(screen.getByLabelText("How do you know it happened?"), "x");
  await userEvent.click(screen.getByRole("button", { name: "Mark as succeeded" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("released or confirmed");
});

test("shows who confirmed an action, and why", async () => {
  actions = [{ ...sample({ confirmation: { by: "ana", at: past, why: "Receipt 42" } }), state: "SUCCEEDED" }];
  await open();
  expect(screen.getByText(/ana confirmed that it happened. “Receipt 42”/)).toBeInTheDocument();
  expect(screen.queryByRole("radio")).not.toBeInTheDocument();
});
