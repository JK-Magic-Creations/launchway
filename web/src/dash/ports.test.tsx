import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { homeFixture } from "../test/mockApi";
import { approval, me, run } from "../test/fixtures";
import type { HomeAnswer } from "../organizeApi";
import type { AnyWidget, Context } from "./contract";
import { forget } from "./api";
import { Shell } from "./Shell";
import { ctxFor } from "./test";
import { Toasts } from "./toast";
import clearances from "./widgets/clearances";
import launches from "./widgets/launches";
import prs from "./widgets/prs";
import projects from "./widgets/projects";
import finished from "./widgets/finished";
import security from "./widgets/security";
import queue from "./widgets/queue";
import setup from "./widgets/setup";
import work from "./widgets/work";
import note from "./widgets/note";
import pinned from "./widgets/pinned";
import { fromCustom } from "./widgets/custom";
import { scan } from "../test/axe";

// The widgets that moved onto the shared shell in the second slice, with the behaviours the cards they replaced were tested for.

type Reply = (path: string, init?: RequestInit) => unknown;
let calls: { method: string; path: string; body?: unknown }[] = [];
let replies: Reply[] = [];
let answer: HomeAnswer;
const respond = (r: Reply) => { replies.unshift(r); };
beforeEach(() => {
  calls = []; replies = [];
  answer = homeFixture() as unknown as HomeAnswer;
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input), method = init?.method ?? "GET";
    calls.push({ method, path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const res = (status: number, v: unknown) => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    for (const r of replies) { const v = r(path, init); if (v instanceof Promise) return v; if (v instanceof Response) return v; if (v !== undefined) return res(200, v); }
    if (path.startsWith("/api/v1/home")) return res(200, answer);
    if (path.startsWith("/api/v1/approvals")) return res(200, []);
    if (path.startsWith("/api/v1/settings/approvals")) return res(200, { allow_self: false, sign_in: true });
    if (path.startsWith("/api/v1/launch-lines")) return res(200, []);
    if (path.startsWith("/api/v1/runs?")) return res(200, []);
    return res(200, { ok: true });
  }));
});
afterEach(() => { vi.unstubAllGlobals(); forget(); });

const draw = (def: AnyWidget, ctx: Context = ctxFor(), size: "s" | "m" | "l" = "l", settings: Record<string, unknown> = {}) =>
  render(<><section aria-labelledby={"w-" + def.id}><Shell def={def} id={def.id} size={size} ctx={ctx} settings={settings} /></section><Toasts /></>);
const operator = () => me({ admin: false, roles: { "shop-web": "operator" } });

