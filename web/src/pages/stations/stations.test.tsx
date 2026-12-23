import { readFileSync } from "node:fs";
import path from "node:path";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { App } from "../../app/App.tsx";
import { fakeAuthenticator } from "../../webauthn/testing.passkeys.ts";
import { asMember, memberMe, memberStepUp } from "../testing.member.ts";
import { clusterCommands, machineCommands, parseLabels, parseUses } from "./commands.ts";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.localStorage.clear();
  window.sessionStorage.clear();
});

const org = "/v1/organizations/acme";
const poolId = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a72";
const stationId = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70";
const secret = "lwj_SECRETCODE0123456789";
const pool = {
  id: poolId,
  name: "builders",
  created_at: "2026-01-02T03:04:05Z",
  limited: false,
  serves_repositories: [],
  serves_pipelines: [],
  serves_events: [],
  installs_allowed: true,
};
const station = (id: string, extra: object = {}) => ({
  id,
  pool: poolId,
  key_version: 1,
  labels: ["linux", "x64"],
  joined_at: "2026-01-02T03:04:05Z",
  seen_at: "2026-01-03T03:04:00Z",
  ...extra,
});
const viewer: Readonly<Record<string, Reply>> = {
  "GET /v1/access/member/me": { status: 200, body: { ...memberMe, role: "viewer" } },
};

async function open(routes: Readonly<Record<string, Reply | readonly Reply[]>>) {
  window.history.replaceState(null, "", "/stations");
  fakeAuthenticator();
  const sent = fakeServer({ ...asMember, ...memberStepUp, ...routes });
  await memberSession.read();
  render(<App />);
  return sent;
}

const withPool = (stations: unknown[]) => ({
  [`GET ${org}/station-pools?limit=50`]: { status: 200, body: { items: [pool] } },
  [`GET ${org}/station-pools/${poolId}/stations?limit=50`]: { status: 200, body: { items: stations } },
});

async function issue() {
  const sent = await open({
    ...withPool([]),
    [`POST ${org}/station-pools/${poolId}/join-codes`]: {
      status: 201,
      body: { id: poolId, code: secret, uses: 1, expires_at: "2026-01-02T04:04:05Z" },
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: "Issue a join code" }));
  await screen.findByText(secret);
  return sent;
}

