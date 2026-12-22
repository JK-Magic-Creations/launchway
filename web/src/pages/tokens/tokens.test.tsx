import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { asMember, memberMe } from "../testing.member.ts";
import { Tokens } from "./Tokens.tsx";

afterEach(() => {
  vi.unstubAllGlobals();
  cleanup();
});

const list = "GET /v1/organizations/acme/tokens?limit=50";
const make = "POST /v1/organizations/acme/tokens";
const token = (extra: object = {}) => ({
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a81",
  name: "laptop",
  role: "owner",
  state: "live",
  created_at: "2026-01-02T03:04:05Z",
  expires_at: "2027-04-02T03:04:05Z",
  ...extra,
});
const page = (...items: object[]): Reply => ({ status: 200, body: { items } });
const created = (extra: object): Reply => ({
  status: 201,
  body: {
    id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a82",
    name: "ci",
    role: "viewer",
    expires_at: "2027-01-01T00:00:00Z",
    ...extra,
  },
});

async function open(routes: Readonly<Record<string, Reply | readonly Reply[]>>, role = "owner") {
  const me = { status: 200, body: { ...memberMe, role } };
  const sent = fakeServer({ ...asMember, "GET /v1/access/member/me": me, ...routes });
  await memberSession.read();
  render(<Tokens />);
  return sent;
}

function fill(name: string) {
  fireEvent.change(screen.getByRole("textbox", { name: "Name" }), { target: { value: name } });
  fireEvent.click(screen.getByRole("button", { name: "Make the token" }));
}

describe("access tokens", () => {
  it("lists them, and says when there is none", async () => {
    await open({ [list]: page() });
    expect(await screen.findByText("No access token yet")).toBeTruthy();
  });

  it("makes one, shows its text once, and copies it", async () => {
    const copied: string[] = [];
    vi.stubGlobal("navigator", {
      clipboard: {
        writeText: (t: string) => {
          copied.push(t);
          return Promise.resolve();
        },
      },
    });
    const sent = await open({
      [list]: [page(), page(token({ name: "ci" }))],
      [make]: created({ token: "lwp_secret" }),
    });
    await screen.findByText("No access token yet");
    fireEvent.change(screen.getByRole("combobox", { name: "Stops working after" }), { target: { value: "30" } });
    fill(" ci ");
    expect(await screen.findByText("lwp_secret")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Copy the token" }));
    expect(await screen.findByText("Copied.")).toBeTruthy();
    expect(copied).toEqual(["lwp_secret"]);
    expect(sent.find((r) => r.route === make)?.body).toEqual({ name: "ci", role: "viewer", expires_in_days: 30 });
    fireEvent.click(screen.getByRole("button", { name: "I have it" }));
    expect(screen.queryByText("lwp_secret")).toBeNull();
  });

  it("says so when the server did not send the text again", async () => {
    await open({ [list]: [page(), page()], [make]: created({ note: "already made" }) });
    await screen.findByText("No access token yet");
    fill("ci");
    expect(await screen.findByText(/did not send its text again/)).toBeTruthy();
  });

  it("says why one was not made, and offers a viewer only what a viewer holds", async () => {
    await open({ [list]: page(), [make]: problem(403, "forbidden") }, "viewer");
    expect(within(screen.getByRole("combobox", { name: "What it may do" })).getAllByRole("option")).toHaveLength(1);
    fill("ci");
    expect(await screen.findByRole("alert")).toBeTruthy();
  });

  it("revokes one after asking, and an ended one cannot be revoked", async () => {
    const sent = await open({
      [list]: [
        page(token({ last_used_at: "2026-01-03T03:00:00Z" }), token({ id: "x", name: "old", state: "expired" })),
        page(token({ state: "revoked" })),
      ],
      "POST /v1/organizations/acme/tokens/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a81/revoke": { status: 204 },
    });
    const rows = within(await screen.findByRole("list", { name: "Your access tokens" }));
    expect(rows.queryByRole("button", { name: "Revoke the token old" })).toBeNull();
    fireEvent.click(rows.getByRole("button", { name: "Revoke the token laptop" }));
    fireEvent.click(rows.getByRole("button", { name: "Keep it" }));
    fireEvent.click(rows.getByRole("button", { name: "Revoke the token laptop" }));
    fireEvent.click(rows.getByRole("button", { name: "Revoke laptop" }));
    expect(await screen.findByText("laptop was revoked.")).toBeTruthy();
    expect(sent.some((r) => r.route.endsWith("/revoke"))).toBe(true);
  });

  it("says why the list could not be read", async () => {
    await open({ [list]: problem(500, "internal") });
    expect(await screen.findByRole("alert")).toBeTruthy();
  });
});