describe("Clearances waiting", () => {
  const give = (over = {}) => respond((p) => (p.startsWith("/api/v1/approvals") ? [approval({ deadline: 0, ...over })] : undefined));

  it("lists what waits, with who started it and the count in the header", async () => {
    give();
    draw(clearances, ctxFor({ viewer: operator() }));
    const row = (await screen.findByRole("link", { name: "shop-web #118" })).closest("li") as HTMLElement;
    expect(within(row).getByText(/Deploy shop-web to production · by Sam/)).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: /Clearances waiting/ })).toHaveTextContent("Clearances waiting 1");
    expect(screen.getByRole("link", { name: "View all: Clearances waiting" })).toHaveAttribute("href", "/activity/approvals");
  });

  it("says nothing waits, and says it could not be loaded when the server is away (never the same)", async () => {
    const { unmount } = draw(clearances);
    expect(await screen.findByText("Nothing waits for a decision.")).toBeInTheDocument();
    unmount();
    forget();
    respond((p) => (p.startsWith("/api/v1/approvals") ? new Response(JSON.stringify({ error: "the approvals are away" }), { status: 500, headers: { "Content-Type": "application/json" } }) : undefined));
    draw(clearances);
    expect(await screen.findByRole("alert")).toHaveTextContent("This could not be loaded.");
    expect(screen.queryByText("Nothing waits for a decision.")).toBeNull();
  });

  it("clears in one tap with the same call as the Flight's page, and says so", async () => {
    give();
    draw(clearances, ctxFor({ viewer: operator() }), "m");
    await userEvent.click(await screen.findByRole("button", { name: "Clear shop-web #118 for launch" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/runs/run_2/steps/approve/approve")).toBe(true));
    expect(await screen.findByText("Cleared shop-web #118.")).toBeInTheDocument();
  });

  it("keeps Clear as the one visible button and Hold in the more menu, and Hold asks first", async () => {
    give();
    draw(clearances, ctxFor({ viewer: operator() }), "m");
    const row = (await screen.findByRole("link", { name: "shop-web #118" })).closest("li") as HTMLElement;
    expect(within(row).getByRole("button", { name: "Clear shop-web #118 for launch" })).toHaveClass("btn-primary");
    expect(within(row).queryByRole("button", { name: /^Hold/ })).toBeNull();
    await userEvent.click(within(row).getByRole("button", { name: "More for shop-web #118" }));
    await userEvent.click(within(row).getByRole("menuitem", { name: "Hold" }));
    expect(calls.some((c) => c.path.endsWith("/reject"))).toBe(false); // nothing happens before the confirmation
    expect(screen.getByRole("dialog")).toHaveTextContent(/Hold fails this Clearance/);
    await userEvent.click(screen.getByRole("button", { name: "Hold" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/runs/run_2/steps/approve/reject")).toBe(true));
    expect(await screen.findByText("Held shop-web #118.")).toBeInTheDocument();
  });

  it("asks twice on a protected environment before it clears", async () => {
    give({ protected: true, environment: "production" });
    draw(clearances, ctxFor({ viewer: operator() }), "m");
    await userEvent.click(await screen.findByRole("button", { name: "Clear shop-web #118 for launch" }));
    expect(calls.some((c) => c.path.endsWith("/approve"))).toBe(false);
    expect(screen.getByRole("dialog", { name: "Clear shop-web #118 for production?" })).toHaveTextContent(/production is a protected environment/);
    await userEvent.click(screen.getByRole("button", { name: "Clear for launch" }));
    await waitFor(() => expect(calls.some((c) => c.path.endsWith("/approve"))).toBe(true));
  });

  it("switches Clear off with the reason the server gave for this person, written under the row", async () => {
    give({ may_approve: false, approve_why: "You need the operator role here." });
    draw(clearances, ctxFor({ viewer: me({ admin: false, roles: { "shop-web": "viewer" } }) }), "m");
    const clear = await screen.findByRole("button", { name: "Clear shop-web #118 for launch" });
    expect(clear).toBeDisabled();
    expect(clear).toHaveAccessibleDescription(/operator role/);
    expect(screen.getAllByText(/operator role/).length).toBeGreaterThan(0);
  });

  it("turns Clear off for a Clearance the person may only reject, but leaves Hold, with the server's reason", async () => {
    give({ started_by: "sam", may_approve: false, approve_why: "sam started this run, so someone else must approve it (you may still reject it)" });
    draw(clearances, ctxFor({ viewer: me({ user: "sam", admin: false, roles: { "shop-web": "operator" } }) }), "m");
    const clear = await screen.findByRole("button", { name: "Clear shop-web #118 for launch" });
    expect(clear).toBeDisabled();
    expect(clear).toHaveAccessibleDescription(/started this run/);
    await userEvent.click(screen.getByRole("button", { name: /^More for / }));
    expect(screen.getByRole("menuitem", { name: /Hold/ })).not.toHaveAttribute("aria-disabled", "true");
  });

  it("asks the server with the page's viewing, so what waits on the person is the server's list", async () => {
    give({ waits_on_me: true });
    draw(clearances, ctxFor({ viewing: "mine", viewer: operator() }), "m");
    await screen.findByRole("link", { name: "shop-web #118" });
    expect(calls.some((c) => c.path.startsWith("/api/v1/approvals?view=mine"))).toBe(true);
  });

  const clearBtn = () => screen.findByRole("button", { name: "Clear shop-web #118 for launch" });
  const holdItem = async () => { await userEvent.click(screen.getByRole("button", { name: "More for shop-web #118" })); return screen.getByRole("menuitem", { name: /^Hold/ }); };

  it("turns Clear off but leaves Hold on for a person who already gave their approval", async () => {
    give({ approvals_needed: 2, approvals: [{ actor: "sam", at: 1 }], may_approve: false, approve_why: "sam has already approved gate; another person must approve it", may_reject: true });
    draw(clearances, ctxFor({ viewer: me({ user: "sam", admin: false, roles: { "shop-web": "operator" } }) }), "m");
    const clear = await clearBtn();
    expect(clear).toBeDisabled();
    expect(clear).toHaveAccessibleDescription(/already approved/);
    expect(await holdItem()).not.toHaveAttribute("aria-disabled", "true");
  });

  it("turns both off once it expired", async () => {
    give({ deadline: 5, may_approve: false, may_reject: false, approve_why: "gate is no longer waiting: nobody decided in time", reject_why: "gate is no longer waiting: nobody decided in time" });
    draw(clearances, ctxFor({ viewer: operator() }), "m");
    const clear = await clearBtn();
    expect(clear).toBeDisabled();
    expect(clear).toHaveAccessibleDescription(/no longer waiting/);
    expect((await holdItem()).textContent).toMatch(/no longer waiting/);
  });

  it("turns both off for a person who is not among the named approvers, with the server's reason", async () => {
    give({ approvers: { users: ["cy"], count: 1 }, may_approve: false, may_reject: false, approve_why: "only user cy may decide gate", reject_why: "only user cy may decide gate" });
    draw(clearances, ctxFor({ viewer: operator() }), "m");
    const clear = await clearBtn();
    expect(clear).toBeDisabled();
    expect(clear).toHaveAccessibleDescription(/only user cy/);
  });

  it("sends one call for a double tap, and shows a refusal on the row as well as in the message", async () => {
    give();
    let release: () => void = () => undefined;
    respond((p, init) => (p.endsWith("/approve") && init?.method === "POST" ? new Promise<Response>((res) => { release = () => res(new Response(JSON.stringify({ error: "the Flight moved on" }), { status: 409, headers: { "Content-Type": "application/json" } })); }) as never : undefined));
    draw(clearances, ctxFor({ viewer: operator() }), "m");
    const clear = await clearBtn();
    await userEvent.dblClick(clear);
    expect(calls.filter((c) => c.path.endsWith("/approve"))).toHaveLength(1);
    expect(clear).toBeDisabled();
    release();
    const row = (await screen.findByRole("link", { name: "shop-web #118" })).closest("li") as HTMLElement;
    expect(await within(row).findByRole("alert")).toHaveTextContent(/That could not be done\. The Flight moved on/);
    expect(clear).not.toBeDisabled();
  });

  it("says how far a quorum is, and what the Flight already proves", async () => {
    give({ approvals_needed: 2, approvals: [{ actor: "ana", at: 1 }] });
    respond((p) => (p.startsWith("/api/v1/runs?") ? [run({ id: "run_2", project: "shop-web", findings: { total: 0, critical: 0, high: 0, medium: 0, low: 0, unknown: 0 } })] : undefined));
    draw(clearances, ctxFor({ viewer: operator() }), "m");
    expect(await screen.findByText(/1 of 2 approved · no critical or high findings/)).toBeInTheDocument();
  });
});

describe("Latest Launches", () => {
  const dep = (over = {}) => ({ id: "dep1", run_id: "run_9", run_number: 9, project: "shop-web", step: "ship", environment: "production", service: "shop-web", target: "t", application: "", mode: "deploy", version: "1.4.0", changed: true, phase: "synced", detail: "", opened_at: 1000, closed_at: 2000, verdict: "deployed", ...over });
  const rollback = { name: "rollback", available: true, who: "operator", targets: [{ deployment: "dep0", run: "run_5", run_number: 5, version: "1.3.2", at: 1, previous: true, reverts: [], consequence: "production goes back to 1.3.2", suggestions: [] }] };
  const give = (list: unknown[]) => respond((p) => (p.startsWith("/api/v1/deployments") ? list : undefined));

  it("lists each Launch with its environment, version and phase, and says there are none", async () => {
    give([dep()]);
    const { unmount } = draw(launches, ctxFor({ viewer: operator() }));
    const row = (await screen.findByRole("link", { name: "shop-web → production" })).closest("li") as HTMLElement;
    expect(within(row).getByText(/1\.4\.0 · synced/)).toBeInTheDocument();
    unmount();
    forget();
    give([]);
    draw(launches);
    expect(await screen.findByText("No Launches yet.")).toBeInTheDocument();
  });

  it("offers Roll back only where the server offers it, in the more menu, for a person who may operate", async () => {
    give([dep({ actions: [rollback] }), dep({ id: "dep2", environment: "staging" })]);
    draw(launches, ctxFor({ viewer: operator() }));
    await screen.findByRole("link", { name: "shop-web → production" });
    expect(screen.getAllByRole("button", { name: /^More for / })).toHaveLength(1);
    await userEvent.click(screen.getByRole("button", { name: "More for shop-web → production" }));
    expect(screen.getByRole("menuitem", { name: "Roll back: 1.3.2" })).toBeInTheDocument();
  });

  it("offers nothing to a person who may only look", async () => {
    give([dep({ actions: [rollback] })]);
    draw(launches, ctxFor({ viewer: me({ admin: false, roles: { "shop-web": "viewer" } }) }));
    await screen.findByRole("link", { name: "shop-web → production" });
    expect(screen.queryByRole("button", { name: /^More for / })).toBeNull();
  });

  it("opens the server's own confirmation, which needs a reason, and starts the roll back Flight", async () => {
    give([dep({ actions: [rollback] })]);
    respond((p, init) => (p.includes("/rollback") && init?.method === "POST" ? { id: "run_rb", number: 10, message: "m" } : p.includes("/rollback-plan") ? { toggles: { changes: [], note: "" } } : undefined));
    draw(launches, ctxFor({ viewer: operator() }));
    await userEvent.click(await screen.findByRole("button", { name: "More for shop-web → production" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Roll back: 1.3.2" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent(/production goes back to 1\.3\.2/);
    expect(within(dialog).getByRole("button", { name: /Roll back: 1\.3\.2/ })).toBeDisabled(); // a reason first
  });

  it("asks for the viewing and the Repository of the context, and draws what the server answers (Mine works)", async () => {
    give([dep({ id: "dep3", project: "shop-api" })]);
    draw(launches, ctxFor({ viewing: "mine", repository: "shop-api" }));
    expect(await screen.findByRole("link", { name: "shop-api → production" })).toBeInTheDocument();
    const q = new URL(calls.find((c) => c.path.startsWith("/api/v1/deployments"))!.path, "http://x").searchParams;
    expect([q.get("view"), q.get("project"), q.get("limit")]).toEqual(["mine", "shop-api", "12"]);
  });
});

describe("Open pull requests", () => {
  const item = (over = {}) => ({ repository: "acme/shop", number: 12, title: "Add gift cards", kind: "review_requested", why: "Ana asked you", ...over });

  it("lists what waits on the person, with Review when a review is asked and Open otherwise", async () => {
    respond((p) => (p.startsWith("/api/v1/pulls/inbox") ? { items: [item(), item({ number: 13, kind: "changes_requested", why: "changes asked" })] } : undefined));
    draw(prs);
    const first = (await screen.findByRole("link", { name: "#12 Add gift cards" })).closest("li") as HTMLElement;
    expect(within(first).getByRole("link", { name: /^Review/ })).toHaveAttribute("href", "/repositories/acme/shop/pulls/12");
    expect(within(first).getByText(/acme\/shop · review requested · Ana asked you/)).toBeInTheDocument();
    expect(within((await screen.findByRole("link", { name: "#13 Add gift cards" })).closest("li") as HTMLElement).getByRole("link", { name: /^Open/ })).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: /Open pull requests/ })).toHaveTextContent("2");
  });

  it("is empty when pull requests are off (404), and an error when anything else goes wrong", async () => {
    respond((p) => (p.startsWith("/api/v1/pulls/inbox") ? new Response(JSON.stringify({ error: "pull requests are off" }), { status: 404, headers: { "Content-Type": "application/json" } }) : undefined));
    const { unmount } = draw(prs);
    expect(await screen.findByText("No pull request waits on you.")).toBeInTheDocument();
    unmount();
    forget();
    replies = [(p) => (p.startsWith("/api/v1/pulls/inbox") ? new Response("{}", { status: 500, headers: { "Content-Type": "application/json" } }) : undefined)];
    draw(prs);
    expect(await screen.findByRole("alert")).toHaveTextContent("This could not be loaded.");
  });
});

describe("My Projects", () => {
  const units = (squadrons: object[], unfiled: object[] = []) => respond((p) => (p.startsWith("/api/v1/units") ? { squadrons, unfiled } : undefined));
  const unit = (over = {}) => ({ name: "shop", display_name: "Shop", flights: 2, needs: 1, failing: 1, running: 1, ...over });

  it("lists Projects (folders) with their health, from the server's own list", async () => {
    units([unit()]);
    draw(projects, ctxFor({ viewing: "team" }));
    const row = (await screen.findByRole("link", { name: "Shop" })).closest("li") as HTMLElement;
    expect(row).toHaveTextContent("2 Repositories · 1 needs a look");
    expect(screen.getByRole("link", { name: "Shop" })).toHaveAttribute("href", "/units/shop");
    expect(calls.find((c) => c.path.startsWith("/api/v1/units"))!.path).toContain("view=team");
    expect(screen.getByRole("heading", { level: 2, name: /My Projects/ })).toHaveTextContent("1");
  });

  it("says in the right number what needs a look, and lists Repositories in no Project under their own line", async () => {
    units([unit({ name: "pay", display_name: "Pay", flights: 1, needs: 2, failing: 0, running: 0 }), unit({ name: "run", display_name: "Run", flights: 1, needs: 0, failing: 0, running: 1 })], [{ name: "lone" }]);
    draw(projects);
    expect(await screen.findByText(/2 need a look/)).toBeInTheDocument();
    expect(screen.queryByText(/2 needs a look/)).toBeNull();
    expect(screen.getByText("Not in a Project")).toBeInTheDocument();
    expect(screen.getByText(/1 running/)).toBeInTheDocument();
  });

  it("says it could not be loaded", async () => {
    vi.mocked(fetch).mockRejectedValue(new Error("offline"));
    draw(projects);
    expect(await screen.findByRole("alert")).toHaveTextContent("This could not be loaded.");
  });
});

describe("Finished Flights", () => {
  it("names each end in the words of the rest of the UI, never a canceled Flight as passed or succeeded", async () => {
    answer.recent = [
      { id: "run_3", project: "shop-web", number: 117, branch: "main", status: "succeeded", finished_at: 900 },
      { id: "run_4", project: "shop-web", number: 118, branch: "dev", status: "canceled", finished_at: 800 },
      { id: "run_5", project: "shop-api", number: 6, status: "failed", finished_at: 700 },
    ];
    draw(finished);
    const canceled = (await screen.findByRole("link", { name: "shop-web #118" })).closest("li") as HTMLElement;
    expect(within(canceled).getByText(/^canceled on dev/)).toBeInTheDocument();
    expect(canceled).not.toHaveTextContent(/passed|succeeded/);
    expect(within((await screen.findByRole("link", { name: "shop-web #117" })).closest("li") as HTMLElement).getByText(/^succeeded on main/)).toBeInTheDocument();
    expect(screen.queryByText(/passed on/)).toBeNull();
    expect(screen.getByRole("heading", { level: 2, name: /Finished Flights/ })).toBeInTheDocument();
  });

  it("offers Run again in the menu of a failed or canceled Flight to a person who may operate, and not otherwise", async () => {
    answer.recent = [
      { id: "run_4", project: "shop-web", number: 118, status: "canceled", finished_at: 800 },
      { id: "run_3", project: "shop-web", number: 117, status: "succeeded", finished_at: 900 },
    ];
    const { unmount } = draw(finished, ctxFor({ viewer: operator() }));
    await screen.findByRole("link", { name: "shop-web #118" });
    expect(screen.getAllByRole("button", { name: /^More for / })).toHaveLength(1);
    await userEvent.click(screen.getByRole("button", { name: "More for shop-web #118" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Run again" }));
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    unmount();
    forget();
    draw(finished, ctxFor({ viewer: me({ admin: false, roles: { "shop-web": "viewer" } }) }));
    await screen.findByRole("link", { name: "shop-web #118" });
    expect(screen.queryByRole("button", { name: /^More for / })).toBeNull();
  });

  it("says nothing has finished, shows the count when asked, and asks for a branch", async () => {
    answer.recent = [];
    const { unmount } = draw(finished);
    expect(await screen.findByText("Nothing has finished lately.")).toBeInTheDocument();
    unmount();
    forget();
    answer.recent = [{ id: "b", project: "x", number: 2, branch: "dev", status: "failed", finished_at: 1 }]; // the server has already kept the branch
    draw(finished, ctxFor({ branch: "dev" }), "l", { view: "number" });
    expect(await screen.findByText("Flights finished lately")).toBeInTheDocument();
    expect(screen.getByText("1", { selector: ".wbig" })).toBeInTheDocument();
    expect(calls.some((c) => c.path.startsWith("/api/v1/home") && c.path.includes("branch=dev"))).toBe(true);
  });
});

describe("Security findings", () => {
  const sums = (over = {}) => ({ critical: 1, high: 2, medium: 2, low: 0, total: 5, flights: 2, ...over });

  it("shows the critical and high findings of the server's summary, with chips by severity and the total in the header", async () => {
    respond((p) => (p.startsWith("/api/v1/findings/summary") ? sums() : undefined));
    draw(security, ctxFor({ viewing: "mine" }), "s");
    expect(await screen.findByText("3", { selector: ".wbig" })).toHaveClass("bad");
    expect(screen.getByText("Critical 1")).toBeInTheDocument();
    expect(screen.getByText("High 2")).toBeInTheDocument();
    expect(screen.getByText("Medium 2")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: /Security findings/ })).toHaveTextContent("5");
    expect(calls.find((c) => c.path.startsWith("/api/v1/findings/summary"))!.path).toContain("view=mine");
  });
  it("says when the summary was cut at the newest pipelines", async () => {
    respond((p) => (p.startsWith("/api/v1/findings/summary") ? sums({ truncated: true }) : undefined));
    draw(security, ctxFor(), "s");
    expect(await screen.findByText(/Showing the newest 500 pipelines/)).toBeInTheDocument();
  });
  it("says when there are no findings", async () => {
    respond((p) => (p.startsWith("/api/v1/findings/summary") ? sums({ critical: 0, high: 0, medium: 0, total: 0, flights: 1 }) : undefined));
    draw(security, ctxFor(), "s");
    expect(await screen.findByText("No findings")).toBeInTheDocument();
  });
});

describe("Queue and Runners", () => {
  it("says how many Flights wait (for the viewing) and how many Runners answer, with a bar", async () => {
    respond((p) => (p.startsWith("/api/v1/runners/summary") ? { waiting: 2, online: 1, total: 2, may_see_runners: true } : undefined));
    draw(queue, ctxFor({ viewing: "team" }), "s");
    expect(await screen.findByText("waiting")).toBeInTheDocument();
    expect(screen.getByText("2", { selector: ".wbig" })).toBeInTheDocument();
    expect(screen.getByText("1 of 2 runners answering")).toBeInTheDocument();
    expect(screen.getByRole("progressbar", { name: /answering/ })).toHaveAttribute("aria-valuenow", "1");
    expect(queue.who).toBe("runners");
    expect(calls.find((c) => c.path.startsWith("/api/v1/runners/summary"))!.path).toContain("view=team");
  });
});

describe("Finish setting up", () => {
  it("shows the next step with its button and how far along setup is, and nothing for a person who is not an administrator", async () => {
    respond((p) => (p.startsWith("/api/v1/projects") ? [] : p.startsWith("/api/v1/environments") ? [] : undefined));
    const empty = vi.fn();
    const { unmount } = render(<section aria-labelledby="w-setup"><Shell def={setup} id="setup" size="m" ctx={ctxFor({ viewer: me({ admin: true, runners: false }) })} onEmpty={empty} /></section>);
    expect(await screen.findByText(/^Next: /)).toBeInTheDocument();
    expect(screen.getByRole("progressbar")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /^Add a Repository/ })).toBeInTheDocument();
    expect(empty).toHaveBeenLastCalledWith(false);
    unmount();
    forget();
    const hide = vi.fn();
    render(<section aria-labelledby="w-setup"><Shell def={setup} id="setup" size="m" ctx={ctxFor({ viewer: me({ admin: false }) })} onEmpty={hide} /></section>);
    expect(await screen.findByText("You are all set up.")).toBeInTheDocument();
    await waitFor(() => expect(hide).toHaveBeenLastCalledWith(true));
    expect(setup.who).toBe("administrator");
  });
});

describe("My work items", () => {
  it("draws the person's work from the work widget's own read", async () => {
    respond((p) => (p.startsWith("/api/v1/work/home") ? { assigned_total: 2, assigned: [{ ref: "SH-1", title: "Fix it" }], unread: 1, agents: { review: [], recent: [] }, samples: [] } : undefined));
    draw(work, ctxFor(), "m");
    expect(await screen.findByText(/open items are/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "View all: My work items" })).toHaveAttribute("href", "/work");
  });
});

describe("Note and Pinned", () => {
  it("a note shows its text as Markdown and is titled by the title its person wrote", async () => {
    draw(note, ctxFor(), "m", { title: "Runbook", text: "Call **Ana**" });
    expect(await screen.findByRole("heading", { level: 2, name: "Runbook" })).toBeInTheDocument();
    expect((await screen.findByText("Ana")).tagName).toBe("STRONG");
  });
  it("a note with no text says so, and keeps its own name when it has no title", async () => {
    draw(note, ctxFor(), "m");
    expect(await screen.findByText(/This note is empty/)).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: "Note" })).toBeInTheDocument();
  });
  it("a pinned view opens a path on this server, with its filters in words, and refuses another site", async () => {
    const { unmount } = draw(pinned, ctxFor(), "m", { title: "Red pipelines", href: "/pipelines?result=bad&node=x" });
    expect(await screen.findByRole("link", { name: /^Open this view/ })).toHaveAttribute("href", "/pipelines?result=bad&node=x");
    expect(screen.getByText("with result bad")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: "Red pipelines" })).toBeInTheDocument();
    unmount();
    draw(pinned, ctxFor(), "m", { href: "https://example.com/x" });
    expect(await screen.findByText(/no address on this server/)).toBeInTheDocument();
  });
});

