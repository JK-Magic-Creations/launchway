import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { memberSession, rememberOrganization } from "../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { App } from "../app/App.tsx";
import { navigate } from "../kit/Link.tsx";
import { fakeAuthenticator } from "../webauthn/testing.passkeys.ts";
import { asMember, memberMe } from "./testing.member.ts";
import { me } from "./testing.operator.ts";

type Routes = Readonly<Record<string, Reply | readonly Reply[]>>;

const actor = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60";
const target = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70";
const request = "7d1e0c52-5d0a-4c0e-8b8b-0e3c2d9f6a10";
const org = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b";
const settled = "2027-03-04T10:16:05Z";

function entry(id: string, over: Readonly<Record<string, unknown>> = {}) {
  return {
    id,
    time: "2027-03-04T10:15:00Z",
    recorded_at: "2027-03-04T10:15:00Z",
    kind: "api.call",
    outcome: "succeeded",
    actor: { kind: "person", ref: actor, via: "session" },
    target: { kind: "member", id: target },
    request,
    operation: "changeMemberRole",
    facts: [{ name: "role", value: "owner" }],
    has_private: true,
    sum: "a".repeat(64),
    ...over,
  };
}

function page(items: readonly unknown[], next?: string): Reply {
  return {
    status: 200,
    body: {
      items,
      ...(next === undefined ? {} : { next_cursor: next }),
      searchable_from: "2026-04-01T00:00:00Z",
      settled_before: settled,
    },
  };
}

const kinds: Reply = {
  status: 200,
  body: {
    items: [
      { kind: "api.call", explain: "A request to the platform changed something in the Organization.", facts: [] },
      { kind: "api.read", explain: "A read of the trail.", facts: [] },
    ],
  },
};

const trail = "GET /v1/organizations/acme/audit-trail";
const kindsRoute = "GET /v1/organizations/acme/audit-kinds";

function asPerson(path: string, routes: Routes, who: typeof memberMe = memberMe) {
  window.history.replaceState(null, "", path);
  fakeAuthenticator();
  const sent = fakeServer({
    ...asMember,
    "GET /v1/access/member/me": { status: 200, body: who },
    [kindsRoute]: kinds,
    ...routes,
  });
  render(<App />);
  return sent;
}

const trailCalls = (sent: readonly { route: string }[]) =>
  sent.filter((s) => s.route.startsWith(trail)).map((s) => s.route);

async function firstEntry(): Promise<HTMLElement> {
  const list = await screen.findByRole("list", { name: "Entries, newest first" });
  return within(list).getAllByRole("listitem")[0] as HTMLElement;
}

