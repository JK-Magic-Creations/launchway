import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { asMember, memberMe } from "../testing.member.ts";
import { asked, Delegate } from "./Delegate.tsx";

afterEach(() => {
  vi.unstubAllGlobals();
  cleanup();
  window.history.replaceState(null, "", "/");
});

const mine = "GET /v1/organizations/acme/tokens?limit=200";
const accounts = "GET /v1/organizations/acme/service-accounts?limit=200";
const theirs = "GET /v1/organizations/acme/service-accounts/a1/tokens?limit=200";
const make = "POST /v1/organizations/acme/delegations";
const list = (...items: object[]): Reply => ({ status: 200, body: { items } });
const token = { id: "t1", name: "lead", state: "live" };
const link =
  "organization=acme&token_id=t1&area=secrets&secret=local:app/deploy&network=203.0.113.0/24&days=7&irreversible=0";

async function open(search: string, routes: Readonly<Record<string, Reply | readonly Reply[]>>) {
  window.history.replaceState(null, "", `/delegate?${search}`);
  const sent = fakeServer({ ...asMember, "GET /v1/access/member/me": { status: 200, body: memberMe }, ...routes });
  await memberSession.read();
  render(<Delegate />);
  return sent;
}

describe("asked", () => {
  it("reads the secrets a link names", () => {
    const got = asked("?organization=acme&token_id=t&area=secrets&secret=local:app/deploy&anywhere=1");
    expect(got.broken).toBe(false);
    expect(got.body.secrets).toEqual([{ store: "local", key: "app/deploy" }]);
    expect(got.body.anywhere).toBe(true);
  });

  it("reads the kind of a vault entry's store", () => {
    expect(asked("?secret=vault/prod:db").body.secrets).toEqual([{ kind: "vault", store: "prod", key: "db" }]);
  });

  it("calls a link with a secret or an area it cannot read no link, rather than leaving it out", () => {
    for (const bad of [
      "secret=local",
      "secret=:key",
      "secret=local:",
      "secret=local:app/*",
      "secret=other/local:a",
      "area=everything",
    ]) {
      expect(asked(`?secret=local:a&${bad}`).broken).toBe(true);
    }
  });
});

describe("the delegation page", () => {
  it("names the token and its holder, and makes what it shows", async () => {
    const sent = await open(link, {
      [mine]: list(token),
      [make]: { status: 201, body: { expires_at: "2027-01-01T00:00:00Z" } },
    });
    expect(await screen.findByText("lead, held by you (live)")).toBeTruthy();
    expect(screen.getByText(/only these stores and keys.*local:app\/deploy/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Allow it" }));
    expect(await screen.findByText("Done")).toBeTruthy();
    expect(sent.find((r) => r.route === make)?.body).toEqual({
      token_id: "t1",
      areas: ["secrets"],
      secrets: [{ store: "local", key: "app/deploy" }],
      networks: ["203.0.113.0/24"],
      irreversible: false,
      expires_in_days: 7,
    });
  });

  it("says when the token is an agent's", async () => {
    await open("organization=acme&token_id=t1&everything=1&anywhere=1", {
      [mine]: list(),
      [accounts]: list({ id: "a1", name: "builder", kind: "agent" }),
      [theirs]: list(token),
    });
    expect(await screen.findByText("lead, held by the agent builder (live)")).toBeTruthy();
    expect(screen.getByText("none is named, so it decides about no secret")).toBeTruthy();
  });

  it("offers nothing for a token the server does not show", async () => {
    await open(link, { [mine]: list(), [accounts]: list({ id: "a1", name: "ci", kind: "service" }), [theirs]: list() });
    expect(await screen.findByText("There is no such token")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Allow it" })).toBeNull();
  });

  it("says why the token could not be looked up", async () => {
    await open(link, { [mine]: problem(403, "forbidden") });
    expect(await screen.findByRole("alert")).toBeTruthy();
  });

  it("refuses a link it cannot read, and one of another Organization", async () => {
    await open("organization=acme&token_id=t1&secret=local", {});
    expect(await screen.findByText("This link cannot be read")).toBeTruthy();
    cleanup();
    await open("organization=other&token_id=t1", {});
    expect(await screen.findByText("This link is for another Organization")).toBeTruthy();
  });
});