describe("custom widgets", () => {
  const entry = (view: string) => ({ id: "x-abc123", title: "Mine", description: "", view, sizes: ["m"], scopes: [], settings: {}, custom: { id: "x-abc123", title: "Mine", view, sizes: ["m"], audience: "person", source: { kind: "query" }, settings: { link: "/runs" } } }) as never;
  const give = (data: unknown) => respond((p) => (p.startsWith("/api/v1/dashboard/custom-widgets/") ? data : undefined));

  it("draws the rows of a list, with links on this server only, and its own View all", async () => {
    give({ view: "list", count: 2, at: 1, rows: [{ label: "web #3", detail: "failed main", href: "/runs/r3", state: "bad" }, { label: "elsewhere", href: "https://example.com" }] });
    const { container } = draw(fromCustom(entry("list")));
    expect(await screen.findByRole("link", { name: "web #3" })).toHaveAttribute("href", "/runs/r3");
    expect(screen.queryByRole("link", { name: "elsewhere" })).toBeNull();
    expect(screen.getByRole("link", { name: "View all: Mine" })).toHaveAttribute("href", "/runs");
    expect(await scan(container)).toEqual([]);
  });
  it("draws a number with its unit, and says when a step is still making the rows", async () => {
    give({ view: "number", count: 1, value: 12.34, unit: "s", at: 1, rows: [] });
    const { unmount } = draw(fromCustom(entry("number")));
    expect(await screen.findByText("12.3")).toBeInTheDocument();
    unmount();
    forget();
    replies = [];
    give({ view: "table", count: 0, preparing: true, rows: [], at: 1 });
    draw(fromCustom(entry("table")));
    expect(await screen.findByText("Preparing…")).toBeInTheDocument();
  });
  it("shows a table with headers, and says it could not be loaded when it could not", async () => {
    give({ view: "table", count: 1, at: 1, rows: [{ label: "a", detail: "b", value: "3" }] });
    const { unmount } = draw(fromCustom(entry("table")));
    expect(await screen.findByRole("columnheader", { name: "Detail" })).toBeInTheDocument();
    unmount();
    forget();
    replies = [];
    respond((p) => (p.startsWith("/api/v1/dashboard/custom-widgets/") ? new Response(JSON.stringify({ error: "no" }), { status: 500, headers: { "Content-Type": "application/json" } }) : undefined));
    draw(fromCustom(entry("table")));
    expect(await screen.findByRole("alert")).toHaveTextContent("This could not be loaded.");
  });
});