describe("Stations page", () => {
  it("says it is reading the pools while it waits", async () => {
    window.history.replaceState(null, "", "/stations");
    fakeServer({ ...asMember });
    const real = window.fetch;
    vi.stubGlobal("fetch", (url: string, init: RequestInit) =>
      url.includes("station-pools") ? new Promise(() => undefined) : real(url, init),
    );
    await memberSession.read();
    render(<App />);
    expect(await screen.findByText("Reading the pools…")).toBeTruthy();
  });

  it("is reached from Settings", async () => {
    window.history.replaceState(null, "", "/settings");
    fakeServer({ ...asMember });
    await memberSession.read();
    render(<App />);
    const list = await screen.findByRole("list", { name: "Your Organization" });
    expect(within(list).getByRole("link", { name: /Stations/ })).toBeTruthy();
  });

  it("teaches what a Station is when there is no pool, and makes a pool by the contract's name rule", async () => {
    const sent = await open({
      [`GET ${org}/station-pools?limit=50`]: [
        { status: 200, body: { items: [] } },
        { status: 200, body: { items: [pool] } },
      ],
      [`GET ${org}/station-pools/${poolId}/stations?limit=50`]: { status: 200, body: { items: [] } },
      [`POST ${org}/station-pools`]: { status: 201, body: pool },
    });
    expect(await screen.findByText("No pool yet")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Bad Name" } });
    fireEvent.click(screen.getByRole("button", { name: "Make the pool" }));
    expect(await screen.findByText(/Lower-case words joined by dashes, beginning/)).toBeTruthy();
    expect(sent.some((s) => s.route === `POST ${org}/station-pools`)).toBe(false);
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "builders" } });
    fireEvent.click(screen.getByRole("button", { name: "Make the pool" }));
    expect(await screen.findByText("The pool builders was made.")).toBeTruthy();
    const post = sent.find((s) => s.route === `POST ${org}/station-pools`);
    expect(post?.body).toEqual({ name: "builders" });
    expect(post?.headers.get("X-Launchway-CSRF")).toBe("1");
  });

  it("explains an empty pool: what a Station is and the next step", async () => {
    await open(withPool([]));
    expect(await screen.findByText("No Station in builders yet")).toBeTruthy();
    expect(screen.getByText(/the program you run on your own machine/)).toBeTruthy();
    expect(screen.getByText(/Connect one below/)).toBeTruthy();
  });

  it("lists the Stations with labels, when last seen and state", async () => {
    await open(
      withPool([station(stationId), station("s2", { revoked_at: "2026-01-04T00:00:00Z", seen_at: undefined })]),
    );
    const list = await screen.findByRole("list", { name: "Stations in builders" });
    const rows = within(list).getAllByRole("listitem");
    expect(rows).toHaveLength(2);
    expect(within(rows[0] as HTMLElement).getByText("Active")).toBeTruthy();
    expect(within(rows[0] as HTMLElement).getByText(/linux, x64/)).toBeTruthy();
    expect(within(rows[0] as HTMLElement).getByText(/last seen/)).toBeTruthy();
    expect(within(rows[1] as HTMLElement).getByText("Revoked")).toBeTruthy();
    expect(within(rows[1] as HTMLElement).getByText(/not seen yet/)).toBeTruthy();
    expect(within(rows[1] as HTMLElement).queryByRole("button")).toBeNull();
  });

  it("revokes a Station only after a confirmation that names it", async () => {
    const sent = await open({
      ...withPool([station(stationId)]),
      [`DELETE ${org}/stations/${stationId}`]: { status: 204 },
    });
    fireEvent.click(await screen.findByRole("button", { name: `Revoke Station ${stationId}` }));
    expect(screen.getByText(`Revoke Station ${stationId}?`)).toBeTruthy();
    expect(sent.some((s) => s.route.startsWith("DELETE"))).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Keep it" }));
    fireEvent.click(await screen.findByRole("button", { name: `Revoke Station ${stationId}` }));
    fireEvent.click(screen.getByRole("button", { name: `Revoke Station ${stationId}` }));
    expect(await screen.findByText(`Station ${stationId} was revoked.`)).toBeTruthy();
    expect(sent.find((s) => s.route.startsWith("DELETE"))?.headers.get("X-Launchway-CSRF")).toBe("1");
  });

  it("shows the join code once, with commands built from real values and not holding the code", async () => {
    const sent = await issue();
    const post = sent.find((s) => s.route === `POST ${org}/station-pools/${poolId}/join-codes`);
    expect(post?.body).toEqual({ uses: 1, life_seconds: 3600, labels: [] });
    expect(post?.headers.get("X-Launchway-CSRF")).toBe("1");
    expect(screen.getByText(/This code is shown once/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Copy the code" })).toBeTruthy();
    const origin = window.location.origin;
    expect(screen.getByText(/--server .*--organization acme/s, { selector: "code" }).textContent).toContain(origin);
    expect(
      screen.getByText(/kubectl -n <namespace> create secret generic station-join --from-file=join-code=\/dev\/stdin/),
    ).toBeTruthy();
    expect(screen.getByText(/server: \{url: .*organization: acme\}/)).toBeTruthy();
    for (const code of document.querySelectorAll("pre code")) {
      expect(code.textContent).not.toContain(secret);
    }
    expect(window.location.href).not.toContain(secret);
    expect(JSON.stringify({ ...window.localStorage })).not.toContain(secret);
    expect(JSON.stringify({ ...window.sessionStorage })).not.toContain(secret);
  });

  it("forgets the code once the panel is closed, and returns the focus to the Issue button", async () => {
    await issue();
    fireEvent.click(screen.getByRole("button", { name: "Close and forget the code" }));
    expect(await screen.findByRole("button", { name: "Issue a join code" })).toBeTruthy();
    expect(screen.queryByText(secret)).toBeNull();
    expect(document.body.textContent).not.toContain(secret);
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("button", { name: "Issue a join code" })));
  });

  it("moves the focus into the panel when the code is issued", async () => {
    await issue();
    const panel = screen.getByRole("group", { name: "Your join code" });
    expect(panel.contains(document.activeElement)).toBe(true);
  });

  it("forgets the code on leaving the page", async () => {
    await issue();
    cleanup();
    expect(document.body.textContent).not.toContain(secret);
  });

  it("copies the code and says so, and says when it could not", async () => {
    await issue();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    fireEvent.click(screen.getByRole("button", { name: "Copy the code" }));
    expect(await screen.findByText(/^Copied/)).toBeTruthy();
    expect(writeText).toHaveBeenCalledWith(secret);
    Object.defineProperty(navigator, "clipboard", { value: undefined, configurable: true });
    fireEvent.click(screen.getByRole("button", { name: "Copy the code" }));
    expect(await screen.findByText(/^Not copied/)).toBeTruthy();
  });

  it("sends the uses, lifetime and labels chosen, and refuses what the contract does not allow", async () => {
    const sent = await open({
      ...withPool([]),
      [`POST ${org}/station-pools/${poolId}/join-codes`]: {
        status: 201,
        body: { id: poolId, code: secret, uses: 3, expires_at: "2026-01-03T03:04:05Z" },
      },
    });
    fireEvent.change(await screen.findByLabelText("How many Stations may use it"), { target: { value: "0" } });
    fireEvent.click(screen.getByRole("button", { name: "Issue a join code" }));
    expect(await screen.findByText("A whole number from 1 to 1000.")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("How many Stations may use it"), { target: { value: "3" } });
    fireEvent.change(screen.getByLabelText("How long it works"), { target: { value: "86400" } });
    fireEvent.change(screen.getByLabelText("Labels (optional)"), { target: { value: "linux, X64" } });
    fireEvent.click(screen.getByRole("button", { name: "Issue a join code" }));
    expect(await screen.findByText(/is not a label/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Labels (optional)"), { target: { value: "linux, x64" } });
    fireEvent.click(screen.getByRole("button", { name: "Issue a join code" }));
    await screen.findByText(secret);
    expect(sent.find((s) => s.route.includes("join-codes"))?.body).toEqual({
      uses: 3,
      life_seconds: 86400,
      labels: ["linux", "x64"],
    });
  });

  it("asks a person who came through a provider for their passkey, then shows the code", async () => {
    const path = `POST ${org}/station-pools/${poolId}/join-codes`;
    const sent = await open({
      ...withPool([]),
      "GET /v1/access/member/me": { status: 200, body: { ...memberMe, proved_by: "provider" } },
      [path]: [
        problem(401, "step_up_required"),
        { status: 201, body: { id: poolId, code: secret, uses: 1, expires_at: "2026-01-02T04:04:05Z" } },
      ],
    });
    fireEvent.click(await screen.findByRole("button", { name: "Issue a join code" }));
    const dialog = await screen.findByRole("dialog", { name: "Confirm it is you" });
    expect(dialog.textContent).toContain("a sign-in through an identity provider is not enough for it");
    fireEvent.click(within(dialog).getByRole("button", { name: "Use your passkey" }));
    expect(await screen.findByText(secret, {}, { timeout: 5000 })).toBeTruthy();
    expect(sent.filter((s) => s.route === path)).toHaveLength(2);
  });

  it("shows the server's refusal with the app's problem component, and no code", async () => {
    await open({
      ...withPool([]),
      [`POST ${org}/station-pools/${poolId}/join-codes`]: problem(422, "unprocessable"),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Issue a join code" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Request id");
    expect(document.body.textContent).not.toContain("lwj_");
  });

  it("offers no control to make, issue or revoke without stations.manage, but lists", async () => {
    await open({ ...viewer, ...withPool([station(stationId)]) });
    await screen.findByRole("list", { name: "Stations in builders" });
    expect(screen.queryByRole("button", { name: "Issue a join code" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Make the pool" })).toBeNull();
    expect(screen.queryByRole("button", { name: /^Revoke/ })).toBeNull();
    expect(screen.queryByLabelText("Name")).toBeNull();
  });

  it("says so when the role cannot read Stations", async () => {
    await open({ ...viewer, [`GET ${org}/station-pools?limit=50`]: problem(403, "forbidden") });
    expect(await screen.findByText("Your role does not let you see Stations")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Issue a join code" })).toBeNull();
  });
});

describe("commands", () => {
  it("are built from the server and the slug, and hold no code", () => {
    const m = machineCommands("https://launchway.example.com", "acme");
    expect(m.join).toContain("--server https://launchway.example.com");
    expect(m.join).toContain("--organization acme");
    expect(m.join).toContain("--join-code-file -");
    expect(m.run).toContain("--no-secrets");
    const c = clusterCommands("https://launchway.example.com", "acme");
    expect(c.values).toContain("server: {url: https://launchway.example.com, organization: acme}");
  });

  it("names every key the chart requires when the Station is enabled", () => {
    const dir = path.resolve(process.cwd(), "../deploy/chart/charts/station/values.schema.json");
    const schema = JSON.parse(readFileSync(dir, "utf8")) as {
      required: string[];
      properties: { server: { required: string[] }; join: { required: string[] } };
      allOf: { then?: { properties?: { executor?: { properties?: { kubernetes?: { required?: string[] } } } } } }[];
    };
    const { values } = clusterCommands("https://launchway.example.com", "acme");
    for (const key of schema.required) {
      expect(values, key).toContain(`${key}:`);
    }
    for (const key of schema.properties.server.required) {
      expect(values, key).toContain(`${key}:`);
    }
    for (const key of schema.properties.join.required) {
      expect(values, key).toContain(`${key}:`);
    }
    const kube = schema.allOf.flatMap((a) => a.then?.properties?.executor?.properties?.kubernetes?.required ?? []);
    expect(kube).toContain("namespace");
    for (const key of kube) {
      expect(values, key).toMatch(new RegExp(`^\\s+${key}:`, "m"));
    }
    // The chart's traffic rules ask for these peers when the cluster's network policy is on, as the guide's example gives them.
    expect(values).toContain("serverPeers:");
    expect(values).toContain("apiPeers:");
    expect(clusterCommands("https://launchway.example.com", "acme").secret).toContain("-n <namespace>");
  });

  it("reads uses and labels within the contract", () => {
    expect(parseUses("1")).toEqual({ uses: 1 });
    expect(parseUses("1001")).toHaveProperty("error");
    expect(parseUses("1.5")).toHaveProperty("error");
    expect(parseLabels("a, b a")).toEqual({ labels: ["a", "b"] });
    expect(parseLabels("")).toEqual({ labels: [] });
    expect(parseLabels(Array.from({ length: 33 }, (_, i) => `l${i}`).join(" "))).toHaveProperty("error");
  });
});

describe("what a pool serves", () => {
  const pipeline = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a80";
  const repository = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a81";
  const reads = {
    repository_url: "https://git.example.com/acme/payments.git",
    definition_path: "p.yaml",
    default_branch: "main",
  };
  const payments = { id: pipeline, name: "payments", ...reads };
  const listing = (more: object) => ({
    ...withPool([]),
    [`GET ${org}/station-pools?limit=50`]: {
      status: 200,
      body: { items: [{ ...pool, limited: true, ...more }] },
    },
  });
  const put = `PUT ${org}/station-pools/${poolId}/serves`;
  const change = async () => fireEvent.click(await screen.findByRole("button", { name: "Change what it serves" }));
  const save = () => fireEvent.click(screen.getByRole("button", { name: "Save what the pool serves" }));

  it("lists a pipeline with what it reads now, and keeps a listed repository", async () => {
    const sent = await open({
      ...listing({ serves_repositories: [repository] }),
      [`GET ${org}/pipelines?limit=100`]: { status: 200, body: { items: [payments] } },
      [put]: { status: 200, body: pool },
    });
    expect(await screen.findByText(/of the 1 listed here and of no other/)).toBeTruthy();
    await change();
    fireEvent.click(await screen.findByLabelText("payments"));
    fireEvent.click(screen.getByLabelText("A push"));
    save();
    expect(await screen.findByText("What the pool builders serves was saved.")).toBeTruthy();
    expect(sent.find((s) => s.route === put)?.body).toEqual({
      serves_pipelines: [{ id: pipeline, ...reads }],
      serves_repositories: [repository],
      serves_events: ["push"],
      installs_allowed: true,
    });
  });

  it("says a listing has ended, keeps what it cannot show, and says why a save was refused", async () => {
    const other = { id: "other", ...reads, repository_url: "https://git.example.com/acme/other.git" };
    const sent = await open({
      ...listing({
        serves_pipelines: [{ id: pipeline, ...reads, definition_path: "old.yaml" }, other],
        serves_events: ["push"],
        installs_allowed: true,
      }),
      [`GET ${org}/pipelines?limit=100`]: { status: 200, body: { items: [payments], next_cursor: "more" } },
      [put]: problem(422, "unprocessable"),
    });
    expect(await screen.findByText(/Only work started by: push/)).toBeTruthy();
    await change();
    expect(await screen.findByText(/Only the first 100 pipelines/)).toBeTruthy();
    expect(screen.getByText(/changed since it was listed/)).toBeTruthy();
    fireEvent.click(screen.getByRole("checkbox", { name: /acme\/other/ }));
    fireEvent.click(screen.getByLabelText("A push"));
    save();
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(sent.find((s) => s.route === put)?.body).toEqual({
      serves_pipelines: [{ id: pipeline, ...reads, definition_path: "old.yaml" }],
      serves_repositories: [],
      serves_events: [],
      installs_allowed: true,
    });
  });

  it("keeps a pool closed when the last is taken off, unless it is opened on purpose", async () => {
    const sent = await open({
      ...listing({ serves_repositories: [repository] }),
      [`GET ${org}/pipelines?limit=100`]: { status: 200, body: { items: [] } },
      [put]: { status: 200, body: pool },
    });
    await change();
    expect(await screen.findByText("There is no pipeline yet.")).toBeTruthy();
    fireEvent.click(screen.getByRole("checkbox", { name: new RegExp(repository) }));
    fireEvent.click(screen.getByRole("checkbox", { name: /Open the pool again/ }));
    save();
    await waitFor(() => expect(sent.some((s) => s.route === put)).toBe(true));
    expect(sent.find((s) => s.route === put)?.body).toEqual({
      serves_pipelines: [],
      serves_repositories: [],
      serves_events: [],
      installs_allowed: true,
      limited: false,
    });
  });

  it("shows a list of pipelines that cannot be read", async () => {
    await open({ ...listing({}), [`GET ${org}/pipelines?limit=100`]: problem(403, "forbidden") });
    await change();
    expect(await screen.findByRole("alert")).toBeTruthy();
  });

  it("is told to a viewer without a way to change it", async () => {
    await open({ ...withPool([]), ...viewer });
    expect(await screen.findByText(/No pipeline file can send a step here/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Change what it serves" })).toBeNull();
  });
});