describe("the audit trail of an Organization", () => {
  it("lists the entries newest first, says what may still arrive, and reads older ones", async () => {
    const sent = asPerson("/o/acme/trail", {
      [`${trail}?limit=50`]: page([entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b10")], "c1"),
      [`${trail}?cursor=c1&limit=50`]: page([entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b0f", { kind: "api.read" })]),
    });
    expect(await screen.findByRole("heading", { level: 1, name: "Audit trail" })).toBeTruthy();
    const row = await firstEntry();
    expect(within(row).getByRole("heading", { level: 3 }).textContent).toBe("api.call");
    expect(within(row).getByText("Succeeded", { selector: ".pill" })).toBeTruthy();
    const note = screen.getByText(/may still be arriving/);
    expect(note.querySelector("time")?.getAttribute("datetime")).toBe(settled);
    expect(screen.getByText("1 shown, and older ones after them.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show older" }));
    expect(await screen.findByText("2 shown: the whole list.")).toBeTruthy();
    expect(trailCalls(sent)).toEqual([`${trail}?limit=50`, `${trail}?cursor=c1&limit=50`]);
    const nav = screen.getByRole("navigation", { name: "Main" });
    const link = within(nav).getByRole("link", { name: "Audit trail" });
    expect(link.getAttribute("aria-current")).toBe("page");
    expect(link.getAttribute("href")).toBe("/o/acme/trail");
  });

  it("opens an entry to every field it has, and shows its private fields as sealed, never their values", async () => {
    asPerson("/o/acme/trail", {
      [`${trail}?limit=50`]: page([
        entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b10"),
        entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b0f", {
          has_private: false,
          facts: [],
          request: undefined,
          operation: undefined,
          outcome: "denied",
          actor: { kind: "agent", ref: actor, on_behalf_of: target, via: "token", token: request },
        }),
      ]),
    });
    const row = await firstEntry();
    const details = row.querySelector("details") as HTMLDetailsElement;
    expect(details.open).toBe(false);
    fireEvent.click(within(row).getByText("Details"));
    const fields = within(details);
    expect(fields.getByText("A request to the platform changed something in the Organization.")).toBeTruthy();
    expect(fields.getByText("a person, through session")).toBeTruthy();
    for (const value of [
      actor,
      target,
      request,
      "changeMemberRole",
      "a".repeat(64),
      "0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b10",
    ]) {
      expect(fields.getAllByText(value).length).toBeGreaterThan(0);
    }
    expect(details.textContent).toContain("role: owner");
    expect(fields.getByText("Sealed", { selector: ".pill" })).toBeTruthy();
    expect(fields.getByRole("link", { name: "Only what this actor did" }).getAttribute("href")).toBe(
      `/o/acme/trail?actor=${actor}`,
    );
    expect(fields.getByRole("link", { name: "Only the entries about this target" }).getAttribute("href")).toBe(
      `/o/acme/trail?target=${target}`,
    );
    expect(fields.getByRole("link", { name: "Only what this request wrote" }).getAttribute("href")).toBe(
      `/o/acme/trail?request=${request}`,
    );
    const second = screen.getAllByRole("listitem").find((li) => li.textContent?.includes("Denied")) as HTMLElement;
    const other = within(second.querySelector("details") as HTMLElement);
    expect(other.getByText("an agent, through token")).toBeTruthy();
    expect(other.getByText("On behalf of")).toBeTruthy();
    expect(other.getByText("Credential id")).toBeTruthy();
    expect(other.queryByText("Sealed")).toBeNull();
    expect(other.queryByRole("link", { name: "Only what this request wrote" })).toBeNull();
    expect(second.querySelector("details")?.textContent).toContain("FactsNone");
  });

  it("searches by one filter at a time, says why the others are off, and keeps the search in the address", async () => {
    const sent = asPerson("/o/acme/trail", {
      [`${trail}?limit=50`]: page([entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b10")]),
      [`${trail}?actor=${actor}&limit=50`]: page([entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b0e")]),
    });
    await firstEntry();
    const kind = (await screen.findByRole("combobox", { name: "Kind" })) as HTMLSelectElement;
    await waitFor(() => expect(kind.disabled).toBe(false));
    fireEvent.change(screen.getByRole("textbox", { name: "Actor" }), { target: { value: actor.toUpperCase() } });
    expect(kind.disabled).toBe(true);
    for (const off of ["Target", "Request"]) {
      const box = screen.getByRole("textbox", { name: off }) as HTMLInputElement;
      expect(box.disabled).toBe(true);
      expect(document.getElementById(box.getAttribute("aria-describedby") ?? "")?.textContent).toBe(
        "Off: clear actor first. The trail is searched by one filter at a time.",
      );
    }
    expect(screen.getByText(/Searching by actor\./)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    await waitFor(() => expect(window.location.search).toBe(`?actor=${actor}`));
    await waitFor(() => expect(trailCalls(sent)).toContain(`${trail}?actor=${actor}&limit=50`));
    expect((screen.getByRole("textbox", { name: "Actor" }) as HTMLInputElement).value).toBe(actor);
    fireEvent.click(screen.getByRole("button", { name: "Clear the filter" }));
    await waitFor(() => expect(window.location.search).toBe(""));
    expect((screen.getByRole("textbox", { name: "Target" }) as HTMLInputElement).disabled).toBe(false);
    expect((screen.getByRole("textbox", { name: "Actor" }) as HTMLInputElement).value).toBe("");
    act(() => {
      window.history.back();
    });
    await waitFor(() => expect(window.location.search).toBe(`?actor=${actor}`));
    await waitFor(() => expect((screen.getByRole("textbox", { name: "Actor" }) as HTMLInputElement).value).toBe(actor));
  });

  it("searches by a kind from the catalog", async () => {
    const sent = asPerson("/o/acme/trail", {
      [`${trail}?limit=50`]: page([entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b10")]),
      [`${trail}?kind=api.read&limit=50`]: page([entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b0e", { kind: "api.read" })]),
    });
    await firstEntry();
    const kind = (await screen.findByRole("combobox", { name: "Kind" })) as HTMLSelectElement;
    await waitFor(() => expect(kind.disabled).toBe(false));
    fireEvent.change(kind, { target: { value: "api.read" } });
    expect((screen.getByRole("textbox", { name: "Actor" }) as HTMLInputElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    await waitFor(() => expect(trailCalls(sent)).toContain(`${trail}?kind=api.read&limit=50`));
  });

  it("refuses an id that is not one before sending anything", async () => {
    const sent = asPerson("/o/acme/trail", { [`${trail}?limit=50`]: page([]) });
    await screen.findByText("No entry yet");
    fireEvent.change(screen.getByRole("textbox", { name: "Request" }), { target: { value: "12" } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(screen.getByText("An id is 36 characters: 8-4-4-4-12 hexadecimal digits with dashes.")).toBeTruthy();
    expect((screen.getByRole("textbox", { name: "Request" }) as HTMLInputElement).getAttribute("aria-invalid")).toBe(
      "true",
    );
    expect(window.location.search).toBe("");
    expect(trailCalls(sent)).toEqual([`${trail}?limit=50`]);
  });

  it("searches a window back from now, and between two moments", async () => {
    const now = Date.parse("2027-03-04T10:00:00Z");
    vi.spyOn(Date, "now").mockReturnValue(now);
    const sent = asPerson("/o/acme/trail", {
      [`${trail}?limit=50`]: page([]),
      [`${trail}?from=2027-02-25T10%3A00%3A00.000Z&limit=50`]: page([]),
      [`${trail}?from=2027-03-01T00%3A00%3A00.000Z&until=2027-03-02T00%3A00%3A00.000Z&limit=50`]: page([]),
    });
    await screen.findByText("No entry yet");
    fireEvent.change(screen.getByRole("combobox", { name: "Window" }), { target: { value: "7d" } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByText("No entry matches this search")).toBeTruthy();
    expect(window.location.search).toBe("?window=7d");
    fireEvent.change(screen.getByRole("combobox", { name: "Window" }), { target: { value: "between" } });
    fireEvent.change(screen.getByLabelText("From"), { target: { value: localOf("2027-03-01T00:00:00Z") } });
    fireEvent.change(screen.getByLabelText("Until"), { target: { value: localOf("2027-03-02T00:00:00Z") } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    await waitFor(() =>
      expect(trailCalls(sent)).toEqual([
        `${trail}?limit=50`,
        `${trail}?from=2027-02-25T10%3A00%3A00.000Z&limit=50`,
        `${trail}?from=2027-03-01T00%3A00%3A00.000Z&until=2027-03-02T00%3A00%3A00.000Z&limit=50`,
      ]),
    );
    expect(new Date((screen.getByLabelText("From") as HTMLInputElement).value).toISOString()).toBe(
      "2027-03-01T00:00:00.000Z",
    );
  });

  it("opens the search a shared link names", async () => {
    vi.spyOn(Date, "now").mockReturnValue(Date.parse("2027-03-04T10:00:00Z"));
    const sent = asPerson(`/o/acme/trail?target=${target}&window=24h`, {
      [`${trail}?from=2027-03-03T10%3A00%3A00.000Z&target=${target}&limit=50`]: page([]),
    });
    expect(await screen.findByText("No entry matches this search")).toBeTruthy();
    expect((screen.getByRole("textbox", { name: "Target" }) as HTMLInputElement).value).toBe(target);
    expect((screen.getByRole("combobox", { name: "Window" }) as HTMLSelectElement).value).toBe("24h");
    expect(trailCalls(sent)).toHaveLength(1);
  });

  it.each([
    [problem(422, "trail_search_not_ready"), "This search is not ready yet"],
    [problem(503, "trail_index_unavailable"), "This search cannot be served now"],
    [problem(504, "timeout"), "The search took too long"],
    [problem(422, "trail_archived"), "The window starts before what can be searched"],
    [problem(404, "not_found"), "The trail of this Organization is not open to you"],
  ])("says plainly why a search was refused: %j", async (reply, title) => {
    asPerson("/o/acme/trail", { [`${trail}?limit=50`]: reply });
    expect(await screen.findByRole("heading", { level: 2, name: title })).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toContain(`req-${(reply.body as { code: string }).code}`);
    expect(screen.getByRole("button", { name: "Search" })).toBeTruthy();
  });

  it("says a slug not confirmed may be the wrong one, and opens the trail of the one named", async () => {
    asPerson("/o/beta/trail", { "GET /v1/organizations/beta/audit-trail?limit=50": problem(404, "not_found") });
    await screen.findByRole("heading", { level: 2, name: "The trail of this Organization is not open to you" });
    fireEvent.click(screen.getByRole("link", { name: "Name your Organization" }));
    expect(window.location.search).toBe("?open=trail");
    fireEvent.change(await screen.findByRole("textbox", { name: "Organization" }), { target: { value: "acme" } });
    fireEvent.click(screen.getByRole("button", { name: "Open" }));
    await waitFor(() => expect(window.location.pathname).toBe("/o/acme/trail"));
  });

  it("tells a Viewer that the role does not read the trail", async () => {
    const viewer = { ...memberMe, role: "viewer" };
    fakeServer({ "GET /v1/access/member/me": { status: 200, body: viewer } });
    await memberSession.read();
    rememberOrganization("acme");
    asPerson(
      "/o/acme/trail",
      { [`${trail}?limit=50`]: problem(404, "not_found"), [kindsRoute]: problem(404, "not_found") },
      viewer,
    );
    expect(await screen.findByRole("heading", { level: 2, name: "Your role does not read the trail" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Name your Organization" })).toBeNull();
    const kind = screen.getByRole("combobox", { name: "Kind" }) as HTMLSelectElement;
    expect(kind.disabled).toBe(true);
    expect(document.getElementById(kind.getAttribute("aria-describedby") ?? "")?.textContent).toContain(
      "The catalog of kinds could not be read",
    );
  });

  it("names the trail in the frame by the slug it learned, and asks for it when it has not", async () => {
    rememberOrganization(null);
    asPerson("/o/beta/members", { "GET /v1/organizations/beta/members?limit=50": problem(404, "not_found") });
    await screen.findByRole("heading", { level: 2, name: "No Organization with this slug is open to you" });
    const nav = screen.getByRole("navigation", { name: "Main" });
    const link = within(nav).getByRole("link", { name: "Audit trail" });
    expect(link.getAttribute("href")).toBe("/organization?open=trail");
    expect(link.getAttribute("aria-current")).toBeNull();
  });

  it("says no Organization has a slug that cannot be one", async () => {
    const sent = asPerson("/o/Not_A_Slug/trail", {});
    expect(await screen.findByText("No Organization has this slug")).toBeTruthy();
    expect(trailCalls(sent)).toEqual([]);
  });
});

function localOf(at: string): string {
  const t = new Date(at);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${t.getFullYear()}-${p(t.getMonth() + 1)}-${p(t.getDate())}T${p(t.getHours())}:${p(t.getMinutes())}:${p(t.getSeconds())}`;
}

const installation = "GET /v1/installation/trail";

function asOperator(path: string, routes: Routes) {
  window.history.replaceState(null, "", path);
  fakeAuthenticator();
  const sent = fakeServer({
    "GET /v1/access/me": { status: 200, body: me },
    "GET /v1/access/member/me": problem(401, "unauthenticated"),
    "GET /v1/installation/trail-kinds": {
      status: 200,
      body: { items: [{ kind: "organization.suspend", explain: "An Organization was suspended.", facts: [] }] },
    },
    ...routes,
  });
  render(<App />);
  return sent;
}

function installationEntry(id: string, over: Readonly<Record<string, unknown>> = {}) {
  return {
    id,
    time: "2027-03-04T10:15:00Z",
    recorded_at: "2027-03-04T10:15:00Z",
    cell: "main",
    kind: "organization.suspend",
    actor: { kind: "operator", ref: actor },
    organization: org,
    facts: [{ name: "reason", value: "security" }],
    sum: "b".repeat(64),
    ...over,
  };
}

describe("the installation's trail", () => {
  it("lists the work done on the installation, and narrows to an Organization or an operator", async () => {
    const sent = asOperator("/operator/trail", {
      [`${installation}?limit=50`]: page([installationEntry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b10")], "c1"),
      [`${installation}?cursor=c1&limit=50`]: page([
        installationEntry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b0f", {
          actor: { kind: "system" },
          organization: undefined,
          facts: [],
        }),
      ]),
      [`${installation}?organization=${org}&limit=50`]: page([]),
    });
    expect(await screen.findByRole("heading", { level: 1, name: "Installation trail" })).toBeTruthy();
    const row = await firstEntry();
    expect(within(row).queryByText("Succeeded")).toBeNull();
    const details = within(row.querySelector("details") as HTMLElement);
    expect(details.getByText("An Organization was suspended.")).toBeTruthy();
    expect(details.getByText("main")).toBeTruthy();
    expect(details.queryByText("Private fields")).toBeNull();
    expect(details.getByRole("link", { name: "Only what this operator did" }).getAttribute("href")).toBe(
      `/operator/trail?operator=${actor}`,
    );
    fireEvent.click(screen.getByRole("button", { name: "Show older" }));
    expect(await screen.findByText("2 shown: the whole list.")).toBeTruthy();
    const system = screen
      .getAllByRole("listitem")
      .find((li) => li.textContent?.includes("by the platform")) as HTMLElement;
    expect(within(system).queryByRole("link", { name: /^Only/ })).toBeNull();
    act(() => navigate(`/operator/trail?organization=${org}`));
    expect(await screen.findByText("No entry matches this search")).toBeTruthy();
    expect((screen.getByRole("combobox", { name: "Kind" }) as HTMLSelectElement).disabled).toBe(true);
    expect(sent.filter((s) => s.route.startsWith(`${installation}?`)).map((s) => s.route)).toEqual([
      `${installation}?limit=50`,
      `${installation}?cursor=c1&limit=50`,
      `${installation}?organization=${org}&limit=50`,
    ]);
    const nav = screen.getByRole("navigation", { name: "Main" });
    expect(within(nav).getByRole("link", { name: "Installation trail" }).getAttribute("aria-current")).toBe("page");
  });

  it("says when the operator may not read it", async () => {
    asOperator("/operator/trail", { [`${installation}?limit=50`]: problem(403, "forbidden") });
    expect(
      await screen.findByRole("heading", {
        level: 2,
        name: "This session cannot read the installation's trail",
      }),
    ).toBeTruthy();
  });
});

function zoneOf(at: string): string {
  const part = new Intl.DateTimeFormat(undefined, { timeZoneName: "short" })
    .formatToParts(new Date(at))
    .find((p) => p.type === "timeZoneName");
  return part?.value ?? "";
}

function resultsHeading(): HTMLElement {
  return screen.getByRole("heading", { level: 2, name: "Entries" });
}

function announced(): string {
  return document.querySelector(".trail-results-status")?.textContent ?? "";
}

describe("the times of a trail", () => {
  it("name their zone and show seconds, so two entries of one minute differ, with UTC on the opened entry", async () => {
    asPerson("/o/acme/trail", {
      [`${trail}?limit=50`]: page([
        entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b10", {
          recorded_at: "2027-03-04T10:15:42Z",
          time: "2027-03-04T10:15:42Z",
        }),
        entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b0f", {
          recorded_at: "2027-03-04T10:15:07Z",
          time: "2027-03-04T10:15:07Z",
        }),
      ]),
    });
    const list = await screen.findByRole("list", { name: "Entries, newest first" });
    const rows = [...list.querySelectorAll(":scope > li")];
    const metas = rows.map((r) => r.querySelector(".row-meta")?.textContent ?? "");
    expect(metas[0]).not.toBe(metas[1]);
    for (const m of metas) {
      expect(m).toMatch(/\d:\d\d:\d\d/);
      expect(m).toContain(zoneOf("2027-03-04T10:15:42Z"));
    }
    const details = rows[1]?.querySelector("details") as HTMLElement;
    const utc = [...details.querySelectorAll("dt")].filter((dt) => dt.textContent?.endsWith(", in UTC"));
    expect(utc.map((dt) => dt.nextElementSibling?.textContent)).toEqual([
      "Mar 4, 2027, 10:15:07 AM UTC",
      "Mar 4, 2027, 10:15:07 AM UTC",
    ]);
    const note = screen.getByText(/may still be arriving/);
    expect(note.textContent).toContain("Apr 1, 2026, 12:00:00 AM UTC");
    expect(note.textContent).toContain(zoneOf(settled));
  });
});

describe("the results of a search", () => {
  it("take the focus and are announced after a search, a cleared filter and a narrower search, and not on opening", async () => {
    asPerson("/o/acme/trail", {
      [`${trail}?limit=50`]: page([entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b10")], "c1"),
      [`${trail}?actor=${actor}&limit=50`]: page([entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b0e")]),
      [`${trail}?target=${target}&limit=50`]: page([]),
    });
    await firstEntry();
    expect(document.activeElement).not.toBe(resultsHeading());
    fireEvent.change(screen.getByRole("textbox", { name: "Actor" }), { target: { value: actor } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    await waitFor(() => expect(document.activeElement).toBe(resultsHeading()));
    expect(announced()).toBe("1 entry found.");
    fireEvent.click(screen.getByRole("button", { name: "Clear the filter" }));
    await waitFor(() => expect(window.location.search).toBe(""));
    await waitFor(() => expect(announced()).toBe("1 entry found, and older ones."));
    expect(document.activeElement).toBe(resultsHeading());
    (document.activeElement as HTMLElement).blur();
    const row = await firstEntry();
    fireEvent.click(within(row).getByRole("link", { name: "Only the entries about this target" }));
    await waitFor(() => expect(announced()).toBe("No entry matches this search."));
    expect(document.activeElement).toBe(resultsHeading());
  });
});

describe("the window of a search", () => {
  it("is fixed when the search starts: older pages send the same window with the cursor", async () => {
    let now = Date.parse("2027-03-04T10:00:00Z");
    vi.spyOn(Date, "now").mockImplementation(() => now);
    const sent = asPerson("/o/acme/trail?window=7d", {
      [`${trail}?from=2027-02-25T10%3A00%3A00.000Z&limit=50`]: page(
        [entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b10")],
        "c1",
      ),
      [`${trail}?from=2027-02-25T10%3A00%3A00.000Z&cursor=c1&limit=50`]: page([
        entry("0193d1a2-7c4a-7b1e-9d1a-3f8f0e2a4b0f"),
      ]),
    });
    await firstEntry();
    now += 5 * 60_000;
    fireEvent.click(screen.getByRole("button", { name: "Show older" }));
    expect(await screen.findByText("2 shown: the whole list.")).toBeTruthy();
    expect(trailCalls(sent)).toEqual([
      `${trail}?from=2027-02-25T10%3A00%3A00.000Z&limit=50`,
      `${trail}?from=2027-02-25T10%3A00%3A00.000Z&cursor=c1&limit=50`,
    ]);
  });

  it("refuses an end that is not after its start, on the field, before sending anything", async () => {
    const sent = asPerson("/o/acme/trail", { [`${trail}?limit=50`]: page([]) });
    await screen.findByText("No entry yet");
    fireEvent.change(screen.getByRole("combobox", { name: "Window" }), { target: { value: "between" } });
    fireEvent.change(screen.getByLabelText("From"), { target: { value: "2027-03-02T00:00:00" } });
    fireEvent.change(screen.getByLabelText("Until"), { target: { value: "2027-03-01T00:00:00" } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(screen.getByText("The end must be after the start.")).toBeTruthy();
    expect((screen.getByLabelText("Until") as HTMLInputElement).getAttribute("aria-invalid")).toBe("true");
    expect(window.location.search).toBe("");
    expect(trailCalls(sent)).toEqual([`${trail}?limit=50`]);
  });

  it("keeps the seconds of a moment a link named when it is searched again", async () => {
    asPerson("/o/acme/trail?from=2027-03-01T00%3A00%3A30.000Z", {
      [`${trail}?from=2027-03-01T00%3A00%3A30.000Z&limit=50`]: page([]),
    });
    await screen.findByText("No entry matches this search");
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(window.location.search).toBe("?from=2027-03-01T00%3A00%3A30.000Z");
  });
});

describe("a kind the catalog does not list", () => {
  it("is not searched, and the page says it does not know it", async () => {
    const sent = asPerson("/o/acme/trail?kind=no.such", {});
    expect(await screen.findByText("This trail has no kind named no.such")).toBeTruthy();
    expect(trailCalls(sent)).toEqual([]);
  });
});

describe("a Viewer who opens the trail's address", () => {
  it("is told the role does not read it, with no detour to name the Organization", async () => {
    const viewer = { ...memberMe, role: "viewer" };
    rememberOrganization(null);
    asPerson("/o/acme/trail", { [`${trail}?limit=50`]: problem(404, "not_found") }, viewer);
    expect(await screen.findByRole("heading", { level: 2, name: "Your role does not read the trail" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Name your Organization" })).toBeNull();
  });
});

describe("the installation's trail, refused", () => {
  it("names no distinction between operators", async () => {
    asOperator("/operator/trail", { [`${installation}?limit=50`]: problem(403, "forbidden") });
    const alert = await screen.findByRole("alert");
    expect(within(alert).getByRole("heading", { level: 2 }).textContent).toBe(
      "This session cannot read the installation's trail",
    );
    expect(alert.textContent).not.toMatch(/set it up/);
  });
});
