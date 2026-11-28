import { setTerms, resetTerms } from "../terms";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MeContext } from "../auth";
import { InstallationProvider } from "../guided/facts";
import { approval, me } from "../test/fixtures";
import type { Approvals } from "../live";

vi.mock("../api", async (orig) => {
  const real = await orig<typeof import("../api")>();
  return { ...real, api: { ...real.api, projects: vi.fn().mockResolvedValue([]), runs: vi.fn().mockResolvedValue([]), runners: vi.fn().mockResolvedValue([]), environments: vi.fn().mockResolvedValue([]),
    run: vi.fn().mockResolvedValue({ id: "run_2", sha: "c0a3b19aaaa", event: "push", step_list: [], tests: { total: 40, passed: 40, failed: 0, errored: 0, skipped: 0, flaky: 0, duration_ms: 1 } }), approve: vi.fn(), reject: vi.fn() } };
});
vi.mock("../api/v2b", () => ({ v2bApi: { approvalSettings: vi.fn().mockResolvedValue({ allow_self: false, sign_in: true }) } }));
vi.mock("../configApi", async (orig) => ({ ...(await orig<typeof import("../configApi")>()), configApi: { libraries: vi.fn().mockResolvedValue([]) } }));

import { DecisionsPage } from "./Decisions";

const feed = (list: Approvals["list"]): Approvals => ({ list, error: null, live: true });
function show(who: Parameters<typeof me>[0], a = approval({ started_by: "sam" })) {
  const m = me(who);
  render(<MeContext.Provider value={m}><InstallationProvider me={m} approvals={[a]}><DecisionsPage approvals={feed([a])} /></InstallationProvider></MeContext.Provider>);
}

beforeEach(() => { history.pushState(null, "", "/activity/approvals"); });

afterEach(() => resetTerms());

describe("the decision card", () => {
  it("tells the person who started the run exactly why they cannot approve, with the link", async () => {
    show({ user: "sam", roles: { "shop-web": "operator" } });
    expect(await screen.findByText(/You started this Flight\. On this Organization the person who starts a Flight cannot give Clearance for it/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Settings → Clearances" })).toHaveAttribute("href", "/settings/approvals");
    expect(screen.getByRole("button", { name: "Approve" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Reject" })).toBeDisabled(); // a reason is needed first
  });
  it("shows the evidence that exists and what each answer does", async () => {
    show({ user: "dana", roles: { "shop-web": "operator" } });
    expect(await screen.findByText("40 of 40")).toBeInTheDocument();
    expect(screen.getByText("no scan in this Flight")).toBeInTheDocument();
    expect(screen.getByText("If you say Approve")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled();
  });
  it("uses the plain business words when that set is chosen, with the same consequences", async () => {
    setTerms({});
    show({ user: "dana", roles: { "shop-web": "operator" } });
    expect(await screen.findByText("If you say Approve")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled();
    expect(screen.getByText("If you say Reject")).toBeInTheDocument();
  });
  it("says when nothing is waiting", () => {
    const m = me();
    render(<MeContext.Provider value={m}><InstallationProvider me={m} approvals={[]}><DecisionsPage approvals={feed([])} /></InstallationProvider></MeContext.Provider>);
    expect(screen.getByText("All clear")).toBeInTheDocument();
  });
});

describe("an input step waiting for an answer", () => {
  const ask = { fields: [{ name: "region", type: "choice" as const, required: true, options: ["eu", "us"] }, { name: "note", type: "string" as const, max_length: 5 }], on_timeout: "default" as const };
  const waiting = () => approval({ kind: "input", ask, step_id: "pick", message: "Where should it go?", deadline: Date.now() + 3_600_000 });
  function feedOf(...l: ReturnType<typeof approval>[]) {
    const m = me({ user: "dana", roles: { "shop-web": "operator" } });
    render(<MeContext.Provider value={m}><InstallationProvider me={m} approvals={l}><DecisionsPage approvals={feed(l)} /></InstallationProvider></MeContext.Provider>);
  }
  it("draws the generated form with the deadline and what happens at the end, and refuses an invalid answer before asking the server", async () => {
    const fetchMock = vi.fn(async (_u: string) => new Response(JSON.stringify({ fields: [], missing: [], valid: true, plan: [] }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    feedOf(waiting());
    expect(await screen.findByRole("region", { name: "Waiting for an answer" })).toBeInTheDocument();
    expect(screen.getByText(/the step goes on with the defaults of its fields/)).toBeInTheDocument();
    expect(screen.getByText(/answer within/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Send the answer" }));
    expect(await screen.findAllByText(/choose/i)).not.toHaveLength(0);
    expect(fetchMock.mock.calls.some(([u]) => u.endsWith("/answer"))).toBe(false);
    vi.unstubAllGlobals();
  });
  it("sends the answer and says the Flight goes on", async () => {
    const calls: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (u: string, init?: RequestInit) => {
      calls.push(`${init?.method} ${u} ${init?.body ?? ""}`);
      return new Response(JSON.stringify(String(u).endsWith("/answer") ? { ok: true } : { fields: [], missing: [], valid: true, plan: [] }), { status: 200 });
    }));
    feedOf(waiting());
    await userEvent.selectOptions(await screen.findByLabelText(/region/), "eu");
    await userEvent.click(screen.getByRole("button", { name: "Send the answer" }));
    expect(await screen.findByText(/Answered\./)).toBeInTheDocument();
    expect(calls.some((c) => c.includes("/steps/pick/answer") && c.includes('"region":"eu"'))).toBe(true);
    vi.unstubAllGlobals();
  });
  it("lists what waits on this person apart from the rest", async () => {
    feedOf(waiting(), approval({ started_by: "dana", step_id: "gate" }));
    await userEvent.click(await screen.findByRole("button", { name: /Answers asked for \(1\)/ }));
    expect(screen.getByRole("region", { name: "Waiting for an answer" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  });
});
